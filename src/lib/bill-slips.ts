const SLIPS_WARNING = /^The PDF has (\d+) payment slips\./;

/**
 * The warning of a PDF with several payment slips. It is stored with the bill,
 * so it is also how a bill knows later that its PDF has more of them.
 */
export function slipsWarning(count: number): string {
  return `The PDF has ${count} payment slips. Check that this bill is for the right one: they can be alternatives, such as one full payment or instalments.`;
}

export function slipCount(warnings: readonly string[]): number {
  for (const warning of warnings) {
    const match = SLIPS_WARNING.exec(warning);
    if (match) return Number(match[1]);
  }
  return 1;
}
