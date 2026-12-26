package paperless

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/crypto"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
)

// How many linked documents are compared with the new address.
const sampleSize = 3

const differentServerHint = `The documents Kept imported are not on this server. If it is another or a reinstalled Paperless server, turn on "This is a different Paperless server".`

type sample struct {
	PaperlessID   int64  `db:"paperless_id"`
	ContentSha256 string `db:"content_sha256"`
}

func documentMatches(ctx context.Context, c *Client, s sample) (bool, error) {
	d, err := fetch(ctx, c, "documents/"+strconv.FormatInt(s.PaperlessID, 10), request{}, func(sh *shape, v value) document {
		get := sh.object(v)
		d := document{}
		if sh.bad {
			return d
		}
		d.id = sh.int(get("id"))
		d.mimeType = sh.nullishString(get("mime_type"))
		d.archivedFileName = sh.nullishString(get("archived_file_name"))
		return d
	})
	var data []byte
	if err == nil {
		data, err = fetchPDF(ctx, c, d.id, d.mimeType, d.archivedFileName)
	}
	// "This server does not have that document", as opposed to "could not ask".
	if hasCode(err, "not_found", "forbidden", "wrong_type", "too_large", "bad_request") {
		return false, nil
	}
	if err != nil || data == nil {
		return false, err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]) == s.ContentSha256, nil
}

// verifySameServer: an address change keeps the links to the old server's
// documents, which is only right when the new address is the same server. It
// compares the content hash recorded at sync time of a few linked documents with
// what the new address serves; at least one must match.
func verifySameServer(ctx context.Context, existing *ConnectionRow, baseURL string, in SaveConnectionInput) error {
	samples, err := db.All[sample](ctx, "SELECT paperless_id, content_sha256 FROM paperless_documents WHERE user_id = ? AND connection_id = ? AND status = 'imported' AND bill_id IS NOT NULL AND content_sha256 IS NOT NULL ORDER BY modified DESC, paperless_id LIMIT ?",
		existing.UserID, existing.ID, sampleSize)
	// Nothing recorded to compare with, and no link that could go wrong.
	if err != nil || len(samples) == 0 {
		return err
	}
	token := in.token()
	if token == "" {
		if token, err = crypto.Decrypt(existing.TokenEncrypted); err != nil {
			return err
		}
	}
	c, err := NewClient(ClientOptions{
		BaseURL: baseURL, Token: token, AllowInsecureTLS: in.AllowInsecureTLS,
		Timeout: testTimeout, DownloadTimeout: testTimeout * 3,
		// The new address is not saved yet, so it gets the same private-network check as saving it.
		PublicOnly: !in.AllowPrivateNetwork,
	})
	if err != nil {
		return err
	}
	for _, s := range samples {
		matches, err := documentMatches(ctx, c, s)
		if err != nil {
			return errs.ForField(errs.Invalid, "Kept could not check the new address: "+DescribeError(err), "baseUrl")
		}
		if matches {
			return nil
		}
	}
	return errs.ForField(errs.Invalid, differentServerHint, "baseUrl")
}

// SaveConnectionVerified is SaveConnection, but an address change is first
// checked against the stored documents.
func SaveConnectionVerified(ctx context.Context, userID string, in SaveConnectionInput) (*SaveConnectionResult, error) {
	existing, err := GetConnectionRow(ctx, userID)
	if err != nil {
		return nil, err
	}
	if existing != nil && in.token() == "" {
		// Without a new token the stored one is used for the check; if it cannot be read, ask for it.
		unreadable, err := isTokenUnreadable(existing)
		if err != nil {
			return nil, err
		}
		if unreadable {
			return nil, errs.ForField(errs.Invalid, newError("token_unreadable").Message, "token")
		}
	}
	if existing != nil && !in.DifferentInstance {
		// SaveConnection reports an invalid address on the field.
		baseURL, err := NormalizeBaseURL(in.BaseURL)
		if err == nil && baseURL != existing.BaseURL {
			if tokenReentryRequired(existing, baseURL, in.token()) {
				return nil, tokenReentryError()
			}
			if err := verifySameServer(ctx, existing, baseURL, in); err != nil {
				return nil, err
			}
		}
	}
	return SaveConnection(ctx, userID, in)
}
