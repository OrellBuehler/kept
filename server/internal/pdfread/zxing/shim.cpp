// Reads the QR codes of a grayscale picture, for hosting as a WASI reactor.
#include <cstdint>
#include <cstdlib>
#include <cstring>
#include <string>

#include "ReadBarcode.h"

using namespace ZXing;

static std::string out;

static void put(int32_t v) { out.append(reinterpret_cast<const char*>(&v), 4); }

extern "C" {

__attribute__((export_name("zx_alloc"))) void* zx_alloc(uint32_t n) { return std::malloc(n); }
__attribute__((export_name("zx_free"))) void zx_free(void* p) { std::free(p); }

// Result: a length, then per code its top left corner (x, y) and its text (length, bytes).
__attribute__((export_name("zx_read"))) const char* zx_read(const uint8_t* gray, int width, int height, int hard)
{
	auto options = ReaderOptions()
					   .setFormats(BarcodeFormat::QRCode)
					   .setMaxNumberOfSymbols(8)
					   .setTryHarder(hard != 0)
					   .setTryRotate(true)
					   .setTryInvert(true)
					   .setTextMode(TextMode::HRI);
	out.clear();
	put(0);
	for (auto&& code : ReadBarcodes(ImageView(gray, width, height, ImageFormat::Lum), options)) {
		auto text = code.text(TextMode::HRI);
		put(code.position().topLeft().x);
		put(code.position().topLeft().y);
		put(static_cast<int32_t>(text.size()));
		out += text;
	}
	int32_t n = static_cast<int32_t>(out.size() - 4);
	std::memcpy(out.data(), &n, 4);
	return out.data();
}

}
