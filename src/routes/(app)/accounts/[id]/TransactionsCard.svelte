<script lang="ts">
  import { afterNavigate } from "$app/navigation";
  import { resolve } from "$app/paths";
  import { page } from "$app/state";
  import { untrack } from "svelte";
  import { SvelteURLSearchParams } from "svelte/reactivity";
  import * as Empty from "$lib/components/ui/empty";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import FormField from "$lib/components/FormField.svelte";
  import ArrowLeftRightIcon from "@lucide/svelte/icons/arrow-left-right";
  import PlusIcon from "@lucide/svelte/icons/plus";
  import SearchIcon from "@lucide/svelte/icons/search";
  import UploadIcon from "@lucide/svelte/icons/upload";
  import FilterChips from "../../payments/FilterChips.svelte";
  import FilterPanel from "../../payments/FilterPanel.svelte";
  import Pager from "../../payments/Pager.svelte";
  import PaymentList from "../../payments/PaymentList.svelte";
  import { toPaymentRow } from "../../payments/payment-rows";
  import type { PageData } from "./$types";
  import { usePreferences } from "$lib/preferences.svelte";

  const prefs = usePreferences();

  type Tx = PageData["transactions"]["items"][number];

  let {
    accountId,
    currency,
    transactions,
    categories,
    filters,
    filterErrors,
    onSelect,
    onAdd,
  }: {
    accountId: string;
    currency: string;
    transactions: PageData["transactions"];
    categories: PageData["categories"];
    filters: PageData["filters"];
    filterErrors: PageData["filterErrors"];
    onSelect: (tx: Tx) => void;
    onAdd: () => void;
  } = $props();

  const FILTER_KEYS = ["from", "to", "q", "min", "max"];

  const hasFilters = $derived(Object.values(filters).some((v) => v !== ""));
  const hasErrors = $derived(Object.keys(filterErrors).length > 0);

  let form = $state<HTMLFormElement | null>(null);
  let filtersOpen = $state(untrack(() => hasErrors));
  let closeAfterLoad = false;
  // Every load that rejects a value shows it, also when it is the same value again.
  afterNavigate(() => {
    if (hasErrors) filtersOpen = true;
    else if (closeAfterLoad) filtersOpen = false;
    closeAfterLoad = false;
  });

  const rows = $derived(
    transactions.items.map((tx) =>
      toPaymentRow(tx, {
        categories,
        currency,
        search: filters.q,
        displayIban: (iban) => prefs.iban(iban),
      }),
    ),
  );

  function hrefWith(change: (params: SvelteURLSearchParams) => void) {
    const params = new SvelteURLSearchParams(page.url.search);
    for (const key of [
      "imported",
      "matched",
      "linked",
      "mirrored",
      "needsAmount",
      "tx",
    ])
      params.delete(key);
    change(params);
    const qs = params.toString();
    return qs ? `?${qs}` : "?";
  }

  const without = (key: string) =>
    hrefWith((p) => {
      p.delete(key);
      p.delete("page");
    });

  const clearHref = $derived(
    hrefWith((p) => {
      for (const key of [...FILTER_KEYS, "page"]) p.delete(key);
    }),
  );

  const pageHref = (n: number) =>
    hrefWith((p) => {
      if (n <= 1) p.delete("page");
      else p.set("page", String(n));
    });

  const chips = $derived.by(() => {
    const out: { label: string; href: string }[] = [];
    if (filters.from !== "" && !filterErrors.from)
      out.push({
        label: `From ${prefs.date(filters.from)}`,
        href: without("from"),
      });
    if (filters.to !== "" && !filterErrors.to)
      out.push({
        label: `Until ${prefs.date(filters.to)}`,
        href: without("to"),
      });
    if (filters.min !== "" && !filterErrors.min)
      out.push({ label: `Min ${filters.min}`, href: without("min") });
    if (filters.max !== "" && !filterErrors.max)
      out.push({ label: `Max ${filters.max}`, href: without("max") });
    return out;
  });

  function onSearchInput(e: Event & { currentTarget: HTMLInputElement }) {
    // The clear button of a search field empties it without submitting.
    if (e.currentTarget.value === "" && filters.q !== "") form?.requestSubmit();
  }
</script>

<section
  class="grid grid-cols-[minmax(0,1fr)] gap-3"
  aria-labelledby="payments-heading"
>
  <h2 id="payments-heading" class="text-lg font-semibold">Payments</h2>

  {#if transactions.total > 0 || hasFilters}
    <form
      method="GET"
      bind:this={form}
      class="relative grid grid-cols-[minmax(0,1fr)_auto] items-start gap-2"
      aria-label="Search and filter payments"
      data-sveltekit-reset="false"
    >
      {#if page.url.searchParams.has("pageSize")}
        <input
          type="hidden"
          name="pageSize"
          value={page.url.searchParams.get("pageSize")}
        />
      {/if}
      <div class="relative min-w-0">
        <SearchIcon
          class="text-muted-foreground pointer-events-none absolute start-3 top-1/2 size-4 -translate-y-1/2"
          aria-hidden="true"
        />
        <Input
          name="q"
          type="search"
          aria-label="Search payments"
          placeholder="Search"
          value={filters.q}
          class="h-10 ps-9"
          oninput={onSearchInput}
        />
      </div>
      <FilterPanel count={chips.length} bind:open={filtersOpen}>
        <div class="grid grid-cols-2 items-start gap-3">
          <FormField label="From" for="f-from" errors={filterErrors.from}>
            <Input
              id="f-from"
              name="from"
              type="date"
              value={filters.from}
              aria-invalid={!!filterErrors.from}
            />
          </FormField>
          <FormField label="To" for="f-to" errors={filterErrors.to}>
            <Input
              id="f-to"
              name="to"
              type="date"
              value={filters.to}
              aria-invalid={!!filterErrors.to}
            />
          </FormField>
          <FormField label="Min amount" for="f-min" errors={filterErrors.min}>
            <Input
              id="f-min"
              name="min"
              inputmode="decimal"
              class="tabular-nums"
              value={filters.min}
              aria-invalid={!!filterErrors.min}
            />
          </FormField>
          <FormField label="Max amount" for="f-max" errors={filterErrors.max}>
            <Input
              id="f-max"
              name="max"
              inputmode="decimal"
              class="tabular-nums"
              value={filters.max}
              aria-invalid={!!filterErrors.max}
            />
          </FormField>
          <p class="text-muted-foreground col-span-2 text-xs">
            Money out counts as negative, for example -100.
          </p>
        </div>
        {#snippet footer()}
          {#if hasFilters}
            <Button variant="ghost" href={clearHref}>Clear all</Button>
          {/if}
          <Button type="submit" onclick={() => (closeAfterLoad = true)}>
            Apply
          </Button>
        {/snippet}
      </FilterPanel>
    </form>
  {/if}

  <FilterChips {chips} {clearHref} />

  {#if transactions.total === 0}
    <Empty.Root class="border border-dashed">
      <Empty.Header>
        <Empty.Media variant="icon"><ArrowLeftRightIcon /></Empty.Media>
        {#if hasFilters}
          <Empty.Title>No matching payments</Empty.Title>
          <Empty.Description>
            Try another search or a wider date range.
          </Empty.Description>
        {:else}
          <Empty.Title>No payments yet</Empty.Title>
          <Empty.Description>
            Import a bank statement, or add a payment by hand.
          </Empty.Description>
        {/if}
      </Empty.Header>
      <Empty.Content>
        <div class="flex flex-wrap justify-center gap-2">
          {#if hasFilters}
            <Button variant="outline" href={clearHref}>Clear filters</Button>
          {:else}
            <Button href="{resolve('/(app)/import')}?account={accountId}">
              <UploadIcon /> Import statement
            </Button>
            <Button variant="outline" onclick={onAdd}>
              <PlusIcon /> Add by hand
            </Button>
          {/if}
        </div>
      </Empty.Content>
    </Empty.Root>
  {:else}
    {#if chips.length > 0 || filters.q !== ""}
      <p class="text-muted-foreground text-sm tabular-nums" role="status">
        {transactions.total}
        {transactions.total === 1 ? "payment matches" : "payments match"}
      </p>
    {/if}
    <PaymentList
      {rows}
      headingLevel={3}
      onSelect={(id) => {
        const tx = transactions.items.find((t) => t.id === id);
        if (tx) onSelect(tx);
      }}
    />
    <Pager
      page={transactions.page}
      pageSize={transactions.pageSize}
      pageCount={transactions.pageCount}
      total={transactions.total}
      href={pageHref}
    />
  {/if}
</section>
