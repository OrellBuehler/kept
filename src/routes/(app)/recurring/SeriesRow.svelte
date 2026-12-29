<script lang="ts">
  import { enhance } from "$app/forms";
  import { toast } from "svelte-sonner";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import { Button } from "$lib/components/ui/button";
  import { Spinner } from "$lib/components/ui/spinner";
  import Amount from "$lib/components/Amount.svelte";
  import { submitHandler } from "$lib/form-submit";
  import { minor } from "$lib/money";
  import { usePreferences } from "$lib/preferences.svelte";
  import { CADENCE_LABELS, daysAhead } from "$lib/recurring-types";
  import { cn } from "$lib/utils";
  import CalendarClockIcon from "@lucide/svelte/icons/calendar-clock";
  import CheckIcon from "@lucide/svelte/icons/check";
  import ClockIcon from "@lucide/svelte/icons/clock";
  import MoreHorizontalIcon from "@lucide/svelte/icons/ellipsis";
  import PencilIcon from "@lucide/svelte/icons/pencil";
  import TrendingDownIcon from "@lucide/svelte/icons/trending-down";
  import TrendingUpIcon from "@lucide/svelte/icons/trending-up";
  import UndoIcon from "@lucide/svelte/icons/undo-2";
  import XIcon from "@lucide/svelte/icons/x";
  import type { Series } from "./types";

  let {
    series: s,
    cancelByDays,
    onEdit,
  }: {
    series: Series;
    cancelByDays?: number;
    onEdit: (series: Series) => void;
  } = $props();

  const prefs = usePreferences();

  let pending = $state(false);
  let dismissForm = $state<HTMLFormElement>();

  const submit = (message: string) =>
    submitHandler({
      setPending: (v) => (pending = v),
      setErrors: (e) => {
        const text = Object.values(e).flat().join(" ");
        if (text) toast.error(text);
      },
      successMessage: message,
    });

  const price = $derived(
    s.priceChange && s.status !== "dismissed"
      ? {
          previous: minor(Math.abs(s.priceChange.previous)),
          latest: minor(Math.abs(s.priceChange.latest)),
        }
      : null,
  );
</script>

<li
  id="series-{s.id}"
  class="grid scroll-mt-20 grid-cols-[minmax(0,1fr)] gap-2 py-3"
>
  <div class="flex items-center gap-2">
    <div class="min-w-0 flex-1">
      <p class="font-medium break-words">{s.name}</p>
      <p class="text-muted-foreground text-xs">
        {CADENCE_LABELS[s.cadence]}
        {#if s.status !== "dismissed"}
          {#if s.accountClosed}
            · account archived{s.status === "confirmed" ? ", not counted" : ""}
          {:else}
            · next {prefs.date(s.nextExpected)}
          {/if}
        {/if}
      </p>
      {#if price}
        <p
          class="flex items-start gap-1 text-xs text-amber-700 dark:text-amber-400"
        >
          {#if price.latest > price.previous}
            <TrendingUpIcon class="mt-0.5 size-3.5 shrink-0" />
          {:else}
            <TrendingDownIcon class="mt-0.5 size-3.5 shrink-0" />
          {/if}
          <span>
            Price changed from
            <Amount value={price.previous} currency={s.currency} />
            to
            <Amount value={price.latest} currency={s.currency} />
          </span>
        </p>
      {/if}
      {#if s.cancelBy && s.cancelInDays !== null && s.status !== "dismissed"}
        <p
          class={cn(
            "flex items-start gap-1 text-xs",
            s.cancelInDays >= 0 && s.cancelInDays <= (cancelByDays ?? 0)
              ? "text-amber-700 dark:text-amber-400"
              : "text-muted-foreground",
          )}
        >
          <CalendarClockIcon class="mt-0.5 size-3.5 shrink-0" />
          <span>
            {#if s.cancelInDays < 0}
              Could be cancelled until {prefs.date(s.cancelBy)}
            {:else}
              Cancel by {prefs.date(s.cancelBy)}, {daysAhead(s.cancelInDays)}
            {/if}
          </span>
        </p>
      {/if}
      {#if s.overdue && s.status === "confirmed"}
        <p
          class="flex items-center gap-1 text-xs text-amber-700 dark:text-amber-400"
        >
          <ClockIcon class="size-3.5 shrink-0" /> Overdue, not seen yet
        </p>
      {/if}
    </div>
    <div class="shrink-0 text-end text-sm">
      <Amount value={s.amount} currency={s.currency} flow />
      <p class="text-muted-foreground hidden text-xs sm:block">
        <Amount
          value={s.annualCost}
          currency={s.currency}
          class="text-muted-foreground"
        /> a year
      </p>
    </div>
    <form
      method="POST"
      action="?/dismiss"
      class="hidden"
      bind:this={dismissForm}
      use:enhance={submit("Dismissed")}
    >
      <input type="hidden" name="id" value={s.id} />
    </form>
    <DropdownMenu.Root>
      <DropdownMenu.Trigger>
        {#snippet child({ props })}
          <Button
            {...props}
            variant="ghost"
            size="icon"
            aria-label="Actions for {s.name}"
            disabled={pending}
          >
            {#if pending}<Spinner />{:else}<MoreHorizontalIcon />{/if}
          </Button>
        {/snippet}
      </DropdownMenu.Trigger>
      <DropdownMenu.Content align="end" class="w-64">
        <DropdownMenu.Label class="text-muted-foreground text-xs font-normal">
          <span class="block">
            Last seen {prefs.date(s.lastDate)}, {s.occurrences} payments
          </span>
          <span class="block">
            <Amount
              value={s.annualCost}
              currency={s.currency}
              class="text-muted-foreground"
            /> a year
          </span>
        </DropdownMenu.Label>
        <DropdownMenu.Separator />
        <DropdownMenu.Item onSelect={() => onEdit(s)}>
          <PencilIcon /> Edit
        </DropdownMenu.Item>
        {#if s.status === "confirmed"}
          <DropdownMenu.Item onSelect={() => dismissForm?.requestSubmit()}>
            <XIcon /> Dismiss
          </DropdownMenu.Item>
        {/if}
      </DropdownMenu.Content>
    </DropdownMenu.Root>
  </div>

  {#if s.status === "suggested"}
    <div class="flex flex-wrap gap-2">
      <form method="POST" action="?/confirm" use:enhance={submit("Confirmed")}>
        <input type="hidden" name="id" value={s.id} />
        <Button type="submit" variant="outline" disabled={pending}>
          <CheckIcon /> Confirm
        </Button>
      </form>
      <form method="POST" action="?/dismiss" use:enhance={submit("Dismissed")}>
        <input type="hidden" name="id" value={s.id} />
        <Button type="submit" variant="ghost" disabled={pending}>
          <XIcon /> Dismiss
        </Button>
      </form>
    </div>
  {:else if s.status === "dismissed"}
    <form
      method="POST"
      action="?/restore"
      use:enhance={submit("Moved back to check")}
    >
      <input type="hidden" name="id" value={s.id} />
      <Button type="submit" variant="outline" size="sm" disabled={pending}>
        <UndoIcon /> Restore
      </Button>
    </form>
  {/if}
</li>
