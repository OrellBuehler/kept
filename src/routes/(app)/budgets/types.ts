import type { CategoryOption } from "$lib/category-types";
import type { Minor, ShareBasis } from "$lib/money";

interface BudgetedCategory {
  categoryId: string;
  categoryName: string;
  parentName: string | null;
  color: string | null;
  icon: string | null;
  /**
   * Includes subcategories. A monthly budget leaves out the ones with a yearly
   * budget of their own.
   */
  spent: Minor;
}

export interface BudgetRow extends BudgetedCategory {
  budgetId: string;
  budget: Minor;
  /** Budget minus spent; negative when over. */
  remaining: Minor;
  over: boolean;
}

export interface BudgetSection {
  rows: BudgetRow[];
  /** Without the budgets that are already in one on their parent. */
  totalBudget: Minor;
  totalSpent: Minor;
}

/** The monthly budgets of a currency, with the yearly ones in `yearly`. */
export interface BudgetCurrency extends BudgetSection {
  currency: string;
  /** The month's spending without a budget of either kind. */
  unbudgeted: BudgetedCategory[];
  /** Spent is from January to the end of the month. Missing on the old server. */
  yearly?: BudgetSection;
}

export interface BudgetsData {
  /** "YYYY-MM", like the other months here. */
  month: string;
  basis: ShareBasis;
  hasShared: boolean;
  currentMonth: string;
  previousMonth: string;
  nextMonth: string;
  report: { month: string; currencies: BudgetCurrency[] };
  categories: CategoryOption[];
  currencies: string[];
}
