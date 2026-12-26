package main

import (
	_ "embed"
	"encoding/json"
	"maps"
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

// TestRoutes: the server answers everything the web app and the apps can call, and nothing else.
func TestRoutes(t *testing.T) {
	var want struct {
		Pages     map[string]page     `json:"pages"`
		Endpoints map[string]endpoint `json:"endpoints"`
	}
	if err := json.Unmarshal(routesJSON, &want); err != nil {
		t.Fatal(err)
	}
	pages, endpoints := map[string]page{}, map[string]endpoint{}
	for id, p := range web.Pages() {
		pages[id] = page{p.App, p.Load != nil, names(p.Actions)}
	}
	for id, e := range web.Endpoints() {
		endpoints[id] = endpoint{e.App, names(e.Methods)}
	}
	compare(t, "page", want.Pages, pages)
	compare(t, "endpoint", want.Endpoints, endpoints)
}

func names[V any](m map[string]V) []string { return append([]string{}, slices.Sorted(maps.Keys(m))...) }

func compare[T any](t *testing.T, kind string, want, got map[string]T) {
	for id, w := range want {
		if g, ok := got[id]; !ok {
			t.Errorf("%s %q is missing", kind, id)
		} else if !reflect.DeepEqual(w, g) {
			t.Errorf("%s %q: want %+v, got %+v", kind, id, w, g)
		}
	}
	for id := range got {
		if _, ok := want[id]; !ok {
			t.Errorf("%s %q is not one of the web app's", kind, id)
		}
	}
}
