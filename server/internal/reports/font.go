package reports

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"slices"
	"sync"

	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

// The fonts are Roboto under the SIL Open Font License (fonts/OFL.txt).
var (
	//go:embed fonts/Roboto-Regular.ttf
	regularTTF []byte
	//go:embed fonts/Roboto-Medium.ttf
	mediumTTF []byte
	//go:embed fonts/Roboto-Italic.ttf
	italicTTF []byte
)

const (
	regular = iota
	bold
	italic
	faces
)

// font is what laying out and embedding a TrueType face needs.
type font struct {
	name                                 string
	italicAngle                          int
	tables                               map[string][]byte
	unitsPerEm, ascender, descender, gap float64
	capHeight                            float64
	box                                  [4]float64
	advances                             []uint16
	glyphs                               map[rune]uint16
	loca                                 []uint32
}

var fonts = sync.OnceValue(func() *[faces]*font {
	return &[faces]*font{
		parseFont("Roboto-Regular", regularTTF, 0),
		parseFont("Roboto-Medium", mediumTTF, 0),
		parseFont("Roboto-Italic", italicTTF, -12),
	}
})

var be = binary.BigEndian

func signed(b []byte) float64 { return float64(int16(be.Uint16(b))) }

// parseFont reads one of the embedded faces; they are part of the binary, so
// nothing about them is checked.
func parseFont(name string, data []byte, italicAngle int) *font {
	f := &font{name: name, italicAngle: italicAngle, tables: map[string][]byte{}, glyphs: map[rune]uint16{}}
	for i := range int(be.Uint16(data[4:])) {
		entry := data[12+16*i:]
		offset, length := be.Uint32(entry[8:]), be.Uint32(entry[12:])
		f.tables[string(entry[:4])] = data[offset : offset+length]
	}
	head, hhea := f.tables["head"], f.tables["hhea"]
	f.unitsPerEm = float64(be.Uint16(head[18:]))
	for i := range f.box {
		f.box[i] = signed(head[36+2*i:])
	}
	f.ascender, f.descender, f.gap = signed(hhea[4:]), signed(hhea[6:]), signed(hhea[8:])
	f.capHeight = signed(f.tables["OS/2"][88:])

	count := int(be.Uint16(f.tables["maxp"][4:]))
	long, hmtx := int(be.Uint16(hhea[34:])), f.tables["hmtx"]
	f.advances = make([]uint16, count)
	for i := range f.advances {
		f.advances[i] = be.Uint16(hmtx[4*min(i, long-1):])
	}
	loca := f.tables["loca"]
	f.loca = make([]uint32, count+1)
	for i := range f.loca {
		if be.Uint16(head[50:]) == 0 {
			f.loca[i] = 2 * uint32(be.Uint16(loca[2*i:]))
		} else {
			f.loca[i] = be.Uint32(loca[4*i:])
		}
	}
	f.readCmap()
	return f
}

// readCmap takes the Unicode subtable, preferring the one beyond the BMP.
func (f *font) readCmap() {
	cmap := f.tables["cmap"]
	var best []byte
	for i := range int(be.Uint16(cmap[2:])) {
		entry := cmap[4+8*i:]
		platform, encoding := be.Uint16(entry), be.Uint16(entry[2:])
		table := cmap[be.Uint32(entry[4:]):]
		format := be.Uint16(table)
		if (platform == 0 || platform == 3 && (encoding == 1 || encoding == 10)) &&
			(format == 12 || format == 4 && best == nil) {
			best = table
		}
	}
	if be.Uint16(best) == 12 {
		for i := range int(be.Uint32(best[12:])) {
			group := best[16+12*i:]
			start, end, glyph := be.Uint32(group), be.Uint32(group[4:]), be.Uint32(group[8:])
			for r := start; r <= end; r++ {
				f.glyphs[rune(r)] = uint16(glyph + r - start)
			}
		}
		return
	}
	n := int(be.Uint16(best[6:])) / 2
	ends, starts := best[14:], best[16+2*n:]
	deltas, offsets := starts[2*n:], starts[4*n:]
	for i := range n {
		start, end := int(be.Uint16(starts[2*i:])), int(be.Uint16(ends[2*i:]))
		delta, offset := be.Uint16(deltas[2*i:]), int(be.Uint16(offsets[2*i:]))
		for r := start; r <= end && r < 0xffff; r++ {
			glyph := uint16(r)
			if offset != 0 {
				glyph = be.Uint16(offsets[2*i+offset+2*(r-start):])
				if glyph == 0 {
					continue
				}
			}
			if glyph += delta; glyph != 0 {
				f.glyphs[rune(r)] = glyph
			}
		}
	}
}

func (f *font) width(text string, size float64) float64 {
	units := 0
	for _, r := range text {
		units += int(f.advances[f.glyphs[r]])
	}
	return float64(units) * size / f.unitsPerEm
}

func (f *font) lineHeight(size float64) float64 {
	return (f.ascender - f.descender + f.gap) * size / f.unitsPerEm
}

// outline is a glyph's data, empty for one without a shape.
func (f *font) outline(glyph uint16) []byte {
	return f.tables["glyf"][f.loca[glyph]:f.loca[glyph+1]]
}

// components adds the glyphs a composite glyph is drawn from.
func (f *font) components(glyph uint16, into map[uint16]bool) {
	if into[glyph] {
		return
	}
	into[glyph] = true
	data := f.outline(glyph)
	if len(data) == 0 || signed(data) >= 0 {
		return
	}
	for at := 10; ; {
		flags := be.Uint16(data[at:])
		f.components(be.Uint16(data[at+2:]), into)
		at += 6
		if flags&0x0001 != 0 { // two-byte arguments
			at += 2
		}
		switch {
		case flags&0x0008 != 0: // one scale
			at += 2
		case flags&0x0040 != 0: // x and y scale
			at += 4
		case flags&0x0080 != 0: // two by two
			at += 8
		}
		if flags&0x0020 == 0 {
			return
		}
	}
}

// subset is the font with only the outlines of the used glyphs. Glyph numbers
// stay, so the text refers to them as before.
func (f *font) subset(used map[uint16]rune) []byte {
	keep := map[uint16]bool{}
	f.components(0, keep)
	for glyph := range used {
		f.components(glyph, keep)
	}
	var glyf, loca bytes.Buffer
	for glyph := range len(f.advances) {
		_ = binary.Write(&loca, be, uint32(glyf.Len()))
		if keep[uint16(glyph)] {
			glyf.Write(f.outline(uint16(glyph)))
			for glyf.Len()%4 != 0 {
				glyf.WriteByte(0)
			}
		}
	}
	_ = binary.Write(&loca, be, uint32(glyf.Len()))

	// The metrics of the glyphs left out are zeroed, so that they compress away.
	hmtx := slices.Clone(f.tables["hmtx"])
	long := int(be.Uint16(f.tables["hhea"][34:]))
	for glyph := range len(f.advances) {
		switch {
		case keep[uint16(glyph)]:
		case glyph < long-1:
			clear(hmtx[4*glyph : 4*glyph+4])
		case glyph >= long:
			clear(hmtx[4*long+2*(glyph-long) : 4*long+2*(glyph-long)+2])
		}
	}

	tables := map[string][]byte{"glyf": glyf.Bytes(), "loca": loca.Bytes(), "hmtx": hmtx}
	for _, name := range []string{"head", "hhea", "maxp", "cvt ", "fpgm", "prep"} {
		if t, ok := f.tables[name]; ok {
			tables[name] = t
		}
	}
	head := slices.Clone(tables["head"])
	be.PutUint32(head[8:], 0)  // checksum adjustment, set below
	be.PutUint16(head[50:], 1) // long loca offsets
	tables["head"] = head

	names := jsonx.SortedKeys(tables)
	var directory, body bytes.Buffer
	selector := 0
	for 1<<(selector+1) <= len(names) {
		selector++
	}
	_ = binary.Write(&directory, be, []uint16{1, 0, uint16(len(names)), uint16(16 << selector), uint16(selector),
		uint16(16*len(names) - 16<<selector)})
	start := 12 + 16*len(names)
	headAt := 0
	for _, name := range names {
		t := tables[name]
		if name == "head" {
			headAt = start + body.Len()
		}
		directory.WriteString(name)
		_ = binary.Write(&directory, be, []uint32{checksum(t), uint32(start + body.Len()), uint32(len(t))})
		body.Write(t)
		for body.Len()%4 != 0 {
			body.WriteByte(0)
		}
	}
	out := append(directory.Bytes(), body.Bytes()...)
	be.PutUint32(out[headAt+8:], 0xB1B0AFBA-checksum(out))
	return out
}

func checksum(data []byte) (sum uint32) {
	for i := 0; i < len(data); i += 4 {
		var word [4]byte
		copy(word[:], data[i:])
		sum += be.Uint32(word[:])
	}
	return sum
}
