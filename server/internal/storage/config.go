package storage

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type S3Config struct {
	Bucket string
	// Endpoint is the service URL without the bucket; "" means AWS.
	Endpoint        string
	Region          string
	AccessKeyID     string
	SecretAccessKey string
	// Prefix inside the bucket, without a trailing slash.
	Prefix string
	// VirtualHosted puts the bucket in the host name instead of the path.
	VirtualHosted bool
}

type Config struct {
	// Dir is the absolute directory of the local files, when S3 is nil.
	Dir string
	S3  *S3Config
}

var postgresURL = regexp.MustCompile(`^(?i)postgres(ql)?://`)

// ReadConfig: local files are the default, in KEPT_STORAGE_DIR or next to the
// database file. KEPT_STORAGE=s3 selects a bucket. Messages name variables,
// never their values.
func ReadConfig() (Config, error) {
	get := func(k string) string { return strings.TrimSpace(os.Getenv(k)) }
	invalid := func(problems ...string) (Config, error) {
		return Config{}, errors.New("Invalid storage configuration (" + strings.Join(problems, "; ") + ")")
	}
	kind := os.Getenv("KEPT_STORAGE")
	if kind != "" && kind != "fs" && kind != "s3" {
		return invalid(`KEPT_STORAGE: Invalid option: expected one of "fs"|"s3"`)
	}
	if kind == "s3" {
		c := S3Config{Bucket: get("KEPT_S3_BUCKET"), Endpoint: os.Getenv("KEPT_S3_ENDPOINT"), Region: get("KEPT_S3_REGION"),
			AccessKeyID: os.Getenv("KEPT_S3_ACCESS_KEY_ID"), SecretAccessKey: os.Getenv("KEPT_S3_SECRET_ACCESS_KEY"),
			Prefix: strings.TrimSuffix(get("KEPT_S3_PREFIX"), "/")}
		var problems []string
		if c.Endpoint != "" {
			u, err := url.Parse(c.Endpoint)
			switch {
			case err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "":
				problems = append(problems, "KEPT_S3_ENDPOINT: Invalid URL")
			case u.User != nil:
				problems = append(problems, "KEPT_S3_ENDPOINT: must not contain credentials")
			case u.RawQuery != "" || u.Fragment != "" || u.ForceQuery:
				problems = append(problems, "KEPT_S3_ENDPOINT: must not contain a query or fragment")
			}
			c.Endpoint = strings.TrimRight(c.Endpoint, "/")
		}
		if c.Region == "" {
			c.Region = "us-east-1"
		}
		if c.Prefix != "" && (checkKey(c.Prefix) != nil) {
			problems = append(problems, "KEPT_S3_PREFIX: must be a relative path without empty or dot segments")
		}
		style := os.Getenv("KEPT_S3_VIRTUAL_HOSTED_STYLE")
		if !slices.Contains([]string{"", "true", "false"}, style) {
			problems = append(problems, `KEPT_S3_VIRTUAL_HOSTED_STYLE: Invalid option: expected one of "true"|"false"`)
		}
		c.VirtualHosted = style == "true"
		if len(problems) == 0 {
			for _, v := range [][2]string{{"KEPT_S3_BUCKET", c.Bucket}, {"KEPT_S3_ACCESS_KEY_ID", c.AccessKeyID}, {"KEPT_S3_SECRET_ACCESS_KEY", c.SecretAccessKey}} {
				if v[1] == "" {
					problems = append(problems, v[0]+": required when KEPT_STORAGE is s3")
				}
			}
		}
		if len(problems) > 0 {
			return invalid(problems...)
		}
		return Config{S3: &c}, nil
	}
	dir := get("KEPT_STORAGE_DIR")
	if dir == "" {
		// With PostgreSQL there is no data directory to default to.
		if postgresURL.MatchString(get("DATABASE_URL")) {
			return invalid("KEPT_STORAGE_DIR: required with PostgreSQL unless KEPT_STORAGE is s3")
		}
		path, set := os.LookupEnv("DATABASE_PATH")
		if !set {
			path = "./data/kept.db"
		}
		if path == ":memory:" {
			return invalid("KEPT_STORAGE_DIR: required when DATABASE_PATH is :memory:")
		}
		dir = filepath.Dir(path)
	}
	abs, err := filepath.Abs(dir)
	return Config{Dir: abs}, err
}
