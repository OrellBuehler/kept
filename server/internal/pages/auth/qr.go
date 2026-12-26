package authpages

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
)

// A QR code (ISO 18004) in byte mode at error correction level M, up to version
// 10: an authenticator enrolment address is under 200 bytes.

type qrVersion struct {
	codewords, correction, blocks int
	alignment                     []int
}

var qrVersions = []qrVersion{
	{26, 10, 1, nil}, {44, 16, 1, []int{6, 18}}, {70, 26, 1, []int{6, 22}}, {100, 18, 2, []int{6, 26}},
	{134, 24, 2, []int{6, 30}}, {172, 16, 4, []int{6, 34}}, {196, 18, 4, []int{6, 22, 38}},
	{242, 22, 4, []int{6, 24, 42}}, {292, 22, 5, []int{6, 26, 46}}, {346, 26, 5, []int{6, 28, 50}},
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
func qrCodewords(text string) (version int, out []byte, err error) {
	var v qrVersion
	countBits := 8
	for i := range qrVersions {
		v = qrVersions[i]
		if i >= 9 {
			countBits = 16
		}
		if 4+countBits+8*len(text) <= 8*(v.codewords-v.correction*v.blocks) {
			version = i + 1
			break
		}
	}
	if version == 0 {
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
	return version, out, nil
}

type qrGrid struct {
	size         int
	dark, locked []bool
}

func (g *qrGrid) set(x, y int, dark bool) {
	g.dark[y*g.size+x], g.locked[y*g.size+x] = dark, true
}

// qrBCH appends the check bits of the format and version information.
func qrBCH(value, generator, bits int) int {
	rest := value << bits
	for i := 31; i >= bits; i-- {
		if rest>>i&1 == 1 {
			rest ^= generator << (i - bits)
		}
	}
	return value<<bits | rest
}

func (g *qrGrid) format(mask int) {
	// The level M is written as 00.
	bits := qrBCH(mask, 0x537, 10) ^ 0x5412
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

func qrFunctionPatterns(version int) *qrGrid {
	n := 17 + 4*version
	g := &qrGrid{size: n, dark: make([]bool, n*n), locked: make([]bool, n*n)}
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
	at := qrVersions[version-1].alignment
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
	if version >= 7 {
		bits := qrBCH(version, 0x1f25, 12)
		for i := range 18 {
			on := bits>>i&1 == 1
			g.set(n-11+i%3, i/3, on)
			g.set(i/3, n-11+i%3, on)
		}
	}
	return g
}

// place writes the codewords in the zigzag of two-module columns.
func (g *qrGrid) place(data []byte) {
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

var qrMasks = []func(x, y int) bool{
	func(x, y int) bool { return (x+y)%2 == 0 },
	func(_, y int) bool { return y%2 == 0 },
	func(x, _ int) bool { return x%3 == 0 },
	func(x, y int) bool { return (x+y)%3 == 0 },
	func(x, y int) bool { return (x/3+y/2)%2 == 0 },
	func(x, y int) bool { return x*y%2+x*y%3 == 0 },
	func(x, y int) bool { return (x*y%2+x*y%3)%2 == 0 },
	func(x, y int) bool { return ((x+y)%2+x*y%3)%2 == 0 },
}

func (g *qrGrid) masked(mask int) *qrGrid {
	out := &qrGrid{size: g.size, dark: append([]bool{}, g.dark...), locked: g.locked}
	for y := range g.size {
		for x := range g.size {
			if i := y*g.size + x; !g.locked[i] && qrMasks[mask](x, y) {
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
func (g *qrGrid) penalty() int {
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

// qrEncode makes the symbol of a text; mask -1 picks the best one.
func qrEncode(text string, mask int) (*qrGrid, error) {
	version, data, err := qrCodewords(text)
	if err != nil {
		return nil, err
	}
	g := qrFunctionPatterns(version)
	g.place(data)
	if mask >= 0 {
		return g.masked(mask), nil
	}
	best := g.masked(0)
	for m := 1; m < len(qrMasks); m++ {
		if c := g.masked(m); c.penalty() < best.penalty() {
			best = c
		}
	}
	return best, nil
}

const (
	qrPixels = 224
	qrMargin = 1
)

// qrDataURL draws the QR code of a text as a PNG in a data URL.
func qrDataURL(text string) (string, error) {
	g, err := qrEncode(text, -1)
	if err != nil {
		return "", err
	}
	img := image.NewPaletted(image.Rect(0, 0, qrPixels, qrPixels), color.Palette{color.White, color.Black})
	scale := float64(qrPixels) / float64(g.size+2*qrMargin)
	edge := qrMargin * scale
	for y := range qrPixels {
		for x := range qrPixels {
			fx, fy := float64(x), float64(y)
			if fx < edge || fy < edge || fx >= qrPixels-edge || fy >= qrPixels-edge {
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
