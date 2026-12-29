package pdfread

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"syscall"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

// Address space PDFium may use, in 64 KiB pages: 1 GiB.
const wasmMemoryPages = 16384

func init() {
	if len(os.Args) != 4 || os.Args[1] != billArgument && os.Args[1] != rowsArgument {
		return
	}
	budget, err1 := strconv.ParseInt(os.Args[2], 10, 64)
	more, err2 := strconv.ParseInt(os.Args[3], 10, 64)
	if err1 != nil || err2 != nil {
		os.Exit(2)
	}
	serve(os.Args[1], time.Duration(budget), time.Duration(more))
	os.Exit(0)
}

func serve(task string, budget, more time.Duration) {
	// Ends a child whose parent is gone and cannot kill it any more.
	time.AfterFunc(max(budget, 0)+childGrace+time.Second, func() { os.Exit(3) })
	debug.SetMemoryLimit(512 << 20)
	// Compiling an engine allocates far more than it keeps.
	debug.SetGCPercent(50)

	var r reply
	data, err := io.ReadAll(io.LimitReader(os.Stdin, MaxPDFBytes))
	if err == nil {
		r = read(task, data, budget, more)
	} else {
		r.Failure = "reading the input failed"
	}
	if err := json.NewEncoder(os.Stdout).Encode(r); err != nil {
		os.Exit(1)
	}
}

// read opens PDFium and does the task; it runs in the child.
func read(task string, data []byte, budget, more time.Duration) (r reply) {
	// The process ends right after, so nothing needs closing.
	pdf, zxing, err := open()
	if err != nil {
		return reply{Failure: fmt.Sprintf("the PDF engine could not be started (%T)", err)}
	}

	// The time to start the reader is not the document's.
	started := time.Now()
	e := &engine{pdf: pdf, zxing: zxing, deadline: started.Add(budget), moreDeadline: started.Add(more)}
	defer func() {
		if recover() != nil {
			r = reply{Error: errUnreadable, Log: e.log}
		}
	}()
	if task == rowsArgument {
		var rows []string
		if rows, err = e.rows(data); err == nil {
			return reply{Rows: &rows}
		}
	} else {
		var extraction *BillExtraction
		if extraction, err = e.extract(data); err == nil {
			return reply{Extraction: extraction, Log: e.log}
		}
	}
	if failed, ok := err.(*Error); ok {
		return reply{Error: failed, Log: e.log}
	}
	return reply{Failure: "extraction failed", Log: e.log}
}

func open() (pdfium.Pdfium, *reader, error) {
	config := wazero.NewRuntimeConfig().
		WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling).
		WithMemoryLimitPages(wasmMemoryPages)
	if dir := cacheDir(); dir != "" {
		if cache, err := wazero.NewCompilationCacheWithDir(dir); err == nil {
			config = config.WithCompilationCache(cache)
		}
	}
	ctx := context.Background()
	pool, err := webassembly.Init(webassembly.Config{
		Context: ctx,
		MaxIdle: 1, MaxTotal: 1,
		RuntimeConfig: config,
		// PDFium sees no files at all.
		FSConfig: wazero.NewFSConfig(),
		Stdout:   io.Discard,
		Stderr:   io.Discard,
	})
	if err != nil {
		return nil, nil, err
	}
	pdf, err := pool.GetInstance(time.Minute)
	if err != nil {
		return nil, nil, err
	}
	zxing, err := newReader(ctx, config)
	return pdf, zxing, err
}

// cacheDir keeps the compiled PDFium between children: compiling takes seconds
// and some 300 MB, loading it a tenth of a second. It holds code that gets
// executed, so only a directory that is ours alone is used.
func cacheDir() string {
	dir := filepath.Join(os.TempDir(), "kept-pdfium-"+strconv.Itoa(os.Getuid()))
	if err := os.Mkdir(dir, 0o700); err != nil && !os.IsExist(err) {
		return ""
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return ""
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); !ok || int(stat.Uid) != os.Getuid() {
		return ""
	}
	return dir
}
