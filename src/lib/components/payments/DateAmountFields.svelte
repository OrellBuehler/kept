<script lang="ts">
  import { tick } from "svelte";
  import FormField from "$lib/components/FormField.svelte";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { datePresets } from "$lib/date-presets";

  let {
    filters,
    errors,
    today,
  }: {
    filters: {
      from: string;
      to: string;
      atLeast: string;
      atMost: string;
      /** Signed bounds of older links: no fields of their own, only carried along. */
      min: string;
      max: string;
    };
    errors: Record<string, string[]>;
    today: string;
  } = $props();

  let from = $derived(filters.from);
  let to = $derived(filters.to);

  async function pick(
    preset: { from: string; to: string },
    form: HTMLFormElement | null,
  ) {
    from = preset.from;
    to = preset.to;
    await tick();
    form?.requestSubmit();
  }
</script>

<div class="grid gap-3">
  <div
    class="grid grid-cols-2 gap-2 sm:flex sm:flex-wrap"
    role="group"
    aria-label="Date shortcuts"
  >
    {#each datePresets(today) as preset (preset.key)}
      {@const active = filters.from === preset.from && filters.to === preset.to}
      <Button
        type="button"
        size="sm"
        variant={active ? "default" : "outline"}
        aria-pressed={active}
        onclick={(e) =>
          pick(preset, (e.currentTarget as HTMLButtonElement).form)}
      >
        {preset.label}
      </Button>
    {/each}
  </div>
  <div class="grid grid-cols-2 items-start gap-3">
    <FormField label="From" for="f-from" errors={errors.from}>
      <Input
        id="f-from"
        name="from"
        type="date"
        bind:value={from}
        aria-invalid={!!errors.from}
      />
    </FormField>
    <FormField label="To" for="f-to" errors={errors.to}>
      <Input
        id="f-to"
        name="to"
        type="date"
        bind:value={to}
        aria-invalid={!!errors.to}
      />
    </FormField>
    <FormField label="Amount from" for="f-at-least" errors={errors.atLeast}>
      <Input
        id="f-at-least"
        name="atLeast"
        inputmode="decimal"
        autocomplete="off"
        class="tabular-nums"
        value={filters.atLeast}
        aria-invalid={!!errors.atLeast}
      />
    </FormField>
    <FormField label="to" for="f-at-most" errors={errors.atMost}>
      <Input
        id="f-at-most"
        name="atMost"
        inputmode="decimal"
        autocomplete="off"
        class="tabular-nums"
        aria-label="Amount to"
        value={filters.atMost}
        aria-invalid={!!errors.atMost}
      />
    </FormField>
    <p class="text-muted-foreground col-span-2 text-xs">
      Amounts count money in and out alike.
    </p>
  </div>
  {#each ["min", "max"] as const as key (key)}
    {#if errors[key]}
      <p class="text-destructive text-sm" role="alert">{errors[key][0]}</p>
    {:else if filters[key] !== ""}
      <input type="hidden" name={key} value={filters[key]} />
    {/if}
  {/each}
</div>
