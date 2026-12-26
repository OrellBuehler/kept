export interface DatePreset {
  key: "this-month" | "last-month" | "this-year" | "last-year";
  label: string;
  from: string;
  to: string;
}

const day = (year: number, month: number, date: number) =>
  new Date(Date.UTC(year, month - 1, date)).toISOString().slice(0, 10);

/** Whole months and years around `today` (`YYYY-MM-DD`); day 0 is the previous month's last. */
export function datePresets(today: string): DatePreset[] {
  const [year, month] = today.split("-").map(Number) as [number, number];
  return [
    {
      key: "this-month",
      label: "This month",
      from: day(year, month, 1),
      to: day(year, month + 1, 0),
    },
    {
      key: "last-month",
      label: "Last month",
      from: day(year, month - 1, 1),
      to: day(year, month, 0),
    },
    {
      key: "this-year",
      label: "This year",
      from: day(year, 1, 1),
      to: day(year, 12, 31),
    },
    {
      key: "last-year",
      label: "Last year",
      from: day(year - 1, 1, 1),
      to: day(year - 1, 12, 31),
    },
  ];
}
