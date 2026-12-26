package ledger

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/js"
)

func InstitutionInitials(name string) string {
	words := strings.FieldsFunc(name, js.IsSpace)
	if len(words) == 0 {
		return "?"
	}
	chars := []rune(words[0])
	if len(words) > 1 {
		chars = []rune{chars[0], []rune(words[1])[0]}
	}
	return js.Upper(string(chars[:min(len(chars), 2)]))
}

var avatarClasses = []string{"bg-chart-1", "bg-chart-2", "bg-chart-3", "bg-chart-4", "bg-chart-5"}

// AvatarClass is a stable theme colour class for a name.
func AvatarClass(name string) string {
	var h uint32
	for _, c := range name {
		h = h*31 + uint32(c)
	}
	return avatarClasses[h%uint32(len(avatarClasses))]
}

func LogoURL(id, version string) string {
	return "/institutions/" + js.EncodeURIComponent(id) + "/logo?v=" + js.EncodeURIComponent(version)
}

func luminance(rgb [3]int) float64 {
	var v [3]float64
	for i, x := range rgb {
		c := float64(x) / 255
		if c <= 0.04045 {
			v[i] = c / 12.92
		} else {
			v[i] = math.Pow((c+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*v[0] + 0.7152*v[1] + 0.0722*v[2]
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// LogoBackground is the colour, darkened until the white initials on it reach a
// contrast of 4.5:1.
func LogoBackground(color *string) *string {
	if color == nil || !hexColor.MatchString(*color) {
		return color
	}
	var rgb [3]int
	for i := range rgb {
		n, _ := strconv.ParseInt((*color)[1+2*i:3+2*i], 16, 0)
		rgb[i] = int(n)
	}
	for 1.05/(luminance(rgb)+0.05) < 4.5 {
		for i := range rgb {
			rgb[i] = rgb[i] * 95 / 100
		}
	}
	out := fmt.Sprintf("#%02x%02x%02x", rgb[0], rgb[1], rgb[2])
	return &out
}
