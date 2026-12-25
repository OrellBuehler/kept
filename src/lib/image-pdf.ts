const A4_SHORT = 595.28;
const A4_LONG = 841.89;
// The long side the Android app uses; a QR-bill code on a photographed page stays readable.
const MAX_SIDE = 2400;
const JPEG_QUALITY = 0.8;

/** A one-page A4 PDF showing the RGB JPEG of the given pixel size, centred. */
export function jpegToPdf(
  jpeg: Uint8Array,
  width: number,
  height: number,
): Uint8Array<ArrayBuffer> {
  const landscape = width > height;
  const pageWidth = landscape ? A4_LONG : A4_SHORT;
  const pageHeight = landscape ? A4_SHORT : A4_LONG;
  const scale = Math.min(pageWidth / width, pageHeight / height);
  const w = width * scale;
  const h = height * scale;
  const n = (value: number) => value.toFixed(2);
  const draw = `q ${n(w)} 0 0 ${n(h)} ${n((pageWidth - w) / 2)} ${n((pageHeight - h) / 2)} cm /Im0 Do Q`;

  const encoder = new TextEncoder();
  const chunks: Uint8Array[] = [];
  const offsets: number[] = [];
  let length = 0;
  const write = (chunk: string | Uint8Array) => {
    const bytes = typeof chunk === "string" ? encoder.encode(chunk) : chunk;
    chunks.push(bytes);
    length += bytes.length;
  };
  const object = (body: string, stream?: Uint8Array) => {
    offsets.push(length);
    write(`${offsets.length} 0 obj\n${body}\n`);
    if (stream) {
      write("stream\n");
      write(stream);
      write("\nendstream\n");
    }
    write("endobj\n");
  };

  write("%PDF-1.4\n");
  // Bytes above 127 tell transfer tools that the file is binary.
  write(new Uint8Array([0x25, 0xe2, 0xe3, 0xcf, 0xd3, 0x0a]));
  object("<< /Type /Catalog /Pages 2 0 R >>");
  object("<< /Type /Pages /Kids [3 0 R] /Count 1 >>");
  object(
    `<< /Type /Page /Parent 2 0 R /MediaBox [0 0 ${n(pageWidth)} ${n(pageHeight)}] /Resources << /XObject << /Im0 4 0 R >> >> /Contents 5 0 R >>`,
  );
  object(
    `<< /Type /XObject /Subtype /Image /Width ${width} /Height ${height} /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length ${jpeg.length} >>`,
    jpeg,
  );
  object(`<< /Length ${draw.length} >>`, encoder.encode(draw));

  const xref = length;
  write(`xref\n0 ${offsets.length + 1}\n0000000000 65535 f \n`);
  for (const offset of offsets) {
    write(`${String(offset).padStart(10, "0")} 00000 n \n`);
  }
  write(
    `trailer\n<< /Size ${offsets.length + 1} /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`,
  );

  const pdf = new Uint8Array(length);
  let at = 0;
  for (const chunk of chunks) {
    pdf.set(chunk, at);
    at += chunk.length;
  }
  return pdf;
}

interface Decoded {
  source: CanvasImageSource;
  width: number;
  height: number;
  release: () => void;
}

async function decode(photo: Blob): Promise<Decoded> {
  try {
    const bitmap = await createImageBitmap(photo, {
      imageOrientation: "from-image",
    });
    return {
      source: bitmap,
      width: bitmap.width,
      height: bitmap.height,
      release: () => bitmap.close(),
    };
  } catch (error) {
    console.warn("createImageBitmap failed, trying an image element", error);
  }
  const url = URL.createObjectURL(photo);
  const image = new Image();
  image.src = url;
  try {
    await image.decode();
  } catch (error) {
    URL.revokeObjectURL(url);
    throw error;
  }
  return {
    source: image,
    width: image.naturalWidth,
    height: image.naturalHeight,
    release: () => URL.revokeObjectURL(url),
  };
}

/** Browser only. Rejects when the browser cannot decode the photo. */
export async function photoToPdf(
  photo: Blob,
): Promise<Uint8Array<ArrayBuffer>> {
  const image = await decode(photo);
  const canvas = document.createElement("canvas");
  try {
    const scale = Math.min(1, MAX_SIDE / Math.max(image.width, image.height));
    canvas.width = Math.max(1, Math.round(image.width * scale));
    canvas.height = Math.max(1, Math.round(image.height * scale));
    const context = canvas.getContext("2d");
    if (!context) throw new Error("no 2d canvas context");
    context.fillStyle = "#fff";
    context.fillRect(0, 0, canvas.width, canvas.height);
    context.imageSmoothingQuality = "high";
    context.drawImage(image.source, 0, 0, canvas.width, canvas.height);
    const jpeg = await new Promise<Blob | null>((done) =>
      canvas.toBlob(done, "image/jpeg", JPEG_QUALITY),
    );
    if (!jpeg) throw new Error("the photo could not be encoded");
    return jpegToPdf(
      new Uint8Array(await jpeg.arrayBuffer()),
      canvas.width,
      canvas.height,
    );
  } finally {
    image.release();
    // Frees the pixel buffer now; phones limit the total canvas memory.
    canvas.width = 0;
    canvas.height = 0;
  }
}
