<script lang="ts">
  import { onMount } from "svelte";
  import { goto } from "$app/navigation";
  import { resolve } from "$app/paths";
  import { page } from "$app/state";
  import SearchIcon from "@lucide/svelte/icons/search";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Kbd from "$lib/components/ui/kbd/index.js";
  import { isSearchShortcut } from "./search-shortcut";

  const searchHref = resolve("/(app)/search");

  // Known only in the browser, so the server's hint is replaced after hydration.
  let apple = $state(false);
  onMount(() => {
    apple = /Mac|iPhone|iPad/.test(navigator.platform);
  });

  function onKeydown(e: KeyboardEvent) {
    const field =
      e.target instanceof Element
        ? e.target.closest(
            'input, textarea, select, [contenteditable]:not([contenteditable="false"])',
          )
        : null;
    const wanted = isSearchShortcut(e, {
      typing: field !== null,
      unsaved: field !== null && field.closest('form[method="get" i]') === null,
      dialogOpen:
        document.querySelector(
          '[role="dialog"], [role="alertdialog"], dialog[open]',
        ) !== null,
      apple,
    });
    if (!wanted) return;
    e.preventDefault();
    if (page.url.pathname === searchHref) {
      document.querySelector<HTMLInputElement>('input[name="q"]')?.focus();
    } else {
      void goto(searchHref);
    }
  }
</script>

<svelte:window onkeydown={onKeydown} />

<Button
  href={searchHref}
  variant="ghost"
  size="icon"
  class="ms-auto md:hidden"
  aria-label="Search"
  title="Search"
>
  <SearchIcon />
</Button>
<Button
  href={searchHref}
  variant="outline"
  size="sm"
  class="text-muted-foreground ms-auto hidden md:inline-flex"
  aria-keyshortcuts={apple ? "Meta+K /" : "Control+K /"}
>
  <SearchIcon />
  Search
  <Kbd.Root aria-hidden="true">{apple ? "⌘ K" : "Ctrl K"}</Kbd.Root>
</Button>
