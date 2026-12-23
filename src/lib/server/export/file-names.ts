/** Characters Windows refuses in a file name, plus invisible ones that disguise it. */
const UNSAFE =
  // eslint-disable-next-line no-control-regex
  /[<>:"/\\|?*\u0000-\u001f\u007f-\u009f\u200b-\u200f\u2028-\u202e\u2066-\u2069\ufeff]+/g;
/** Device names Windows reserves, with or without an extension. */
const RESERVED = /^(con|prn|aux|nul|com[0-9¹²³]|lpt[0-9¹²³])( *\.|$)/i;

/** A file name (without extension) that unpacks on Windows, macOS and Linux. */
export function safeFileName(input: string, max = 80): string {
  const cleaned = input
    .normalize("NFC")
    .replace(UNSAFE, " ")
    .replace(/\s+/g, " ")
    .trim();
  // Windows drops trailing dots and spaces; a leading dot hides the file elsewhere.
  const name = [...cleaned]
    .slice(0, max)
    .join("")
    .replace(/^[. ]+|[. ]+$/g, "");
  if (name === "") return "document";
  return RESERVED.test(name) ? `_${name}` : name;
}

export function extensionOf(mimeType: string, fileName: string): string {
  if (mimeType === "application/pdf") return ".pdf";
  return /\.[A-Za-z0-9]{1,8}$/.exec(fileName)?.[0].toLowerCase() ?? "";
}

/** `base` + `ext`, numbered when taken; Windows compares names without case. */
export function uniqueName(
  taken: Set<string>,
  base: string,
  ext: string,
): string {
  let name = `${base}${ext}`;
  for (let n = 2; taken.has(name.toLowerCase()); n++) {
    name = `${base} (${n})${ext}`;
  }
  taken.add(name.toLowerCase());
  return name;
}
