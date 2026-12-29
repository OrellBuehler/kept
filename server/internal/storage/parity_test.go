package storage_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/parity"
	"github.com/OrellBuehler/kept/server/internal/storage"
)

func TestParity(t *testing.T) {
	// The recorded working directory, which a relative directory is resolved from.
	const recordedRoot = "/home/user/kept"
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	parity.Run(t, parity.Funcs{
		"storage/config.readStorageConfig": func(env map[string]string) (any, error) {
			c, err := storage.ReadConfig(func(k string) (string, bool) { v, ok := env[k]; return v, ok })
			if err != nil {
				return nil, err
			}
			if c.S3 == nil {
				dir := c.Dir
				if rest, ok := strings.CutPrefix(dir, cwd); ok {
					dir = recordedRoot + rest
				}
				return jsonx.Object{{Key: "kind", Value: "fs"}, {Key: "dir", Value: dir}}, nil
			}
			s := c.S3
			out := jsonx.Object{{Key: "kind", Value: "s3"}, {Key: "bucket", Value: s.Bucket}}
			if s.Endpoint != "" {
				out = append(out, jsonx.Member{Key: "endpoint", Value: s.Endpoint})
			}
			return append(out, jsonx.Object{{Key: "region", Value: s.Region}, {Key: "accessKeyId", Value: s.AccessKeyID},
				{Key: "secretAccessKey", Value: s.SecretAccessKey}, {Key: "prefix", Value: s.Prefix}, {Key: "virtualHostedStyle", Value: s.VirtualHosted}}...), nil
		},
		"storage/s3.s3ClientEndpoint": func(c struct {
			Endpoint           string `json:"endpoint"`
			Bucket             string `json:"bucket"`
			VirtualHostedStyle bool   `json:"virtualHostedStyle"`
		}) *string {
			if v := storage.ClientEndpoint(c.Endpoint, c.Bucket, c.VirtualHostedStyle); v != "" {
				return &v
			}
			return nil
		},
		"storage/s3.s3PutTimeoutMs": func(_ context.Context, bytes int64, base *int64) int64 {
			b := 60 * time.Second
			if base != nil {
				b = time.Duration(*base) * time.Millisecond
			}
			return storage.PutTimeout(bytes, b).Milliseconds()
		},
	}, parity.Skip{
		"storage.setStore":              "swaps the store of the recording process; the replay installs its own",
		"storage.sweepStaleStorageTemp": "the test builds old temporary files in its own directory, which is not recorded; covered by storage_test.go",
	})
}
