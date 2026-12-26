package export

import (
	"archive/zip"
	"compress/flate"
	"io"

	"github.com/OrellBuehler/kept/server/internal/clock"
)

// zipWriter writes an archive as it goes to the client, so that memory holds one
// file at a time.
//
// Stored entries are DEFLATE level 0, not the ZIP method "stored": the sizes
// follow the data here, which some unzippers only accept for DEFLATE.
type zipWriter struct {
	zw    *zip.Writer
	level int
}

func newZip(w io.Writer) *zipWriter {
	z := &zipWriter{zw: zip.NewWriter(w)}
	z.zw.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(out, z.level)
	})
	return z
}

// add appends a file; stored is for one that is compressed already.
func (z *zipWriter) add(name string, data []byte, stored bool) error {
	z.level = flate.DefaultCompression
	if stored {
		z.level = flate.NoCompression
	}
	entry, err := z.zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: clock.Now().Time()})
	if err != nil {
		return err
	}
	if _, err := entry.Write(data); err != nil {
		return err
	}
	return z.zw.Flush()
}

func (z *zipWriter) close() error { return z.zw.Close() }
