<script lang="ts">
  import { cn } from "$lib/utils";
  import type { Minor } from "$lib/money";
  import { usePreferences } from "$lib/preferences.svelte";

  let {
    value,
    currency,
    flow = false,
    whole = false,
    class: className,
  }: {
    value: Minor;
    currency: string;
    /** Transaction-style: positive amounts get a plus sign and a positive colour. */
    flow?: boolean;
    /** For rounded figures: no digits after the decimal point. */
    whole?: boolean;
    class?: string;
  } = $props();

  const prefs = usePreferences();

  const text = $derived(
    (flow && value > 0 ? "+" : "") + prefs.amount(value, currency, whole),
  );

  // Inside a link or button the amount must not be a second tab stop: keyboard
  // focus on that control reveals it instead.
  let nested = $state(true);
  function findControl(node: HTMLElement) {
    nested = node.closest("a[href], button, summary, label") !== null;
  }
</script>

<!-- A blurred amount must be focusable so keyboard users can reveal it. -->
<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
<span
  class={cn(
    "whitespace-nowrap tabular-nums",
    value < 0 && "text-destructive",
    flow && value > 0 && "text-emerald-600 dark:text-emerald-400",
    prefs.blur && [
      "blur-sm transition select-none hover:blur-none focus:blur-none",
      "[:is(a,button,summary):focus-visible_&]:blur-none",
      "[label:has(:focus-visible)_&]:blur-none",
      !nested && "cursor-default",
    ],
    className,
  )}
  tabindex={prefs.blur && !nested ? 0 : undefined}
  {@attach findControl}
>
  {text}
</span>
