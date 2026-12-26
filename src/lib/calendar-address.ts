/** The `webcal:` form of a calendar address, which opens the calendar app; null for other schemes. */
export function webcalAddress(address: string): string | null {
  return /^https?:\/\//i.test(address)
    ? address.replace(/^https?:/i, "webcal:")
    : null;
}
