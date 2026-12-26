package ledger

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/crypto"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/js"
)

const MaxLogoBytes = 512 * 1024

var (
	svgProlog = regexp.MustCompile(`^\x{feff}?[` + space + `]*(<\?xml[^>]*\?>)?`)
	svgStart  = regexp.MustCompile(`^(<!doctype[^>]*>[` + space + `]*)?<svg[` + space + `>]`)
)

// SniffLogo detects the image type from the content, "" for none; the declared
// type and file name are ignored.
func SniffLogo(b []byte) string {
	s := string(b)
	switch {
	case len(b) > 8 && strings.HasPrefix(s, "\x89PNG\r\n\x1a\n"):
		return "image/png"
	case len(b) > 3 && strings.HasPrefix(s, "\xff\xd8\xff"):
		return "image/jpeg"
	case len(b) > 12 && s[:4] == "RIFF" && s[8:12] == "WEBP":
		return "image/webp"
	case isSvg(strings.ToValidUTF8(s[:min(len(s), 2048)], "\uFFFD")):
		return "image/svg+xml"
	}
	return ""
}

// isSvg skips the comments one by one: a repeated group in the pattern takes
// exponential time on crafted files in a backtracking engine.
func isSvg(head string) bool {
	trimStart := func(s string) string { return strings.TrimLeftFunc(s, js.IsSpace) }
	rest := trimStart(head[len(svgProlog.FindString(asciiLower(head))):])
	for strings.HasPrefix(rest, "<!--") {
		end := strings.Index(rest[4:], "-->")
		if end < 0 {
			return false
		}
		rest = trimStart(rest[4+end+3:])
	}
	return svgStart.MatchString(asciiLower(rest))
}

type StoredLogo struct {
	Bytes []byte `json:"bytes"`
	Mime  string `json:"mime"`
}

func logoRefused(message string) error { return errs.ForField(errs.Invalid, message, "logo") }

// PrepareLogo validates an upload by content and returns what should be stored
// (SVGs are sanitized).
func PrepareLogo(b []byte) (StoredLogo, error) {
	switch {
	case len(b) == 0:
		return StoredLogo{}, logoRefused("The file is empty.")
	case len(b) > MaxLogoBytes:
		return StoredLogo{}, logoRefused(fmt.Sprintf("The logo is larger than %d KB.", MaxLogoBytes/1024))
	}
	mime := SniffLogo(b)
	switch mime {
	case "":
		return StoredLogo{}, logoRefused("Choose a PNG, JPEG, WebP or SVG image.")
	case "image/svg+xml":
		if !utf8.Valid(b) {
			return StoredLogo{}, logoRefused("The SVG could not be used safely.")
		}
		clean, err := SanitizeSvg(string(b))
		if err != nil {
			return StoredLogo{}, logoRefused("The SVG could not be used safely.")
		}
		b = []byte(clean)
	}
	return StoredLogo{b, mime}, nil
}

// SetInstitutionLogo stores an upload and returns its version.
func SetInstitutionLogo(ctx context.Context, userID, id string, upload []byte) (string, error) {
	logo, err := PrepareLogo(upload)
	if err != nil {
		return "", err
	}
	version := crypto.SHA256(string(logo.Bytes))[:16]
	return version, writeLogo(ctx, userID, id, db.Values{"logo": logo.Bytes, "logo_mime": logo.Mime, "logo_version": version}, &version)
}

func RemoveInstitutionLogo(ctx context.Context, userID, id string) error {
	return writeLogo(ctx, userID, id, db.Values{"logo": nil, "logo_mime": nil, "logo_version": nil}, nil)
}

// writeLogo: the change log names the image by its version only, never its bytes.
func writeLogo(ctx context.Context, userID, id string, values db.Values, version *string) error {
	return db.Tx(ctx, func(ctx context.Context) error {
		before, err := findInstitution(ctx, userID, id)
		if err != nil {
			return err
		}
		if _, err := db.Update(ctx, "institutions", values, "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "institution.update", EntityID: id, Summary: &before.Name},
			audit.Snapshot{"logoVersion": before.LogoVersion}, audit.Snapshot{"logoVersion": version})
	})
}

type InstitutionLogo struct {
	StoredLogo
	Version string `json:"version"`
}

func ReadInstitutionLogo(ctx context.Context, userID, id string) (*InstitutionLogo, error) {
	type row struct {
		Logo    []byte  `db:"logo"`
		Mime    *string `db:"logo_mime"`
		Version *string `db:"logo_version"`
	}
	r, err := db.First[row](ctx, "SELECT logo, logo_mime, logo_version FROM institutions WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
	switch {
	case err != nil:
		return nil, err
	case r == nil:
		return nil, errs.NotFound("Bank or provider")
	case r.Logo == nil || str(r.Mime) == "" || str(r.Version) == "":
		return nil, errs.NotFound("Logo")
	}
	return &InstitutionLogo{StoredLogo{r.Logo, *r.Mime}, *r.Version}, nil
}
