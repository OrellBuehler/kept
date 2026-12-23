<script lang="ts">
  import { afterNavigate } from "$app/navigation";
  import { resolve } from "$app/paths";
  import { page } from "$app/state";
  import { tick, untrack } from "svelte";
  import { SvelteURLSearchParams } from "svelte/reactivity";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import * as Empty from "$lib/components/ui/empty";
  import * as NativeSelect from "$lib/components/ui/native-select";
  import * as Popover from "$lib/components/ui/popover";
  import { Button, buttonVariants } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import Amount from "$lib/components/Amount.svelte";
  import FormField from "$lib/components/FormField.svelte";
  import { usePreferences } from "$lib/preferences.svelte";
  import InfoIcon from "@lucide/svelte/icons/info";
  import ListIcon from "@lucide/svelte/icons/list";
  import SearchIcon from "@lucide/svelte/icons/search";
  import UploadIcon from "@lucide/svelte/icons/upload";
  import FilterChips from "./FilterChips.svelte";
  import FilterPanel from "./FilterPanel.svelte";
  import Pager from "./Pager.svelte";
  import PaymentList from "./PaymentList.svelte";
  import UpcomingPayments from "./UpcomingPayments.svelte";
  import { toPaymentRow } from "./payment-rows";
  import type { PageProps } from "./$types";

  const prefs = usePreferences();

  let { data }: PageProps = $props();

  const FILTER_KEYS = [
    "account",
    "category",
    "uncategorized",
    "from",
    "to",
    "q",
    "min",
    "max",
    "direction",
  ];

  const SORT_CHOICES: { value: string; label: string }[] = [
    { value: "date:desc", label: "Date, newest first" },
    { value: "date:asc", label: "Date, oldest first" },
    { value: "amount:desc", label: "Amount, high to low" },
    { value: "amount:asc", label: "Amount, low to high" },
    { value: "counterparty:asc", label: "Name, A to Z" },
    { value: "counterparty:desc", label: "Name, Z to A" },
    { value: "account:asc", label: "Account, A to Z" },
    { value: "account:desc", label: "Account, Z to A" },
  ];
  const DIRECTIONS = [
    { value: "all", label: "All" },
    { value: "in", label: "Money in" },
    { value: "out", label: "Money out" },
  ];

  const filters = $derived(data.filters);
  const errors = $derived(data.filterErrors);
  const transactions = $derived(data.transactions);
  const hasErrors = $derived(Object.keys(errors).length > 0);

  const hasFilters = $derived(
    filters.account.length > 0 ||
      filters.category !== "" ||
      filters.uncategorized ||
      filters.from !== "" ||
      filters.to !== "" ||
      filters.q !== "" ||
      filters.min !== "" ||
      filters.max !== "" ||
      filters.direction !== "all",
  );
  const nothingYet = $derived(transactions.total === 0 && !hasFilters);

  let form = $state<HTMLFormElement | null>(null);
  let filtersOpen = $state(untrack(() => hasErrors));
  let closeAfterLoad = false;
  // Every load that rejects a value shows it, also when it is the same value again.
  afterNavigate(() => {
    if (hasErrors) filtersOpen = true;
    else if (closeAfterLoad) filtersOpen = false;
    closeAfterLoad = false;
  });

  // Sort and category travel in hidden inputs, the choice is mirrored into them.
  let accountIds = $state<string[]>([]);
  let categoryChoice = $state("");
  let sortChoice = $state("");
  let direction = $state("all");
  $effect.pre(() => {
    accountIds = [...filters.account];
    categoryChoice = filters.uncategorized ? "none" : filters.category;
    sortChoice = `${data.sort.key}:${data.sort.order}`;
    direction = filters.direction;
  });

  const sortParam = $derived(sortChoice.split(":")[0] ?? "date");
  const orderParam = $derived(sortChoice.split(":")[1] ?? "desc");
  const defaultSortChosen = $derived(
    sortParam === data.options.defaultSort.key &&
      orderParam === data.options.defaultSort.order,
  );
  const sorted = $derived(
    data.sort.key !== data.options.defaultSort.key ||
      data.sort.order !== data.options.defaultSort.order,
  );

  async function apply() {
    await tick();
    form?.requestSubmit();
  }

  const categoryOptions = $derived.by(() => {
    const byName = (a: { name: string }, b: { name: string }) =>
      a.name.localeCompare(b.name);
    const roots = data.categories.filter((c) => !c.parentId).sort(byName);
    const out: { id: string; label: string }[] = [];
    for (const root of roots) {
      out.push({ id: root.id, label: root.name });
      for (const child of data.categories
        .filter((c) => c.parentId === root.id)
        .sort(byName)) {
        out.push({ id: child.id, label: `${root.name} / ${child.name}` });
      }
    }
    const seen = new Set(out.map((o) => o.id));
    for (const c of data.categories.filter((c) => !seen.has(c.id)))
      out.push({ id: c.id, label: c.name });
    return out;
  });

  const showAccount = $derived(
    data.accounts.length > 1 && filters.account.length !== 1,
  );
  const rows = $derived(
    transactions.items.map((tx) =>
      toPaymentRow(tx, {
        categories: data.categories,
        currency: tx.currency,
        accountName: showAccount ? tx.accountName : null,
        search: filters.q,
        displayIban: (iban) => prefs.iban(iban),
        href: `${resolve("/(app)/accounts/[id]", { id: tx.accountId })}?tx=${tx.id}`,
      }),
    ),
  );

  function hrefWith(change: (params: SvelteURLSearchParams) => void) {
    const params = new SvelteURLSearchParams(page.url.search);
    change(params);
    const qs = params.toString();
    return qs ? `?${qs}` : "?";
  }

  const without = (...keys: string[]) =>
    hrefWith((p) => {
      for (const key of [...keys, "page"]) p.delete(key);
    });

  const pageHref = (n: number) =>
    hrefWith((p) => {
      if (n <= 1) p.delete("page");
      else p.set("page", String(n));
    });

  const clearHref = $derived(without(...FILTER_KEYS));

  const filterChips = $derived.by(() => {
    const out: { label: string; href: string }[] = [];
    for (const id of filters.account) {
      out.push({
        label: data.accounts.find((a) => a.id === id)?.name ?? "Account",
        href: hrefWith((p) => {
          const rest = p
            .getAll("account")
            .flatMap((v) => v.split(","))
            .map((v) => v.trim())
            .filter((v) => v !== "" && v !== id);
          p.delete("account");
          p.delete("page");
          for (const v of rest) p.append("account", v);
        }),
      });
    }
    if (filters.direction !== "all")
      out.push({
        label: filters.direction === "in" ? "Money in" : "Money out",
        href: without("direction"),
      });
    if (filters.uncategorized)
      out.push({ label: "Uncategorized", href: without("uncategorized") });
    if (filters.category !== "")
      out.push({
        label:
          data.categories.find((c) => c.id === filters.category)?.name ??
          "Category",
        href: without("category"),
      });
    if (filters.from !== "" && !errors.from)
      out.push({
        label: `From ${prefs.date(filters.from)}`,
        href: without("from"),
      });
    if (filters.to !== "" && !errors.to)
      out.push({
        label: `Until ${prefs.date(filters.to)}`,
        href: without("to"),
      });
    if (filters.min !== "" && !errors.min)
      out.push({ label: `Min ${filters.min}`, href: without("min") });
    if (filters.max !== "" && !errors.max)
      out.push({ label: `Max ${filters.max}`, href: without("max") });
    return out;
  });

  const chips = $derived(
    sorted
      ? [
          ...filterChips,
          {
            label: `Sorted: ${SORT_CHOICES.find((c) => c.value === `${data.sort.key}:${data.sort.order}`)?.label}`,
            href: without("sort", "order"),
          },
        ]
      : filterChips,
  );

  function onSearchInput(e: Event & { currentTarget: HTMLInputElement }) {
    // The clear button of a search field empties it without submitting.
    if (e.currentTarget.value === "" && filters.q !== "") form?.requestSubmit();
  }
</script>

<svelte:head>
  <title>Payments · Kept</title>
</svelte:head>

<div class="grid grid-cols-[minmax(0,1fr)] gap-4">
  <PageHeader title="Payments" />

  <UpcomingPayments items={data.upcoming} days={data.upcomingDays} />

  {#if !nothingYet}
    <form
      method="GET"
      bind:this={form}
      class="relative grid grid-cols-[minmax(0,1fr)_auto] items-start gap-2"
      aria-label="Search and filter payments"
      data-sveltekit-reset="false"
    >
      {#if !defaultSortChosen}
        <input type="hidden" name="sort" value={sortParam} />
        <input type="hidden" name="order" value={orderParam} />
      {/if}
      {#each ["pageSize", "days"] as key (key)}
        {#if page.url.searchParams.has(key)}
          <input
            type="hidden"
            name={key}
            value={page.url.searchParams.get(key)}
          />
        {/if}
      {/each}
      {#if data.accounts.length <= 1}
        {#each accountIds as id (id)}
          <input type="hidden" name="account" value={id} />
        {/each}
      {/if}
      {#if categoryChoice === "none"}
        <input type="hidden" name="uncategorized" value="true" />
      {:else if categoryChoice !== ""}
        <input type="hidden" name="category" value={categoryChoice} />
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

      <FilterPanel count={filterChips.length} bind:open={filtersOpen}>
        <fieldset
          class="bg-muted grid grid-cols-3 rounded-md p-0.5 text-sm"
          aria-label="Money in or out"
        >
          {#each DIRECTIONS as option (option.value)}
            <label
              class="has-checked:bg-background has-checked:text-foreground text-muted-foreground has-focus-visible:ring-ring/50 cursor-pointer rounded-sm px-2 py-1.5 text-center font-medium has-checked:shadow-xs has-focus-visible:ring-[3px]"
            >
              <input
                type="radio"
                name="direction"
                class="sr-only"
                value={option.value}
                bind:group={direction}
                onchange={apply}
              />
              {option.label}
            </label>
          {/each}
        </fieldset>

        {#if data.accounts.length > 1}
          <fieldset class="grid gap-1.5">
            <legend class="mb-1.5 text-sm leading-none font-medium">
              Accounts
            </legend>
            <div class="grid max-h-44 overflow-y-auto rounded-md border p-1">
              {#each data.accounts as account (account.id)}
                <label
                  class="hover:bg-muted has-focus-visible:ring-ring/50 flex min-h-9 cursor-pointer items-center gap-2 rounded-sm px-2 text-sm has-focus-visible:ring-[3px]"
                >
                  <input
                    type="checkbox"
                    name="account"
                    class="accent-primary size-4 shrink-0"
                    value={account.id}
                    bind:group={accountIds}
                    onchange={apply}
                  />
                  <span class="min-w-0 truncate">
                    {account.name}{account.archived ? " (archived)" : ""}
                  </span>
                </label>
              {/each}
            </div>
            {#if errors.account}
              <p class="text-destructive text-sm" role="alert">
                {errors.account[0]}
              </p>
            {/if}
          </fieldset>
        {/if}

        <FormField label="Category" for="f-category" errors={errors.category}>
          <NativeSelect.Root
            id="f-category"
            class="w-full"
            bind:value={categoryChoice}
            onchange={apply}
            aria-invalid={!!errors.category}
          >
            <NativeSelect.Option value="">All categories</NativeSelect.Option>
            <NativeSelect.Option value="none">
              Uncategorized
            </NativeSelect.Option>
            {#each categoryOptions as option (option.id)}
              <NativeSelect.Option value={option.id}>
                {option.label}
              </NativeSelect.Option>
            {/each}
          </NativeSelect.Root>
        </FormField>

        <div class="grid grid-cols-2 items-start gap-3">
          <FormField label="From" for="f-from" errors={errors.from}>
            <Input
              id="f-from"
              name="from"
              type="date"
              value={filters.from}
              aria-invalid={!!errors.from}
            />
          </FormField>
          <FormField label="To" for="f-to" errors={errors.to}>
            <Input
              id="f-to"
              name="to"
              type="date"
              value={filters.to}
              aria-invalid={!!errors.to}
            />
          </FormField>
          <FormField label="Min amount" for="f-min" errors={errors.min}>
            <Input
              id="f-min"
              name="min"
              inputmode="decimal"
              class="tabular-nums"
              value={filters.min}
              aria-invalid={!!errors.min}
            />
          </FormField>
          <FormField label="Max amount" for="f-max" errors={errors.max}>
            <Input
              id="f-max"
              name="max"
              inputmode="decimal"
              class="tabular-nums"
              value={filters.max}
              aria-invalid={!!errors.max}
            />
          </FormField>
          <p class="text-muted-foreground col-span-2 text-xs">
            Money out counts as negative, for example -100.
          </p>
        </div>

        <FormField label="Sort by" for="f-sort">
          <NativeSelect.Root
            id="f-sort"
            class="w-full"
            bind:value={sortChoice}
            onchange={apply}
          >
            {#each SORT_CHOICES as choice (choice.value)}
              <NativeSelect.Option value={choice.value}>
                {choice.label}
              </NativeSelect.Option>
            {/each}
          </NativeSelect.Root>
        </FormField>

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
        <Empty.Media variant="icon"><ListIcon /></Empty.Media>
        {#if hasFilters}
          <Empty.Title>No matching payments</Empty.Title>
          <Empty.Description>
            Try another search or a wider date range.
          </Empty.Description>
        {:else}
          <Empty.Title>No payments yet</Empty.Title>
          <Empty.Description>
            {data.accounts.length === 0
              ? "Add an account, then import a statement from your bank."
              : "Import a bank statement and your payments show up here."}
          </Empty.Description>
        {/if}
      </Empty.Header>
      <Empty.Content>
        {#if hasFilters}
          <Button variant="outline" href={clearHref}>Clear filters</Button>
        {:else if data.accounts.length === 0}
          <Button href={resolve("/(app)/accounts")}>Add account</Button>
        {:else}
          <Button href={resolve("/(app)/import")}>
            <UploadIcon /> Import statement
          </Button>
        {/if}
      </Empty.Content>
    </Empty.Root>
  {:else}
    <div class="flex items-start justify-between gap-2">
      <div
        class="text-muted-foreground grid gap-0.5 text-sm"
        role="group"
        aria-label="Totals"
      >
        {#each data.totals as total (total.currency)}
          <p class="flex flex-wrap items-center gap-x-3">
            <span class="tabular-nums">
              {total.count}
              {total.count === 1 ? "payment" : "payments"}
            </span>
            <span>
              Money in
              <Amount value={total.inflow} currency={total.currency} flow />
            </span>
            <span>
              Money out
              <Amount value={total.outflow} currency={total.currency} />
            </span>
          </p>
        {/each}
      </div>
      <Popover.Root>
        <Popover.Trigger
          class={buttonVariants({ variant: "ghost", size: "icon-sm" })}
          aria-label="About these totals"
        >
          <InfoIcon />
        </Popover.Trigger>
        <Popover.Content align="end" class="w-64 text-sm">
          Totals cover everything that matches, on all pages. Transfers between
          your own accounts count on both sides.
        </Popover.Content>
      </Popover.Root>
    </div>

    <PaymentList
      {rows}
      groupByDay={data.sort.key === "date"}
      linkState={{ fromPayments: true }}
    />

    <Pager
      page={transactions.page}
      pageSize={transactions.pageSize}
      pageCount={transactions.pageCount}
      total={transactions.total}
      href={pageHref}
    />
  {/if}
</div>
