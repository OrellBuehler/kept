/** What the browser does to a file before it is sent as a receipt. */

export const MAX_RECEIPT_BYTES = 20 * 1024 * 1024;
export const MAX_PHOTO_SIDE = 2500;
const JPEG_QUALITY = 0.85;

const SCALABLE = ["image/jpeg", "image/png", "image/webp"];
const TYPES = ["application/pdf", ...SCALABLE];

/** Why this file cannot be a receipt, as far as its name and type tell. */
export function typeProblem(file: {
  name: string;
  type: string;
}): string | null {
  if (/^image\/hei[cf]/.test(file.type) || /\.hei[cf]$/i.test(file.name)) {
    return "This photo format (HEIC) is not supported. Save it as JPEG.";
  }
  // Without a declared type the server decides from the content.
  if (file.type === "" || TYPES.includes(file.type)) return null;
  return "Choose a PDF or a photo (JPEG, PNG or WebP).";
}

export function sizeProblem(size: number): string | null {
  return size > MAX_RECEIPT_BYTES ? "The file is larger than 20 MB." : null;
}

/** The size to scale a picture down to, or null when it is small enough. */
export function scaledSize(
  width: number,
  height: number,
  max = MAX_PHOTO_SIDE,
): { width: number; height: number } | null {
  const longSide = Math.max(width, height);
  if (longSide <= max) return null;
  const factor = max / longSide;
  return {
    width: Math.max(1, Math.round(width * factor)),
    height: Math.max(1, Math.round(height * factor)),
  };
}

export function jpegName(name: string): string {
  return /\.jpe?g$/i.test(name)
    ? name
    : `${name.replace(/\.(png|webp)$/i, "")}.jpg`;
}

/**
 * A big photo as a smaller JPEG, turned the way the camera held it. Anything
 * that goes wrong gives back the original, which the server takes as it is.
 */
export async function shrinkPhoto(file: File): Promise<File> {
  if (!SCALABLE.includes(file.type)) return file;
  try {
    const bitmap = await createImageBitmap(file, {
      imageOrientation: "from-image",
    });
    try {
      const size = scaledSize(bitmap.width, bitmap.height);
      if (!size) return file;
      const canvas = document.createElement("canvas");
      canvas.width = size.width;
      canvas.height = size.height;
      const context = canvas.getContext("2d");
      if (!context) return file;
      // JPEG has no transparency; without this it turns black.
      context.fillStyle = "white";
      context.fillRect(0, 0, size.width, size.height);
      context.imageSmoothingQuality = "high";
      context.drawImage(bitmap, 0, 0, size.width, size.height);
      const blob = await new Promise<Blob | null>((done) =>
        canvas.toBlob(done, "image/jpeg", JPEG_QUALITY),
      );
      if (!blob || blob.size >= file.size) return file;
      return new File([blob], jpegName(file.name), { type: "image/jpeg" });
    } finally {
      bitmap.close();
    }
  } catch (err) {
    console.warn("could not scale the photo, sending the original", err);
    return file;
  }
}
