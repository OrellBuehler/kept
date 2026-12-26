package imports

import (
	"context"

	"github.com/OrellBuehler/kept/server/internal/auth"
)

type inboxView struct {
	Enabled  bool    `json:"enabled"`
	Folder   *string `json:"folder"`
	LastScan *int64  `json:"lastScan"`
	Entries  []any   `json:"entries"`
}

// watchFolder is what the upload page needs of the watch folder. Without one it
// is shown as off and nothing can be reviewed.
var watchFolder = struct {
	configured func() bool
	view       func(ctx context.Context, userID, username string) (any, error)
	review     func(ctx context.Context, user *auth.SessionUser, entryID string) (string, error)
}{
	configured: func() bool { return false },
	view:       func(context.Context, string, string) (any, error) { return inboxView{}, nil },
}
