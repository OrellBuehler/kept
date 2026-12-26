package pdfread

import (
	"context"
	_ "embed"
	"encoding/binary"
	"errors"
	"image"
	"strings"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

// zxing-cpp's QR reader, built by zxing/build.sh.
//
//go:embed zxing/zxing.wasm
var zxingWasm []byte

// code is one QR code with a payment payload and its top left corner in pixels of
// the render.
type code struct {
	text      string
	top, left float64
}

type reader struct {
	runtime  wazero.Runtime
	compiled wazero.CompiledModule
	module   api.Module
}

func newReader(ctx context.Context, config wazero.RuntimeConfig) (*reader, error) {
	runtime := wazero.NewRuntimeWithConfig(ctx, config)
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, runtime); err != nil {
		return nil, err
	}
	compiled, err := runtime.CompileModule(ctx, zxingWasm)
	if err != nil {
		return nil, err
	}
	return &reader{runtime: runtime, compiled: compiled}, nil
}

// decode gives the payment codes of a picture, in the reader's order.
func (r *reader) decode(picture *image.Gray, hard bool) (codes []code, err error) {
	// The smallest QR code has 21 modules a side.
	if picture.Rect.Dx() < 21 || picture.Rect.Dy() < 21 {
		return nil, nil
	}
	ctx := context.Background()
	if r.module == nil {
		config := wazero.NewModuleConfig().WithName("").WithStartFunctions("_initialize")
		if r.module, err = r.runtime.InstantiateModule(ctx, r.compiled, config); err != nil {
			return nil, err
		}
	}
	// A trap or a full memory leaves the instance in no state to be used again.
	defer func() {
		if err != nil {
			_ = r.module.Close(ctx)
			r.module = nil
		}
	}()
	call := func(name string, args ...uint64) (uint32, error) {
		out, err := r.module.ExportedFunction(name).Call(ctx, args...)
		if err != nil || len(out) == 0 {
			return 0, err
		}
		return uint32(out[0]), nil
	}
	pixels, err := call("zx_alloc", uint64(len(picture.Pix)))
	if err != nil {
		return nil, err
	}
	memory := r.module.Memory()
	if pixels == 0 || !memory.Write(pixels, picture.Pix) {
		return nil, errors.New("no memory for the picture")
	}
	difficulty := uint64(0)
	if hard {
		difficulty = 1
	}
	at, err := call("zx_read", uint64(pixels), uint64(picture.Rect.Dx()), uint64(picture.Rect.Dy()), difficulty)
	if err != nil {
		return nil, err
	}
	size, ok := memory.ReadUint32Le(at)
	result, inside := memory.Read(at+4, size)
	if !ok || !inside {
		return nil, errors.New("result out of range")
	}
	for len(result) >= 12 {
		x := int32(binary.LittleEndian.Uint32(result))
		y := int32(binary.LittleEndian.Uint32(result[4:]))
		n := int(binary.LittleEndian.Uint32(result[8:]))
		if n > len(result)-12 {
			return nil, errors.New("result out of range")
		}
		// The conversion copies the text out of the instance's memory.
		if text := string(result[12 : 12+n]); strings.HasPrefix(text, "SPC") {
			codes = append(codes, code{text, float64(y), float64(x)})
		}
		result = result[12+n:]
	}
	_, err = call("zx_free", uint64(pixels))
	return codes, err
}
