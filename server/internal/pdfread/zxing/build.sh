#!/bin/sh
# Builds zxing.wasm, the QR reader of package pdfread: zxing-cpp (Apache-2.0) with
# only its QR code reader, as a WASI reactor. Needs curl, python3 and zig 0.15.2
# (`pip install ziglang==0.15.2`, then ZIG="python3 -m ziglang").
set -eu
here=$(cd "$(dirname "$0")" && pwd)
commit=16f1d281f280700abb73ea14b16f6af197a98a09
zig=${ZIG:-zig}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

curl -sSfL "https://codeload.github.com/zxing-cpp/zxing-cpp/tar.gz/$commit" | tar xz -C "$work" --strip-components=1
src=$work/core/src

# Single threaded: there is no thread support in the target.
sed -i 's/^#define ZX_THREAD_LOCAL thread_local/#define ZX_THREAD_LOCAL static/' "$src/ZXConfig.h"

python3 - "$work/core/Version.h.in" "$work/Version.h" <<'PY'
import re, sys
text = open(sys.argv[1]).read()
text = text.replace("#cmakedefine ZXING_READERS", "#define ZXING_READERS")
for name in ["1D", "AZTEC", "DATAMATRIX", "MAXICODE", "PDF417", "QRCODE", "UNICODE"]:
    on = 1 if name in ("QRCODE", "UNICODE") else 0
    text = text.replace(f"#cmakedefine01 ZXING_ENABLE_{name}\n", f"#define ZXING_ENABLE_{name} {on}\n")
text = re.sub(r"#cmakedefine (\w+)", r"/* no \1 */", text)
open(sys.argv[2], "w").write(re.sub(r"@\w+@", "0", text))
PY

files=""
for f in BarcodeFormat Barcode BinaryBitmap BitArray BitMatrix BitSource CharacterSet ConcentricFinder \
	Content ECI Error GTIN GlobalHistogramBinarizer GridSampler HRI HybridBinarizer JSON LocalGrid \
	MultiFormatReader PerspectiveTransform ReadBarcode ReedSolomon ResultPoint TextDecoder Utf WhiteRectDetector; do
	if [ -f "$src/$f.cpp" ]; then files="$files $src/$f.cpp"; fi
done
for f in QRCodecMode QRErrorCorrectionLevel QRVersion QRBitMatrixParser QRDataBlock QRDecoder QRDetector \
	QRFormatInformation QRReader; do
	files="$files $src/qrcode/$f.cpp"
done

# zig ships the C++ runtime for WASI without unwinding, and the library reports
# unreadable codes by throwing: build the unwinding parts of zig's copy too.
zlib=$($zig env | sed -n 's/.*lib_dir[^"]*"\([^"]*\)".*/\1/p')
zlib=$(cd "$zlib" && pwd)
eh="-fwasm-exceptions -mexception-handling -mllvm -wasm-use-legacy-eh=false"
prefix="-ffile-prefix-map=$work=. -ffile-prefix-map=$zlib=zig"
abi="-D_LIBCXXABI_HAS_NO_THREADS -D_LIBCXXABI_BUILDING_LIBRARY -D_LIBCPP_BUILDING_LIBRARY -I$zlib/libcxxabi/include -I$zlib/libcxx/src"
objects=""
compile() {
	compiler=$1 object=$work/$(basename "$2").o
	shift
	# shellcheck disable=SC2086
	$zig $compiler -target wasm32-wasi -O2 $eh $prefix "$@" -o "$object"
	objects="$objects $object"
}
compile cc "$src/libzueci/zueci.c" -c -DZUECI_EMBED_NO_TO_ECI
compile cc "$zlib/libunwind/src/Unwind-wasm.c" -c -fdeclspec -D__WASM_EXCEPTIONS__ -I"$zlib/libunwind/include"
# The tag C++ exceptions are thrown with, which no library of zig's defines.
printf '.globl __cpp_exception\n.tagtype __cpp_exception i32\n__cpp_exception:\n' >"$work/tag.s"
compile cc "$work/tag.s" -c
for f in cxa_exception cxa_personality; do
	# shellcheck disable=SC2086
	compile c++ "$zlib/libcxxabi/src/$f.cpp" -c -std=c++23 $abi
done

# shellcheck disable=SC2086
$zig c++ -target wasm32-wasi -std=c++20 -O2 $eh $prefix -DZXING_INTERNAL -I"$work" -I"$src" -I"$src/libzueci" \
	$files "$here/shim.cpp" $objects -mexec-model=reactor -Wl,--strip-all,-z,stack-size=2097152 -o "$here/zxing.wasm"
