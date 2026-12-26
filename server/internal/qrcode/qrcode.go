// Package qrcode makes QR codes (ISO 18004) in byte mode at error correction
// level M.
package qrcode

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strconv"
	"strings"
)

type version struct{ codewords, correction, blocks int }

var versions = []version{
	{26, 10, 1}, {44, 16, 1}, {70, 26, 1}, {100, 18, 2}, {134, 24, 2}, {172, 16, 4}, {196, 18, 4}, {242, 22, 4},
	{292, 22, 5}, {346, 26, 5}, {404, 30, 5}, {466, 22, 8}, {532, 22, 9}, {581, 24, 9}, {655, 24, 10},
	{733, 28, 10}, {815, 28, 11}, {901, 26, 13}, {991, 26, 14}, {1085, 26, 16}, {1156, 26, 17}, {1258, 28, 17},
	{1364, 28, 18}, {1474, 28, 20}, {1588, 28, 21}, {1706, 28, 23}, {1828, 28, 25}, {1921, 28, 26},
	{2051, 28, 28}, {2185, 28, 29}, {2323, 28, 31}, {2465, 28, 33}, {2611, 28, 35}, {2761, 28, 37},
	{2876, 28, 38}, {3034, 28, 40}, {3196, 28, 43}, {3362, 28, 45}, {3532, 28, 47}, {3706, 28, 49},
}

// alignment is the rows and columns of a version's alignment patterns.
func alignment(number, size int) []int {
	if number == 1 {
		return nil
	}
	count := number/7 + 2
	step := (size - 13 + 2*count - 3) / (2*count - 2) * 2
	if number == 32 {
		step = 26
	}
	at := make([]int, count)
	at[0] = 6
	for i := 1; i < count; i++ {
		at[i] = size - 7 - (count-1-i)*step
	}
	return at
}

// Arithmetic in GF(256) with the polynomial x^8+x^4+x^3+x^2+1.
func gfMultiply(a, b byte) byte {
	p := 0
	x := int(a)
	for ; b > 0; b >>= 1 {
		if b&1 == 1 {
			p ^= x
		}
		if x <<= 1; x&0x100 != 0 {
			x ^= 0x11d
		}
	}
	return byte(p)
}

// reedSolomon is the correction codewords of a block.
func reedSolomon(data []byte, n int) []byte {
	generator := []byte{1}
	root := byte(1)
	for range n {
		next := make([]byte, len(generator)+1)
		for i, c := range generator {
			next[i] ^= c
			next[i+1] ^= gfMultiply(c, root)
		}
		generator = next
		root = gfMultiply(root, 2)
	}
	rest := make([]byte, n)
	for _, d := range data {
		factor := d ^ rest[0]
		copy(rest, rest[1:])
		rest[n-1] = 0
		for i := range rest {
			rest[i] ^= gfMultiply(generator[i+1], factor)
		}
	}
	return rest
}

// qrCodewords encodes text in the smallest version that holds it, with the
// blocks interleaved.
func codewords(text string) (number int, out []byte, err error) {
	var v version
	countBits := 8
	for i := range versions {
		v = versions[i]
		if i >= 9 {
			countBits = 16
		}
		if 4+countBits+8*len(text) <= 8*(v.codewords-v.correction*v.blocks) {
			number = i + 1
			break
		}
	}
	if number == 0 {
		return 0, nil, errors.New("text too long for a QR code")
	}
	capacity := v.codewords - v.correction*v.blocks
	var data []byte
	bits := 0
	put := func(value, n int) {
		for i := n - 1; i >= 0; i-- {
			if bits%8 == 0 {
				data = append(data, 0)
			}
			data[bits/8] |= byte(value>>i&1) << (7 - bits%8)
			bits++
		}
	}
	put(4, 4)
	put(len(text), countBits)
	for _, b := range []byte(text) {
		put(int(b), 8)
	}
	put(0, min(4, 8*capacity-bits))
	for pad := byte(0xec); len(data) < capacity; pad ^= 0xec ^ 0x11 {
		data = append(data, pad)
	}

	short := capacity / v.blocks
	longFrom := v.blocks - capacity%v.blocks
	blocks, checks := make([][]byte, v.blocks), make([][]byte, v.blocks)
	for i, at := 0, 0; i < v.blocks; i++ {
		n := short
		if i >= longFrom {
			n++
		}
		blocks[i], checks[i] = data[at:at+n], reedSolomon(data[at:at+n], v.correction)
		at += n
	}
	for i := range short + 1 {
		for _, b := range blocks {
			if i < len(b) {
				out = append(out, b[i])
			}
		}
	}
	for i := range v.correction {
		for _, c := range checks {
			out = append(out, c[i])
		}
	}
	return number, out, nil
}

type grid struct {
	size         int
	dark, locked []bool
}

func (g *grid) set(x, y int, dark bool) {
	g.dark[y*g.size+x], g.locked[y*g.size+x] = dark, true
}

// bch appends the check bits of the format and version information.
func bch(value, generator, bits int) int {
	rest := value << bits
	for i := 31; i >= bits; i-- {
		if rest>>i&1 == 1 {
			rest ^= generator << (i - bits)
		}
	}
	return value<<bits | rest
}

func (g *grid) format(mask int) {
	// The level M is written as 00.
	bits := bch(mask, 0x537, 10) ^ 0x5412
	n := g.size
	for i := range 15 {
		on := bits>>i&1 == 1
		switch {
		case i < 6:
			g.set(8, i, on)
		case i < 8:
			g.set(8, i+1, on)
		case i == 8:
			g.set(7, 8, on)
		default:
			g.set(14-i, 8, on)
		}
		if i < 8 {
			g.set(n-1-i, 8, on)
		} else {
			g.set(8, n-15+i, on)
		}
	}
	g.set(8, n-8, true)
}

func distance(a, b int) int { return max(a-b, b-a) }

func functionPatterns(number int) *grid {
	n := 17 + 4*number
	g := &grid{size: n, dark: make([]bool, n*n), locked: make([]bool, n*n)}
	for i := range n {
		g.set(i, 6, i%2 == 0)
		g.set(6, i, i%2 == 0)
	}
	for _, c := range [][2]int{{3, 3}, {n - 4, 3}, {3, n - 4}} {
		for dy := -4; dy <= 4; dy++ {
			for dx := -4; dx <= 4; dx++ {
				x, y := c[0]+dx, c[1]+dy
				if d := max(distance(dx, 0), distance(dy, 0)); x >= 0 && x < n && y >= 0 && y < n {
					g.set(x, y, d != 2 && d != 4)
				}
			}
		}
	}
	at := alignment(number, n)
	for i, cx := range at {
		for j, cy := range at {
			last := len(at) - 1
			if i == 0 && j == 0 || i == 0 && j == last || i == last && j == 0 {
				continue
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					g.set(cx+dx, cy+dy, max(distance(dx, 0), distance(dy, 0)) != 1)
				}
			}
		}
	}
	g.format(0)
	if number >= 7 {
		bits := bch(number, 0x1f25, 12)
		for i := range 18 {
			on := bits>>i&1 == 1
			g.set(n-11+i%3, i/3, on)
			g.set(i/3, n-11+i%3, on)
		}
	}
	return g
}

// place writes the codewords in the zigzag of two-module columns.
func (g *grid) place(data []byte) {
	n, bit := g.size, 0
	for right := n - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for i := range n {
			y := i
			if (right+1)&2 == 0 {
				y = n - 1 - i
			}
			for x := right; x > right-2; x-- {
				if g.locked[y*n+x] {
					continue
				}
				if bit < 8*len(data) {
					g.dark[y*n+x] = data[bit/8]>>(7-bit%8)&1 == 1
				}
				bit++
			}
		}
	}
}

var masks = []func(x, y int) bool{
	func(x, y int) bool { return (x+y)%2 == 0 },
	func(_, y int) bool { return y%2 == 0 },
	func(x, _ int) bool { return x%3 == 0 },
	func(x, y int) bool { return (x+y)%3 == 0 },
	func(x, y int) bool { return (x/3+y/2)%2 == 0 },
	func(x, y int) bool { return x*y%2+x*y%3 == 0 },
	func(x, y int) bool { return (x*y%2+x*y%3)%2 == 0 },
	func(x, y int) bool { return ((x+y)%2+x*y%3)%2 == 0 },
}

func (g *grid) masked(mask int) *grid {
	out := &grid{size: g.size, dark: append([]bool{}, g.dark...), locked: g.locked}
	for y := range g.size {
		for x := range g.size {
			if i := y*g.size + x; !g.locked[i] && masks[mask](x, y) {
				out.dark[i] = !out.dark[i]
			}
		}
	}
	// The format modules are locked already; this only changes their colour.
	out.locked = append([]bool{}, g.locked...)
	out.format(mask)
	return out
}

// penalty scores how hard a masked symbol is to read.
func (g *grid) penalty() int {
	n, score, dark := g.size, 0, 0
	for _, swap := range []bool{false, true} {
		for a := range n {
			run, window := 0, 0
			var last bool
			for b := range n {
				i := a*n + b
				if swap {
					i = b*n + a
				}
				on := g.dark[i]
				if b > 0 && on == last {
					run++
				} else {
					run = 1
				}
				last = on
				if run == 5 {
					score += 3
				} else if run > 5 {
					score++
				}
				window = window << 1 & 0x7ff
				if on {
					window |= 1
				}
				if b >= 10 && (window == 0x5d0 || window == 0x05d) {
					score += 40
				}
			}
		}
	}
	for y := range n {
		for x := range n {
			i := y*n + x
			if g.dark[i] {
				dark++
			}
			if x < n-1 && y < n-1 && g.dark[i] == g.dark[i+1] && g.dark[i] == g.dark[i+n] && g.dark[i] == g.dark[i+n+1] {
				score += 3
			}
		}
	}
	// The share of dark modules in steps of five percent, rounded up.
	steps := (dark*20 + n*n - 1) / (n * n)
	return score + distance(steps, 10)*10
}

// encode makes the symbol of a text; mask -1 picks the best one.
func encode(text string, mask int) (*grid, error) {
	number, data, err := codewords(text)
	if err != nil {
		return nil, err
	}
	g := functionPatterns(number)
	g.place(data)
	if mask >= 0 {
		return g.masked(mask), nil
	}
	best := g.masked(0)
	for m := 1; m < len(masks); m++ {
		if c := g.masked(m); c.penalty() < best.penalty() {
			best = c
		}
	}
	return best, nil
}

// DataURL draws the QR code of a text as a PNG in a data URL.
func DataURL(text string) (string, error) {
	const pixels, margin = 224, 1
	g, err := encode(text, -1)
	if err != nil {
		return "", err
	}
	img := image.NewPaletted(image.Rect(0, 0, pixels, pixels), color.Palette{color.White, color.Black})
	scale := float64(pixels) / float64(g.size+2*margin)
	edge := margin * scale
	for y := range pixels {
		for x := range pixels {
			fx, fy := float64(x), float64(y)
			if fx < edge || fy < edge || fx >= pixels-edge || fy >= pixels-edge {
				continue
			}
			column, row := min(int((fx-edge)/scale), g.size-1), min(int((fy-edge)/scale), g.size-1)
			if g.dark[row*g.size+column] {
				img.SetColorIndex(x, y, 1)
			}
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(out.Bytes()), nil
}

// SVG draws the QR code of a text with the quiet zone of four modules that the
// standard asks for.
func SVG(text string) (string, error) {
	const pixels, margin = "560", 4
	g, err := encode(text, -1)
	if err != nil {
		return "", err
	}
	side := strconv.Itoa(g.size + 2*margin)
	var out strings.Builder
	out.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="` + pixels + `" height="` + pixels + `" viewBox="0 0 ` + side + ` ` + side +
		`" shape-rendering="crispEdges"><path fill="#ffffff" d="M0 0h` + side + `v` + side + `H0z"/><path stroke="#000000" d="`)
	for y := range g.size {
		row := g.dark[y*g.size : (y+1)*g.size]
		drawn := 0
		for x := 0; x < g.size; {
			run := 0
			for x+run < g.size && row[x+run] {
				run++
			}
			if run == 0 {
				x++
				continue
			}
			if drawn == 0 {
				out.WriteString("M" + strconv.Itoa(x+margin) + " " + strconv.Itoa(y+margin) + ".5")
			} else {
				out.WriteString("m" + strconv.Itoa(x-drawn) + " 0")
			}
			out.WriteString("h" + strconv.Itoa(run))
			x += run
			drawn = x
		}
	}
	out.WriteString("\"/></svg>\n")
	return out.String(), nil
}
