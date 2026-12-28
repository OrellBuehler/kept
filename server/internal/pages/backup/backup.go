// Package backup answers the pages under /admin/backup.
package backup

import (
	"io"
	"log"
	"os"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/backup"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/web"
)

func load(e *web.Event) (any, error) {
	admin, err := e.RequireAdmin()
	if err != nil {
		return nil, err
	}
	// Backups copy the SQLite file; with PostgreSQL the page only explains the alternatives.
	database := "postgres"
	var scheduled any
	if !db.IsPostgres() {
		database = "sqlite"
		config, err := backup.ReadConfig(os.Getenv)
		if err != nil {
			return nil, err
		}
		if config != nil {
			files, err := backup.List(config.Dir)
			if err != nil {
				return nil, err
			}
			scheduled = web.M{"dir": config.Dir, "keep": config.Keep, "backups": files}
		}
	}
	mode, err := auth.AdminConfirmMode(e.Ctx, admin.ID)
	if err != nil {
		return nil, err
	}
	return web.M{"database": database, "confirmMode": mode, "scheduled": scheduled}, nil
}

// refusal is the answer to a confirmation that failed, noted in the admin log.
func refusal(e *web.Event, admin auth.UserRef, failed error) (any, error) {
	status, errors, ok := auth.ConfirmationRefusal(failed)
	if !ok {
		return nil, failed
	}
	var err error
	record := func(details string) error {
		return auth.RecordAdminAction(e.Ctx, admin, "admin_confirm_failed", auth.AdminActionDetails{Details: details})
	}
	switch errs.As(failed).Code {
	case auth.RateLimitedCode:
		err = auth.RecordConfirmationRateLimited(e.Ctx, admin)
	case auth.InvalidCredentials:
		err = record("reason=password")
	case auth.InvalidCode:
		err = record("reason=code")
	}
	if err != nil {
		return nil, err
	}
	return web.Fail(status, web.M{"errors": errors})
}

// download confirms the password and hands back a one-time link; the GET
// endpoint records the download.
func download(e *web.Event) (any, error) {
	user, err := e.RequireAdmin()
	if err != nil {
		return nil, err
	}
	if db.IsPostgres() {
		return web.Error(404, "Not found")
	}
	f, err := e.Form()
	if err != nil {
		return nil, err
	}
	p := form.Parse(f)
	password, code := auth.AdminPasswordField(p, "adminPassword"), auth.AdminCodeField(p, "adminCode")
	if !p.OK() {
		return web.Fail(400, web.M{"errors": p.Errors()})
	}
	admin := auth.UserRef{ID: user.ID, Username: user.Username}
	sessionID := ""
	if e.Session != nil {
		sessionID = e.Session.ID
	}
	if err := auth.ConfirmAdmin(e.Ctx, admin.ID, sessionID, password, code, auth.AdminActionLimiter); err != nil {
		return refusal(e, admin, err)
	}
	token := auth.IssueDownloadToken(admin.ID, clock.Now().Ms())
	if err := auth.RecordAdminAction(e.Ctx, admin, "backup_link_issued", auth.AdminActionDetails{}); err != nil {
		return nil, err
	}
	return web.M{"downloadUrl": "/admin/backup/download?token=" + token}, nil
}

func get(e *web.Event) (*web.Response, error) {
	user, err := e.RequireAdmin()
	if err != nil {
		return nil, err
	}
	if db.IsPostgres() {
		return nil, web.NewError(404, "Not found")
	}
	if !auth.ConsumeDownloadToken(e.Query("token"), user.ID, clock.Now().Ms()) {
		return nil, web.NewError(403, "Confirm your password on the backup page to download.")
	}
	admin := auth.UserRef{ID: user.ID, Username: user.Username}
	record := func(outcome string) error {
		return auth.RecordAdminAction(e.Ctx, admin, "backup_download", auth.AdminActionDetails{Details: "outcome=" + outcome})
	}
	// Audited before anything is created or streamed: a download that starts always has its row.
	if err := record("started"); err != nil {
		return nil, err
	}
	copied, err := backup.CreateDownload(e.Ctx, db.Current())
	if err != nil {
		log.Printf("backup download failed %s", errs.Describe(err))
		if err := record("failed"); err != nil {
			return nil, err
		}
		return nil, web.NewError(500, "The backup could not be created. Check the server log.")
	}
	res := web.NewResponse(200, "application/vnd.sqlite3", nil).
		Set("Content-Length", strconv.FormatInt(copied.Size, 10)).
		Set("Content-Disposition", `attachment; filename="`+copied.FileName+`"`).
		Set("X-Content-Type-Options", "nosniff").
		Set("Cache-Control", "private, no-store")
	res.Stream = func(w io.Writer) error {
		defer copied.Content.Close()
		_, err := io.Copy(w, copied.Content)
		return err
	}
	return res, nil
}

// head keeps a HEAD request from running get: it would use up the one-time
// link and make a backup nobody receives.
func head(*web.Event) (*web.Response, error) {
	return web.NewResponse(405, "", nil).Set("Allow", "GET"), nil
}

func init() {
	web.RegisterPage(web.Page{Route: "(app)/admin/backup", Load: load, Actions: map[string]web.Action{"download": download}})
	web.RegisterEndpoint(web.Endpoint{Route: "(app)/admin/backup/download", Methods: map[string]web.Handler{"GET": get, "HEAD": head}})
}
