<script lang="ts">
  import SettingsShell from "$lib/components/app/settings-shell.svelte";
  import { sections } from "./sections";
  import type { LayoutProps } from "./$types";

  let { children }: LayoutProps = $props();
</script>

<SettingsShell {sections}>
  {@render children()}
</SettingsShell>
