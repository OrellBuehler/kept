// Package example gives the tests the documented example identifiers of
// src/lib/testing/fixtures/values.ts, so that no test repeats an IBAN-shaped literal.
package example

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sync"
)

var values = sync.OnceValue(func() map[string]string {
	_, here, _, _ := runtime.Caller(0)
	text, err := os.ReadFile(filepath.Join(filepath.Dir(here), "../../../src/lib/testing/fixtures/values.ts"))
	if err != nil {
		panic(err)
	}
	out := map[string]string{}
	for _, m := range regexp.MustCompile(`export const (\w+) = "([^"]*)";`).FindAllSubmatch(text, -1) {
		out[string(m[1])] = string(m[2])
	}
	return out
})

// Value is the constant with this name, e.g. "IBAN_CH".
func Value(name string) string {
	v, ok := values()[name]
	if !ok {
		panic("no example value " + name)
	}
	return v
}
