package ledger

import (
	"context"
	"fmt"
	"regexp"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
)

var (
	CategoryKinds = []string{"expense", "income"}
	AmountSigns   = []string{"income", "expense"}
	CategoryIcons = []string{"shopping-cart", "house", "utensils", "car", "heart-pulse", "plane", "film", "graduation-cap", "shield", "receipt", "wallet", "gift"}
	colorPattern  = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

type CategoryView struct {
	ID       string  `db:"id" json:"id"`
	Name     string  `db:"name" json:"name"`
	ParentID *string `db:"parent_id" json:"parentId"`
	Kind     string  `db:"kind" json:"kind"`
	Color    *string `db:"color" json:"color"`
	Icon     *string `db:"icon" json:"icon"`
}

type CategoryListItem struct {
	CategoryView
	TransactionCount int64 `json:"transactionCount"`
}

type CategoryInput struct {
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	ParentID *string `json:"parentId"`
	Color    *string `json:"color"`
	Icon     *string `json:"icon"`
}

func ParseCategory(p *form.Parser) CategoryInput {
	return CategoryInput{
		Name:     p.Str("name").Trim().Min(1, "Name is required.").Max(60, "Name must be at most 60 characters.").Get(),
		Kind:     p.Str("kind").OneOf(CategoryKinds, "Choose income or expense.").Get(),
		ParentID: form.OptionalID(p, "parentId"),
		Color:    p.Opt("color").Trim().Match(colorPattern, "Enter a colour as #rrggbb.").Ptr(),
		Icon:     p.Opt("icon").OneOf(CategoryIcons, "Choose an icon from the list.").Ptr(),
	}
}

func (in CategoryInput) values() db.Values {
	return db.Values{"name": in.Name, "kind": in.Kind, "parent_id": in.ParentID, "color": in.Color, "icon": in.Icon}
}

var categoryColumns = db.Cols[CategoryView]("c")

// CategoryFields is a category in the change log.
func CategoryFields(c CategoryView) audit.Snapshot {
	return audit.Snapshot{"name": c.Name, "parentId": c.ParentID, "kind": c.Kind, "color": c.Color, "icon": c.Icon}
}

// sortTree puts parents first (by name), each followed by its subcategories (by name).
func sortTree(rows []CategoryView) []CategoryView {
	byName := func(a, b CategoryView) int { return js.Compare(a.Name, b.Name) }
	ids := map[string]bool{}
	children := map[string][]CategoryView{}
	for _, r := range rows {
		ids[r.ID] = true
	}
	var top []CategoryView
	for _, r := range rows {
		if r.ParentID == nil || !ids[*r.ParentID] {
			top = append(top, r)
		}
		if r.ParentID != nil {
			children[*r.ParentID] = append(children[*r.ParentID], r)
		}
	}
	slices.SortStableFunc(top, byName)
	out := make([]CategoryView, 0, len(rows))
	for _, p := range top {
		slices.SortStableFunc(children[p.ID], byName)
		out = append(append(out, p), children[p.ID]...)
	}
	return out
}

func ListCategories(ctx context.Context, userID string) ([]CategoryView, error) {
	rows, err := db.All[CategoryView](ctx, "SELECT "+categoryColumns+" FROM categories c WHERE c.user_id = ? ORDER BY c.name", userID)
	if err != nil {
		return nil, err
	}
	return sortTree(rows), nil
}

func ListCategoriesWithCounts(ctx context.Context, userID string) ([]CategoryListItem, error) {
	type count struct {
		ID *string `db:"category_id"`
		N  int64   `db:"n"`
	}
	counts, err := db.All[count](ctx, "SELECT category_id, count(*) AS n FROM transactions WHERE user_id = ? GROUP BY category_id", userID)
	if err != nil {
		return nil, err
	}
	n := map[string]int64{}
	for _, c := range counts {
		if c.ID != nil {
			n[*c.ID] = c.N
		}
	}
	// A payment also counts for the categories of its parts, once per category.
	parted, err := db.All[count](ctx, "SELECT s.category_id, count(DISTINCT s.transaction_id) AS n FROM transaction_splits s"+
		" INNER JOIN transactions t ON t.id = s.transaction_id WHERE s.user_id = ? AND t.user_id = ?"+
		" AND (t.category_id IS NULL OR t.category_id <> s.category_id) GROUP BY s.category_id", userID, userID)
	if err != nil {
		return nil, err
	}
	for _, c := range parted {
		if c.ID != nil {
			n[*c.ID] += c.N
		}
	}
	list, err := ListCategories(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]CategoryListItem, len(list))
	for i, c := range list {
		out[i] = CategoryListItem{c, n[c.ID]}
	}
	return out, nil
}

func findCategory(ctx context.Context, userID, id string) (*CategoryView, error) {
	return db.First[CategoryView](ctx, "SELECT "+categoryColumns+" FROM categories c WHERE c.user_id = ? AND c.id = ? LIMIT 1", userID, id)
}

func GetCategory(ctx context.Context, userID, id string) (*CategoryView, error) {
	row, err := findCategory(ctx, userID, id)
	if err == nil && row == nil {
		err = errs.NotFound("Category")
	}
	return row, err
}

func nameTaken() error {
	return errs.ForField(errs.Conflict, "A category with this name already exists.", "name")
}

func assertNameFree(ctx context.Context, userID, name, exceptID string) error {
	clash, err := db.First[string](ctx, "SELECT id FROM categories WHERE user_id = ? AND name = ? AND id <> ? LIMIT 1", userID, name, exceptID)
	if err == nil && clash != nil {
		err = nameTaken()
	}
	return err
}

// mapNameViolation: the check in the transaction is the friendly path, the
// unique index on (user, name) the backstop when two writes race.
func mapNameViolation(err error) error {
	if errs.IsUniqueViolation(err) {
		return nameTaken()
	}
	return err
}

func assertParent(ctx context.Context, userID string, in CategoryInput, selfID string) error {
	if in.ParentID == nil {
		return nil
	}
	if *in.ParentID == selfID {
		return errs.ForField(errs.Invalid, "A category cannot be its own parent.", "parentId")
	}
	parent, err := findCategory(ctx, userID, *in.ParentID)
	switch {
	case err != nil:
		return err
	case parent == nil:
		return errs.ForField(errs.Invalid, "Choose a valid parent.", "parentId")
	case parent.ParentID != nil:
		return errs.ForField(errs.Invalid, "Categories can only be nested one level deep.", "parentId")
	case parent.Kind != in.Kind:
		return errs.ForField(errs.Invalid, "A subcategory must have the same type as its parent.", "kind")
	case selfID == "":
		return nil
	}
	children, err := db.Value[int64](ctx, "SELECT count(*) FROM categories WHERE user_id = ? AND parent_id = ?", userID, selfID)
	if err == nil && children > 0 {
		err = errs.ForField(errs.Invalid, "A category with subcategories cannot become a subcategory.", "parentId")
	}
	return err
}

func assertKindMatchesChildren(ctx context.Context, userID, id, kind string) error {
	mismatched, err := db.First[string](ctx, "SELECT id FROM categories WHERE user_id = ? AND parent_id = ? AND kind <> ? LIMIT 1", userID, id, kind)
	if err == nil && mismatched != nil {
		err = errs.ForField(errs.Invalid, "Change the type of its subcategories first.", "kind")
	}
	return err
}

// CreateCategory and every other change to the tree takes locks.Categories: the
// tree rules read other categories, so two concurrent changes could each pass
// them and together break them.
func CreateCategory(ctx context.Context, userID string, in CategoryInput) (*CategoryView, error) {
	created, err := db.TxValue(ctx, locks.Categories(userID), func(ctx context.Context) (*CategoryView, error) {
		if err := assertNameFree(ctx, userID, in.Name, ""); err != nil {
			return nil, err
		}
		if err := assertParent(ctx, userID, in, ""); err != nil {
			return nil, err
		}
		v := in.values()
		v["user_id"] = userID
		row, err := db.InsertRow[CategoryView](ctx, "categories", v)
		if err != nil {
			return nil, err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "category.create", EntityID: row.ID, Summary: &row.Name, After: CategoryFields(*row)})
		return row, err
	})
	return created, mapNameViolation(err)
}

func common(kind, name, icon, color string) CategoryInput {
	return CategoryInput{Name: name, Kind: kind, Icon: &icon, Color: &color}
}

// CommonCategories is the starting set offered while there are no categories.
var CommonCategories = []CategoryInput{
	common("expense", "Groceries", "shopping-cart", "#65a30d"),
	common("expense", "Eating out", "utensils", "#d97706"),
	common("expense", "Housing", "house", "#2563eb"),
	common("expense", "Transport", "car", "#0891b2"),
	common("expense", "Health", "heart-pulse", "#dc2626"),
	common("expense", "Insurance", "shield", "#64748b"),
	common("expense", "Phone and subscriptions", "receipt", "#7c3aed"),
	common("expense", "Leisure", "film", "#db2777"),
	common("expense", "Travel", "plane", "#059669"),
	common("expense", "Gifts and donations", "gift", "#db2777"),
	common("expense", "Taxes", "receipt", "#64748b"),
	common("income", "Salary", "wallet", "#059669"),
	common("income", "Other income", "wallet", "#65a30d"),
}

// AddCommonCategories is refused once the user has any category.
func AddCommonCategories(ctx context.Context, userID string) (int, error) {
	return db.TxValue(ctx, locks.Categories(userID), func(ctx context.Context) (int, error) {
		existing, err := db.First[string](ctx, "SELECT id FROM categories WHERE user_id = ? LIMIT 1", userID)
		if err != nil {
			return 0, err
		}
		if existing != nil {
			return 0, errs.New(errs.Conflict, "You already have categories.")
		}
		for _, in := range CommonCategories {
			if _, err := CreateCategory(ctx, userID, in); err != nil {
				return 0, err
			}
		}
		return len(CommonCategories), nil
	})
}

// UpdateCategoryInTx validates and applies an update inside a transaction that
// holds locks.Categories. The callers (an edit, and the revert of one) each
// write their own change log entry.
func UpdateCategoryInTx(ctx context.Context, userID, id string, in CategoryInput) (before, after CategoryView, err error) {
	row, err := GetCategory(ctx, userID, id)
	if err != nil {
		return before, after, err
	}
	for _, check := range []func() error{
		func() error { return assertNameFree(ctx, userID, in.Name, id) },
		func() error { return assertParent(ctx, userID, in, id) },
		func() error { return assertKindMatchesChildren(ctx, userID, id, in.Kind) },
	} {
		if err := check(); err != nil {
			return before, after, err
		}
	}
	_, err = db.Update(ctx, "categories", in.values(), "user_id = ? AND id = ?", userID, id)
	return *row, CategoryView{ID: id, Name: in.Name, ParentID: in.ParentID, Kind: in.Kind, Color: in.Color, Icon: in.Icon}, err
}

func UpdateCategory(ctx context.Context, userID, id string, in CategoryInput) (*CategoryView, error) {
	err := db.TxLock(ctx, locks.Categories(userID), func(ctx context.Context) error {
		before, after, err := UpdateCategoryInTx(ctx, userID, id, in)
		if err != nil {
			return err
		}
		return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "category.update", EntityID: id, Summary: &after.Name},
			CategoryFields(before), CategoryFields(after))
	})
	if err != nil {
		return nil, mapNameViolation(err)
	}
	return GetCategory(ctx, userID, id)
}

// DeleteCategory leaves its transactions uncategorized, removes its rules and
// budgets, and makes its subcategories top-level categories.
func DeleteCategory(ctx context.Context, userID, id string) error {
	return db.TxLock(ctx, locks.Categories(userID), func(ctx context.Context) error {
		row, err := db.First[model.Category](ctx, "SELECT * FROM categories WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
		if err != nil {
			return err
		}
		if row == nil {
			return errs.NotFound("Category")
		}
		// A payment being split into this category finishes first and is then seen below.
		if err := LockCategoryRows(ctx, userID, []string{id}); err != nil {
			return err
		}
		// What the delete takes along or detaches, so the change log can bring it back.
		children, err := db.All[string](ctx, "SELECT id FROM categories WHERE user_id = ? AND parent_id = ? ORDER BY id", userID, id)
		if err != nil {
			return err
		}
		categorized, err := db.All[string](ctx, "SELECT id FROM transactions WHERE user_id = ? AND category_id = ? ORDER BY id", userID, id)
		if err != nil {
			return err
		}
		parts, err := db.All[string](ctx, "SELECT id FROM transaction_splits WHERE user_id = ? AND category_id = ? ORDER BY id", userID, id)
		if err != nil {
			return err
		}
		rules, err := db.All[model.CategoryRule](ctx, "SELECT * FROM category_rules WHERE user_id = ? AND category_id = ? ORDER BY seq, id", userID, id)
		if err != nil {
			return err
		}
		budgets, err := db.All[model.Budget](ctx, "SELECT * FROM budgets WHERE user_id = ? AND category_id = ? ORDER BY id", userID, id)
		if err != nil {
			return err
		}
		mappings, err := db.All[model.DeductionMapping](ctx, "SELECT * FROM deduction_mappings WHERE user_id = ? AND category_id = ? ORDER BY id", userID, id)
		if err != nil {
			return err
		}
		if _, err := db.Delete(ctx, "categories", "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		before := CategoryFields(CategoryView{Name: row.Name, ParentID: row.ParentID, Kind: row.Kind, Color: row.Color, Icon: row.Icon})
		before["createdAt"] = int64(row.CreatedAt)
		before["childIds"] = children
		// Past the cap only the count is kept and the entry cannot be reverted.
		if len(categorized)+len(parts) > audit.MaxRevertibleIDs {
			before["transactionCount"], before["tooLarge"] = len(categorized), true
		} else {
			before["transactionIds"] = categorized
			if len(parts) > 0 {
				before["splitIds"] = parts
			}
		}
		ruleData := []audit.Snapshot{}
		for _, r := range rules {
			s := RuleFields(CategoryRule{r.ID, r.CategoryID, r.Priority, r.CounterpartyContains, r.DescriptionContains, r.CounterpartyIBAN, r.AmountSign})
			s["id"], s["seq"], s["createdAt"] = r.ID, r.Seq, int64(r.CreatedAt)
			ruleData = append(ruleData, s)
		}
		budgetData := []audit.Snapshot{}
		for _, b := range budgets {
			budgetData = append(budgetData, audit.Snapshot{"id": b.ID, "currency": b.Currency, "amount": b.Amount, "period": b.Period, "createdAt": int64(b.CreatedAt)})
		}
		mappingData := []audit.Snapshot{}
		for _, m := range mappings {
			mappingData = append(mappingData, audit.Snapshot{"id": m.ID, "deductionType": m.DeductionType, "createdAt": int64(m.CreatedAt)})
		}
		before["rules"], before["budgets"], before["deductionMappings"] = ruleData, budgetData, mappingData
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "category.delete", EntityID: id, Summary: &row.Name, Before: before})
		return err
	})
}

func requireCategory(ctx context.Context, userID string, id *string) error {
	if id == nil {
		return nil
	}
	_, err := GetCategory(ctx, userID, *id)
	return err
}

// AssignCategory sets or clears a transaction's category. A manual choice is never overwritten by rules.
func AssignCategory(ctx context.Context, userID, transactionID string, categoryID *string) error {
	return db.TxLock(ctx, locks.Categories(userID), func(ctx context.Context) error {
		// The row's write lock first, so the category recorded as "before" is the committed one.
		if err := locks.TransactionRow(ctx, userID, transactionID); err != nil {
			return err
		}
		found, err := db.First[model.Transaction](ctx, "SELECT * FROM transactions WHERE user_id = ? AND id = ? LIMIT 1", userID, transactionID)
		if err != nil {
			return err
		}
		if found == nil {
			return errs.NotFound("Transaction")
		}
		if err := requireCategory(ctx, userID, categoryID); err != nil {
			return err
		}
		if _, err := db.Update(ctx, "transactions", db.Values{"category_id": categoryID}, "user_id = ? AND id = ?", userID, transactionID); err != nil {
			return err
		}
		return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "transaction.update", EntityID: transactionID,
			Summary: audit.TransactionSummary(found.CounterpartyName, found.BookingDate)},
			audit.Snapshot{"categoryId": found.CategoryID}, audit.Snapshot{"categoryId": categoryID})
	})
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

type AssignOptions struct {
	// OnlyUncategorized also leaves out payments with a category: the list of
	// uncategorized payments shows a split one when only a part has none.
	OnlyUncategorized bool `json:"onlyUncategorized"`
}

// AssignCategories sets or clears the category of several payments as one
// change, undone as one. Ids that are not the user's (or are gone) are left
// out, as are payments that already have it. It returns how many changed.
func AssignCategories(ctx context.Context, userID string, transactionIDs []string, categoryID *string, opts AssignOptions) (int, error) {
	return db.TxValue(ctx, locks.Categories(userID), func(ctx context.Context) (int, error) {
		if err := requireCategory(ctx, userID, categoryID); err != nil {
			return 0, err
		}
		// Row locks first, so the categories recorded as "before" are the committed ones.
		if err := locks.TransactionRows(ctx, userID, transactionIDs); err != nil {
			return 0, err
		}
		type row struct {
			ID         string  `db:"id"`
			CategoryID *string `db:"category_id"`
		}
		rows, err := db.All[row](ctx, "SELECT id, category_id FROM transactions WHERE user_id = ? AND id IN (?) ORDER BY id", userID, transactionIDs)
		if err != nil {
			return 0, err
		}
		var changed []string
		// What each payment had before ("" for none), for the change log.
		byCategory := map[string][]string{}
		for _, r := range rows {
			if str(r.CategoryID) != str(categoryID) && !(opts.OnlyUncategorized && r.CategoryID != nil) {
				changed = append(changed, r.ID)
				byCategory[str(r.CategoryID)] = append(byCategory[str(r.CategoryID)], r.ID)
			}
		}
		if len(changed) == 0 {
			return 0, nil
		}
		if _, err := db.Update(ctx, "transactions", db.Values{"category_id": categoryID}, "user_id = ? AND id IN (?)", userID, changed); err != nil {
			return 0, err
		}
		verb := "Categorized"
		if categoryID == nil {
			verb = "Uncategorized"
		}
		summary := verb + " " + plural(len(changed), "transaction")
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "transaction.categorize", EntityID: "*", Summary: &summary,
			After: audit.Snapshot{"categorized": len(changed), "categoryId": categoryID, "byCategory": byCategory}})
		return len(changed), err
	})
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
