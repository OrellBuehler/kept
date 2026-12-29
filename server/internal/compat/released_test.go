package compat_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/web"
)

func readRequests(t *testing.T) []appRequest {
	var out []appRequest
	if err := json.Unmarshal(must(os.ReadFile(filepath.Join(fixtures, "app-compat", "requests.json")))(t), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestReleased: what an installed app sends stays in the list of requests that are replayed.
func TestReleased(t *testing.T) {
	var app struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(must(os.ReadFile("../../../package.json"))(t), &app); err != nil {
		t.Fatal(err)
	}
	var now []string
	for _, r := range readRequests(t) {
		if r.Edits != nil {
			// A form may come to change more than it did.
			r.Edits.Changes = nil
		}
		var line strings.Builder
		e := json.NewEncoder(&line)
		e.SetEscapeHTML(false)
		if err := e.Encode(r); err != nil {
			t.Fatal(err)
		}
		now = append(now, strings.TrimSpace(line.String()))
	}

	path := filepath.Join(fixtures, "app-compat", "released.txt")
	lines := strings.Split(strings.TrimSpace(string(must(os.ReadFile(path))(t))), "\n")
	for _, line := range lines[1:] {
		if !slices.Contains(now, line) {
			t.Errorf("requests.json no longer has %s", line)
		}
	}
	if t.Failed() {
		return
	}
	current := "Kept " + app.Version
	if os.Getenv("RECORD_APP_RELEASE") != "" {
		if err := os.WriteFile(path, []byte(current+"\n"+strings.Join(now, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	} else if lines[0] != current {
		t.Errorf("%s is of %s. Record what this version promises: RECORD_APP_RELEASE=1 go test ./internal/compat -run TestReleased", path, lines[0])
	}
}

// TestActionsAreReplayed: an action the apps name has a request in the list.
func TestActionsAreReplayed(t *testing.T) {
	var sources strings.Builder
	for _, dir := range []string{"androidApp/src/androidMain", "shared/src/commonMain", "iosApp/Kept"} {
		err := filepath.WalkDir(filepath.Join("../../../mobile", dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || filepath.Ext(path) != ".kt" && filepath.Ext(path) != ".swift" {
				return err
			}
			data, err := os.ReadFile(path)
			sources.Write(data)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	code := sources.String()

	sent, edits := map[string]bool{}, map[string]bool{}
	action := regexp.MustCompile(`^POST pages/([^?]+)\?_action=(\w+)`)
	for _, r := range readRequests(t) {
		if m := action.FindStringSubmatch(r.Request); m != nil {
			if p := web.AppPage(m[1]); p != nil {
				name := p.App + "?" + m[2]
				sent[name] = true
				edits[name] = edits[name] || r.Edits != nil
			}
		}
	}
	used := 0
	for _, p := range web.Pages() {
		for name := range p.Actions {
			if p.App == "" || !strings.Contains(code, `"`+name+`"`) {
				continue
			}
			used++
			full := p.App + "?" + name
			if !sent[full] {
				t.Errorf("the apps use %s: add what they send to requests.json", full)
			} else if (strings.HasPrefix(name, "update") || strings.HasPrefix(name, "edit")) && !edits[full] {
				t.Errorf("say in requests.json what the form of %s edits, so that a field it does not know keeps its value", full)
			}
		}
	}
	if used <= 80 {
		t.Errorf("only %d actions found in the apps", used)
	}
}
