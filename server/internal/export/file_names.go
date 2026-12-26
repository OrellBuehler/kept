package export

import (
	"fmt"
	"regexp"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

var (
	// unsafeName: characters Windows refuses in a file name, plus invisible ones that disguise it.
	unsafeName = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f\x7f-\x{9f}\x{200b}-\x{200f}\x{2028}-\x{202e}\x{2066}-\x{2069}\x{feff}]+`)
	// reserved: device names Windows keeps for itself, with or without an extension.
	reserved  = regexp.MustCompile(`^([Cc][Oo][Nn]|[Pp][Rr][Nn]|[Aa][Uu][Xx]|[Nn][Uu][Ll]|[Cc][Oo][Mm][0-9¹²³]|[Ll][Pp][Tt][0-9¹²³])( *\.|$)`)
	extension = regexp.MustCompile(`\.[A-Za-z0-9]{1,8}$`)
)

// SafeFileName is a file name (without extension) that unpacks on Windows,
// macOS and Linux. max 0 is 80 characters.
func SafeFileName(input string, max int) string {
	if max == 0 {
		max = 80
	}
	cleaned := unsafeName.ReplaceAllString(norm.NFC.String(input), " ")
	runes := []rune(js.Trim(js.CollapseSpace(cleaned)))
	// Windows drops trailing dots and spaces; a leading dot hides the file elsewhere.
	name := strings.Trim(string(runes[:min(len(runes), max)]), ". ")
	switch {
	case name == "":
		return "document"
	case reserved.MatchString(name):
		return "_" + name
	}
	return name
}

func ExtensionOf(mimeType, fileName string) string {
	if mimeType == "application/pdf" {
		return ".pdf"
	}
	return js.Lower(extension.FindString(fileName))
}

// UniqueName is base + ext, numbered when taken; Windows compares names without case.
func UniqueName(taken jsonx.Set, base, ext string) string {
	name := base + ext
	for n := 2; taken.Has(js.Lower(name)); n++ {
		name = fmt.Sprintf("%s (%d)%s", base, n, ext)
	}
	taken.Add(js.Lower(name))
	return name
}
