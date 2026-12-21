import type { SettingsTab } from "$lib/components/app/settings-nav";

// Each page declares its entry in `<page>/tab.ts`; the core does not know them by name.
const modules = import.meta.glob<{ tab: SettingsTab }>(
  ["./*/tab.ts", "../admin/*/tab.ts"],
  { eager: true },
);

export const sections = Object.entries(modules)
  .map(([path, m]) => {
    const [area, name] = path.startsWith("../")
      ? path.slice(3).split("/")
      : ["settings", path.split("/")[1]];
    return {
      route: `/(app)/${area}/${name}` as "/(app)/settings/account",
      ...m.tab,
    };
  })
  .sort((a, b) => a.order - b.order);
