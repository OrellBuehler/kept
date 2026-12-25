export function institutionInitials(name: string): string {
  const words = name.trim().split(/\s+/).filter(Boolean);
  if (words.length === 0) return "?";
  const chars =
    words.length > 1
      ? [words[0]!, words[1]!].map((w) => Array.from(w)[0]!).join("")
      : Array.from(words[0]!).slice(0, 2).join("");
  return chars.toUpperCase();
}

export const AVATAR_CLASSES = [
  "bg-chart-1",
  "bg-chart-2",
  "bg-chart-3",
  "bg-chart-4",
  "bg-chart-5",
] as const;

/** Stable theme colour class for a name. */
export function avatarClass(name: string): string {
  let h = 0;
  for (const ch of name) h = (h * 31 + ch.codePointAt(0)!) >>> 0;
  return AVATAR_CLASSES[h % AVATAR_CLASSES.length]!;
}

export function logoUrl(id: string, version: string): string {
  return `/institutions/${encodeURIComponent(id)}/logo?v=${encodeURIComponent(version)}`;
}

function luminance(rgb: number[]): number {
  const [r, g, b] = rgb.map((v) => {
    const c = v / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  }) as [number, number, number];
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

/** The colour, darkened until the white initials on it reach a contrast of 4.5:1. */
export function logoBackground(color: string | null | undefined) {
  if (!color || !/^#[0-9a-f]{6}$/i.test(color)) return color;
  let rgb = [1, 3, 5].map((i) => parseInt(color.slice(i, i + 2), 16));
  while (1.05 / (luminance(rgb) + 0.05) < 4.5) {
    rgb = rgb.map((v) => Math.floor(v * 0.95));
  }
  return `#${rgb.map((v) => v.toString(16).padStart(2, "0")).join("")}`;
}
