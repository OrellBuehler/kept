import type { PensionWarning } from "$lib/pension-types";

export const PENSION_WARNING_TEXTS: Record<PensionWarning, string> = {
  buy_in_lump_sum:
    "Money from a buy-in cannot be taken as a lump sum for three years.",
  home_withdrawal_first:
    "Money taken out for a home must be paid back before a buy-in.",
  lump_sum_consent:
    "If you are married or in a registered partnership, your partner must agree in writing to a lump sum.",
  ahv_until_65:
    "AHV is counted from 65. When you stop working earlier, contributions to it continue until then.",
  ahv_women_born_1961_1969:
    "Women born from 1961 to 1969 can have an earlier reference age, also at the pension fund, or an AHV supplement. The official AHV projection and your certificate show yours.",
};
