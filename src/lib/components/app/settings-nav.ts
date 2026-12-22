export const SETTINGS_GROUPS = [
  { key: "personal", label: "Personal" },
  { key: "data", label: "Your data" },
  { key: "connections", label: "Connections" },
  { key: "admin", label: "Administration" },
] as const;

export type SettingsGroupKey = (typeof SETTINGS_GROUPS)[number]["key"];

export type SettingsTab = {
  label: string;
  order: number;
  group: SettingsGroupKey;
};
