package imports

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/ledger"
)

// Continuation says where the flow goes after an upload.
type Continuation struct {
	Meta         PendingMeta `json:"meta"`
	NeedsMapping bool        `json:"needsMapping"`
}

func importableAccount(ctx context.Context, userID, accountID string) (*ledger.AccountView, error) {
	account, err := ledger.GetAccount(ctx, userID, accountID, "")
	if err != nil {
		return nil, err
	}
	if account.Archived {
		return nil, errs.ForField(errs.Invalid, "This account is archived; unarchive it to import into it.", "accountId")
	}
	return account, nil
}

func AssertUploadSize(file *form.File) error {
	if len(file.Data) > MaxUploadBytes {
		return tooLarge()
	}
	return nil
}

func continuation(ctx context.Context, userID string, meta PendingMeta) (Continuation, error) {
	needsMapping := false
	if !IsStatementFormat(meta.Format) {
		saved, err := GetCsvProfile(ctx, userID, meta.AccountID)
		if err != nil {
			return Continuation{}, err
		}
		needsMapping = saved == nil
	}
	return Continuation{Meta: meta, NeedsMapping: needsMapping}, nil
}

// StartUpload stores a file for an account of the user that is not archived and
// says where the flow continues: csv and xlsx without a saved mapping go to the
// mapping page first.
func StartUpload(ctx context.Context, userID, accountID string, file *form.File) (Continuation, error) {
	account, err := importableAccount(ctx, userID, accountID)
	if err != nil {
		return Continuation{}, err
	}
	if err := AssertUploadSize(file); err != nil {
		return Continuation{}, err
	}
	meta, err := StorePending(ctx, userID, NewUpload{AccountID: account.ID, FileName: file.Name, Bytes: file.Data})
	if err != nil {
		return Continuation{}, err
	}
	return continuation(ctx, userID, meta)
}

// ChangePendingAccount moves a pending upload to another account of the user and
// continues like StartUpload. A file of the watch folder that waits for review
// follows it.
func ChangePendingAccount(ctx context.Context, userID, pendingID, accountID string) (Continuation, error) {
	meta, err := GetPendingMeta(ctx, userID, pendingID)
	if err != nil {
		return Continuation{}, err
	}
	account, err := importableAccount(ctx, userID, accountID)
	if err != nil {
		return Continuation{}, err
	}
	err = db.Tx(ctx, func(ctx context.Context) error {
		moved, err := db.Update(ctx, "pending_imports", db.Values{"account_id": account.ID},
			"user_id = ? AND id = ? AND expires_at >= ?", userID, meta.ID, clock.Now())
		if err != nil {
			return err
		}
		if moved == 0 {
			return errs.NotFound("Upload")
		}
		_, err = db.Update(ctx, "inbox_files",
			db.Values{"account_id": account.ID, "reason": "Moved to this account. Check it before importing."},
			"user_id = ? AND sha256 = ? AND account_id = ? AND status = 'review'", userID, meta.Sha256, meta.AccountID)
		return err
	})
	if err != nil {
		return Continuation{}, err
	}
	meta.AccountID = account.ID
	return continuation(ctx, userID, meta)
}
