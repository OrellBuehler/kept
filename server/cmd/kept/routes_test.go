package main

import (
	_ "embed"
	"encoding/json"
	"maps"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/web"
)

//go:embed routes.json
var routesJSON []byte

type page struct {
	App     string   `json:"app"`
	Load    bool     `json:"load"`
	Actions []string `json:"actions"`
}

type endpoint struct {
	App     string   `json:"app"`
	Methods []string `json:"methods"`
}

type routes struct {
	Pages     map[string]page     `json:"pages"`
	Endpoints map[string]endpoint `json:"endpoints"`
}

// TestRoutes: routes.json lists what the server answers. The build of the web app reads it, and a page or
// action that goes missing shows in it. After a change: UPDATE_ROUTES=1 go test ./cmd/kept
func TestRoutes(t *testing.T) {
	now := routes{map[string]page{}, map[string]endpoint{}}
	for id, p := range web.Pages() {
		now.Pages[id] = page{p.App, p.Load != nil, names(p.Actions)}
	}
	for id, e := range web.Endpoints() {
		now.Endpoints[id] = endpoint{e.App, names(e.Methods)}
	}
	if os.Getenv("UPDATE_ROUTES") != "" {
		text, err := json.MarshalIndent(now, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile("routes.json", append(text, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	var listed routes
	if err := json.Unmarshal(routesJSON, &listed); err != nil {
		t.Fatal(err)
	}
	compare(t, "page", listed.Pages, now.Pages)
	compare(t, "endpoint", listed.Endpoints, now.Endpoints)
}

func names[V any](m map[string]V) []string { return append([]string{}, slices.Sorted(maps.Keys(m))...) }

func compare[T any](t *testing.T, kind string, listed, now map[string]T) {
	for id, l := range listed {
		if n, ok := now[id]; !ok {
			t.Errorf("%s %q is gone", kind, id)
		} else if !reflect.DeepEqual(l, n) {
			t.Errorf("%s %q: listed as %+v, is %+v", kind, id, l, n)
		}
	}
	for id := range now {
		if _, ok := listed[id]; !ok {
			t.Errorf("%s %q is not listed: UPDATE_ROUTES=1 go test ./cmd/kept", kind, id)
		}
	}
}
