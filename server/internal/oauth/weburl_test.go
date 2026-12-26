package oauth

import "testing"

func TestParseURL(t *testing.T) {
	for raw, want := range map[string]string{
		"https://EXAMPLE.org:443/a b":     "https://example.org/a%20b",
		"HTTP://LocalHost:80":             "http://localhost/",
		"http://127.1:5/x":                "http://127.0.0.1:5/x",
		"http://0x7f.0.0.1/":              "http://127.0.0.1/",
		"http://1.2.3.4./":                "http://1.2.3.4/",
		"https:foo":                       "https://foo/",
		"http:\\\\h\\p":                   "http://h/p",
		"http://[0:0:0:0:0:0:0:1]/":       "http://[::1]/",
		"http://[::ffff:1.2.3.4]/":        "http://[::ffff:102:304]/",
		"https://münchen.example/ü?ö=1":   "https://xn--mnchen-3ya.example/%C3%BC?%C3%B6=1",
		"https://ＥＸＡＭＰＬＥ。com/":            "https://example.com/",
		"https://a.example/./b/../c":      "https://a.example/c",
		"http://a/^|{}`'\"<>?^|{}`'\"<>":  "http://a/%5E|%7B%7D%60'%22%3C%3E?^|{}`%27%22%3C%3E",
		"http://localhost:6274/cb?a=%20b": "http://localhost:6274/cb?a=%20b",
		"https://u:@h:0080/":              "https://u@h:80/",
		"mailto:x@y":                      "mailto:x@y",
		"https://host:99999/":             "",
		"https://":                        "",
		"https://999.1.1.1/":              "",
		"custom://a b/":                   "",
		"no scheme":                       "",
	} {
		got := ""
		if u, ok := parseURL(raw); ok {
			got = u.String()
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", raw, got, want)
		}
	}
}
