<script lang="ts">
  import { resolve } from "$app/paths";
  import { page } from "$app/state";
  import { tick } from "svelte";
  import { SvelteURLSearchParams } from "svelte/reactivity";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import * as Table from "$lib/components/ui/table";
  import * as Empty from "$lib/components/ui/empty";
  import * as Popover from "$lib/components/ui/popover";
  import * as Collapsible from "$lib/components/ui/collapsible";
  import * as NativeSelect from "$lib/components/ui/native-select";
  import { Badge } from "$lib/components/ui/badge";
  import { Button, buttonVariants } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import Amount from "$lib/components/Amount.svelte";
  import AccountTypeBadge from "$lib/components/AccountTypeBadge.svelte";
  import FormField from "$lib/components/FormField.svelte";
  import { cn } from "$lib/utils";
  import { defaultOrder, type PaymentSort } from "$lib/payments-types";
  import { usePreferences } from "$lib/preferences.svelte";
  import ArrowLeftRightIcon from "@lucide/svelte/icons/arrow-left-right";
  import ArrowUpIcon from "@lucide/svelte/icons/arrow-up";
  import ArrowDownIcon from "@lucide/svelte/icons/arrow-down";
  import ArrowUpDownIcon from "@lucide/svelte/icons/arrow-up-down";
  import ChevronDownIcon from "@lucide/svelte/icons/chevron-down";
  import FilterIcon from "@lucide/svelte/icons/filter";
  import ListIcon from "@lucide/svelte/icons/list";
  import SearchIcon from "@lucide/svelte/icons/search";
  import UploadIcon from "@lucide/svelte/icons/upload";
  import XIcon from "@lucide/svelte/icons/x";
  import StickyNoteIcon from "@lucide/svelte/icons/sticky-note";
  import UpcomingPayments from "./UpcomingPayments.svelte";
  import type { PageProps } from "./$types";

  const prefs = usePreferences();

  let { data }: PageProps = $props();

  type Tx = PageProps["data"]["transactions"]["items"][number];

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

  const SORT_LABELS: Record<PaymentSort, string> = {
    date: "Date",
    counterparty: "Payment",
    account: "Account",
    amount: "Amount",
  };
  const SORT_CHOICES: { value: string; label: string }[] = [
    { value: "date:desc", label: "Date, newest first" },
    { value: "date:asc", label: "Date, oldest first" },
    { value: "amount:desc", label: "Amount, high to low" },
    { value: "amount:asc", label: "Amount, low to high" },
    { value: "counterparty:asc", label: "Payment, A to Z" },
    { value: "counterparty:desc", label: "Payment, Z to A" },
    { value: "account:asc", label: "Account, A to Z" },
    { value: "account:desc", label: "Account, Z to A" },
  ];

  const filters = $derived(data.filters);
  const errors = $derived(data.filterErrors);
  const transactions = $derived(data.transactions);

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
  const hasMoreFilters = $derived(
    filters.category !== "" ||
      filters.uncategorized ||
      filters.from !== "" ||
      filters.to !== "" ||
      filters.min !== "" ||
      filters.max !== "" ||
      !!(
        errors.category ||
        errors.from ||
        errors.to ||
        errors.min ||
        errors.max
      ),
  );

  let moreChoice = $state<boolean | null>(null);
  const moreOpen = $derived(moreChoice ?? hasMoreFilters);

  // The account and category pickers live in popovers / selects that are not
  // named form fields, so their choice is mirrored into hidden inputs.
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

  const accountLabel = $derived.by(() => {
    if (accountIds.length === 0) return "All accounts";
    if (accountIds.length === 1)
      return (
        data.accounts.find((a) => a.id === accountIds[0])?.name ?? "1 account"
      );
    return `${accountIds.length} accounts`;
  });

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

  const first = $derived(
    transactions.total === 0
      ? 0
      : (transactions.page - 1) * transactions.pageSize + 1,
  );
  const last = $derived(
    Math.min(transactions.total, transactions.page * transactions.pageSize),
  );

  function hrefWith(change: (params: SvelteURLSearchParams) => void) {
    const params = new SvelteURLSearchParams(page.url.search);
    change(params);
    params.delete("page");
    const qs = params.toString();
    return qs ? `?${qs}` : "?";
  }

  function pageHref(n: number) {
    const params = new SvelteURLSearchParams(page.url.search);
    if (n <= 1) params.delete("page");
    else params.set("page", String(n));
    const qs = params.toString();
    return qs ? `?${qs}` : "?";
  }

  function sortHref(key: PaymentSort) {
    const active = data.sort.key === key;
    const order = active
      ? data.sort.order === "asc"
        ? "desc"
        : "asc"
      : defaultOrder(key);
    return hrefWith((p) => {
      p.set("sort", key);
      p.set("order", order);
    });
  }

  function ariaSort(key: PaymentSort) {
    if (data.sort.key !== key) return "none";
    return data.sort.order === "asc" ? "ascending" : "descending";
  }

  const clearHref = $derived(
    hrefWith((p) => {
      for (const key of FILTER_KEYS) p.delete(key);
    }),
  );

  function dateText(value: string, error?: string[]) {
    return !error && /^\d{4}-\d{2}-\d{2}$/.test(value)
      ? prefs.date(value)
      : value;
  }

  const chips = $derived.by(() => {
    const out: { label: string; href: string }[] = [];
    if (filters.q !== "")
      out.push({
        label: `Search: ${filters.q}`,
        href: hrefWith((p) => p.delete("q")),
      });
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
          for (const v of rest) p.append("account", v);
        }),
      });
    }
    if (filters.direction !== "all")
      out.push({
        label: filters.direction === "in" ? "Money in" : "Money out",
        href: hrefWith((p) => p.delete("direction")),
      });
    if (filters.uncategorized)
      out.push({
        label: "Uncategorized",
        href: hrefWith((p) => p.delete("uncategorized")),
      });
    if (filters.category !== "")
      out.push({
        label: `Category: ${data.categories.find((c) => c.id === filters.category)?.name ?? "unknown"}`,
        href: hrefWith((p) => p.delete("category")),
      });
    if (filters.from !== "" && !errors.from)
      out.push({
        label: `From ${dateText(filters.from, errors.from)}`,
        href: hrefWith((p) => p.delete("from")),
      });
    if (filters.to !== "" && !errors.to)
      out.push({
        label: `Until ${dateText(filters.to, errors.to)}`,
        href: hrefWith((p) => p.delete("to")),
      });
    if (filters.min !== "")
      out.push({
        label: `Min ${filters.min}`,
        href: hrefWith((p) => p.delete("min")),
      });
    if (filters.max !== "")
      out.push({
        label: `Max ${filters.max}`,
        href: hrefWith((p) => p.delete("max")),
      });
    return out;
  });

  function title(tx: Tx) {
    return tx.counterpartyName ?? tx.description ?? "No description";
  }
  function subtitle(tx: Tx) {
    return tx.counterpartyName ? tx.description : null;
  }
  async function submitFrom(el: HTMLElement) {
    const form = el.closest("form");
    await tick();
    form?.requestSubmit();
  }
</script>

<svelte:head>
  <title>Payments · Kept</title>
</svelte:head>

{#snippet transferMarker(tx: Tx)}
  {#if tx.transfer}
    <span
      class="text-muted-foreground inline-flex max-w-full items-center gap-1 text-xs"
    >
      <ArrowLeftRightIcon class="size-3 shrink-0" aria-hidden="true" />
      <span class="truncate">
        {tx.transfer.direction === "out" ? "To" : "From"}
        {tx.transfer.peerAccountName}
      </span>
    </span>
    {#if tx.transfer.status === "needs_amount"}
      <Badge
        variant="outline"
        class="border-amber-500/50 text-amber-700 dark:text-amber-400"
      >
        needs amount
      </Badge>
    {/if}
  {/if}
{/snippet}

{#snippet sortHead(key: PaymentSort, class_?: string)}
  <Table.Head class={class_} aria-sort={ariaSort(key)}>
    <a
      href="{resolve('/(app)/payments')}{sortHref(key)}"
      class={cn(
        "hover:text-foreground focus-visible:ring-ring/50 -mx-1 inline-flex items-center gap-1 rounded-sm px-1 outline-none focus-visible:ring-[3px]",
        key === "amount" && "flex-row-reverse",
      )}
    >
      {SORT_LABELS[key]}
      {#if data.sort.key !== key}
        <ArrowUpDownIcon class="size-3.5 opacity-40" aria-hidden="true" />
      {:else if data.sort.order === "asc"}
        <ArrowUpIcon class="size-3.5" aria-hidden="true" />
      {:else}
        <ArrowDownIcon class="size-3.5" aria-hidden="true" />
      {/if}
    </a>
  </Table.Head>
{/snippet}

<div class="grid grid-cols-[minmax(0,1fr)] gap-6">
  <PageHeader
    title="Payments"
    description="Every payment in all your accounts."
  />

  <UpcomingPayments items={data.upcoming} days={data.upcomingDays} />

  <form method="GET" class="grid gap-3" aria-label="Filter payments">
    {#if !defaultSortChosen}
      <input type="hidden" name="sort" value={sortParam} />
      <input type="hidden" name="order" value={orderParam} />
    {/if}
    {#if page.url.searchParams.has("pageSize")}
      <input
        type="hidden"
        name="pageSize"
        value={page.url.searchParams.get("pageSize")}
      />
    {/if}
    {#if page.url.searchParams.has("days")}
      <input
        type="hidden"
        name="days"
        value={page.url.searchParams.get("days")}
      />
    {/if}
    {#each accountIds as id (id)}
      <input type="hidden" name="account" value={id} />
    {/each}
    {#if categoryChoice === "none"}
      <input type="hidden" name="uncategorized" value="true" />
    {:else if categoryChoice !== ""}
      <input type="hidden" name="category" value={categoryChoice} />
    {/if}

    <div class="flex flex-wrap items-center gap-2">
      <div class="relative min-w-0 flex-1 basis-full sm:basis-64">
        <SearchIcon
          class="text-muted-foreground pointer-events-none absolute start-3 top-1/2 size-4 -translate-y-1/2"
          aria-hidden="true"
        />
        <Input
          name="q"
          type="search"
          aria-label="Search payments"
          placeholder="Search counterparty, description, note"
          value={filters.q}
          class="ps-9"
        />
      </div>

      <Popover.Root>
        <Popover.Trigger
          class={cn(
            buttonVariants({ variant: "outline" }),
            "max-w-48 min-w-0 justify-between",
            errors.account && "border-destructive",
          )}
          aria-label="Accounts: {accountLabel}"
        >
          <span class="truncate">{accountLabel}</span>
          <ChevronDownIcon class="opacity-50" aria-hidden="true" />
        </Popover.Trigger>
        <Popover.Content
          align="start"
          class="w-72 max-w-[calc(100vw-2rem)] p-2"
        >
          <fieldset class="grid gap-0.5">
            <legend class="sr-only">Accounts</legend>
            {#each data.accounts as account (account.id)}
              <label
                class="hover:bg-muted has-focus-visible:ring-ring/50 flex cursor-pointer items-center gap-2 rounded-sm px-2 py-1.5 text-sm has-focus-visible:ring-[3px]"
              >
                <input
                  type="checkbox"
                  class="accent-primary size-4 shrink-0"
                  value={account.id}
                  bind:group={accountIds}
                />
                <span class="min-w-0 flex-1 truncate">
                  {account.name}{account.archived ? " (archived)" : ""}
                </span>
                <AccountTypeBadge type={account.type} />
              </label>
            {/each}
          </fieldset>
          {#if accountIds.length > 0}
            <Button
              variant="ghost"
              size="sm"
              class="mt-1 w-full"
              onclick={() => (accountIds = [])}
            >
              Show all accounts
            </Button>
          {/if}
          <p class="text-muted-foreground px-2 pt-2 text-xs">
            Press Apply to update the list.
          </p>
        </Popover.Content>
      </Popover.Root>

      <fieldset
        class="bg-muted inline-flex rounded-md p-0.5 text-sm"
        aria-label="Direction"
      >
        {#each [{ value: "all", label: "All" }, { value: "in", label: "Money in" }, { value: "out", label: "Money out" }] as option (option.value)}
          <label
            class="has-checked:bg-background has-checked:text-foreground text-muted-foreground has-focus-visible:ring-ring/50 cursor-pointer rounded-sm px-2.5 py-1 font-medium whitespace-nowrap has-checked:shadow-xs has-focus-visible:ring-[3px]"
          >
            <input
              type="radio"
              name="direction"
              class="sr-only"
              value={option.value}
              bind:group={direction}
              onchange={(e) => submitFrom(e.currentTarget)}
            />
            {option.label}
          </label>
        {/each}
      </fieldset>

      <div class="flex items-center gap-2 sm:hidden">
        <label for="f-sort" class="text-muted-foreground text-sm">
          Sort by
        </label>
        <NativeSelect.Root
          id="f-sort"
          bind:value={sortChoice}
          onchange={(e) => submitFrom(e.currentTarget)}
        >
          {#each SORT_CHOICES as choice (choice.value)}
            <NativeSelect.Option value={choice.value}>
              {choice.label}
            </NativeSelect.Option>
          {/each}
        </NativeSelect.Root>
      </div>
    </div>

    {#if errors.account}
      <p class="text-destructive text-sm" role="alert">{errors.account[0]}</p>
    {/if}

    <Collapsible.Root
      open={moreOpen}
      onOpenChange={(v) => (moreChoice = v)}
      class="grid gap-3"
    >
      <div class="flex flex-wrap items-center gap-2">
        <Collapsible.Trigger
          class={cn(buttonVariants({ variant: "ghost", size: "sm" }))}
        >
          <FilterIcon /> More filters
          <ChevronDownIcon
            class={cn("transition-transform", moreOpen && "rotate-180")}
            aria-hidden="true"
          />
        </Collapsible.Trigger>
        <Button type="submit" variant="secondary" size="sm">
          <SearchIcon /> Apply
        </Button>
        {#if hasFilters}
          <Button variant="ghost" size="sm" href={clearHref}>Clear</Button>
        {/if}
      </div>
      <Collapsible.Content>
        <div class="grid grid-cols-2 items-start gap-3 lg:grid-cols-3">
          <FormField
            label="Category"
            for="f-category"
            errors={errors.category}
            class="col-span-2 lg:col-span-1"
          >
            <NativeSelect.Root
              id="f-category"
              class="w-full"
              bind:value={categoryChoice}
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
              placeholder="-100.00"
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
              placeholder="500.00"
              value={filters.max}
              aria-invalid={!!errors.max}
            />
          </FormField>
        </div>
      </Collapsible.Content>
    </Collapsible.Root>
  </form>

  {#if chips.length > 0}
    <ul class="flex flex-wrap items-center gap-2" aria-label="Active filters">
      {#each chips as chip (chip.href)}
        <li class="max-w-full">
          <Badge
            variant="secondary"
            href={chip.href}
            class="max-w-full py-1 pe-1.5"
            aria-label="Remove filter: {chip.label}"
          >
            <span class="truncate">{chip.label}</span>
            <XIcon aria-hidden="true" />
          </Badge>
        </li>
      {/each}
    </ul>
  {/if}

  {#if transactions.total === 0}
    <Empty.Root class="border border-dashed">
      <Empty.Header>
        <Empty.Media variant="icon"><ListIcon /></Empty.Media>
        {#if hasFilters}
          <Empty.Title>No matching payments</Empty.Title>
          <Empty.Description>
            Nothing matches these filters. Try a wider range or clear them.
          </Empty.Description>
        {:else}
          <Empty.Title>No payments yet</Empty.Title>
          <Empty.Description>
            Import a statement and every payment will show up here.
          </Empty.Description>
        {/if}
      </Empty.Header>
      <Empty.Content>
        {#if hasFilters}
          <Button variant="outline" href={clearHref}>Clear filters</Button>
        {:else}
          <Button href={resolve("/(app)/import")}>
            <UploadIcon /> Import statement
          </Button>
        {/if}
      </Empty.Content>
    </Empty.Root>
  {:else}
    <div
      class="text-muted-foreground flex flex-col gap-1 text-sm"
      aria-label="Totals"
    >
      {#each data.totals as total (total.currency)}
        <p class="flex flex-wrap items-center gap-x-2">
          <span class="text-foreground font-medium">{total.currency}</span>
          <span>
            In
            <Amount value={total.inflow} currency={total.currency} flow />
          </span>
          <span aria-hidden="true">·</span>
          <span>
            Out
            <Amount value={total.outflow} currency={total.currency} />
          </span>
          <span aria-hidden="true">·</span>
          <span class="tabular-nums">
            {total.count}
            {total.count === 1 ? "payment" : "payments"}
          </span>
        </p>
      {/each}
      <p class="text-xs">
        Transfers between your accounts count on both sides.
      </p>
    </div>

    <div class="hidden sm:block">
      <Table.Root>
        <Table.Header>
          <Table.Row>
            {@render sortHead("date", "w-32")}
            {@render sortHead("counterparty")}
            {@render sortHead("account", "w-56")}
            <Table.Head class="w-44">Category</Table.Head>
            {@render sortHead("amount", "w-40 text-end")}
          </Table.Row>
        </Table.Header>
        <Table.Body>
          {#each transactions.items as tx (tx.id)}
            <Table.Row class="relative">
              <Table.Cell class="align-top whitespace-nowrap">
                {prefs.date(tx.bookingDate)}
              </Table.Cell>
              <Table.Cell class="max-w-0 align-top whitespace-normal">
                <div class="flex items-center gap-1.5">
                  <a
                    href="{resolve('/(app)/accounts/[id]', {
                      id: tx.accountId,
                    })}?tx={tx.id}"
                    class="focus-visible:ring-ring/50 truncate rounded-sm font-medium outline-none after:absolute after:inset-0 hover:underline focus-visible:ring-[3px]"
                  >
                    {title(tx)}
                  </a>
                  {#if tx.note}
                    <StickyNoteIcon
                      class="text-muted-foreground size-3.5 shrink-0"
                      aria-label="Has a note"
                    />
                  {/if}
                </div>
                {#if subtitle(tx)}
                  <div class="text-muted-foreground truncate text-xs">
                    {subtitle(tx)}
                  </div>
                {/if}
                {#if tx.transfer}
                  <div class="mt-0.5 flex flex-wrap items-center gap-1.5">
                    {@render transferMarker(tx)}
                  </div>
                {/if}
              </Table.Cell>
              <Table.Cell class="align-top whitespace-normal">
                <div class="truncate">{tx.accountName}</div>
                {#if tx.accountType !== "current"}
                  <AccountTypeBadge type={tx.accountType} class="mt-0.5" />
                {/if}
              </Table.Cell>
              <Table.Cell class="align-top whitespace-normal">
                {#if tx.categoryName}
                  <span class="line-clamp-2">{tx.categoryName}</span>
                {:else}
                  <span class="text-muted-foreground">Uncategorized</span>
                {/if}
              </Table.Cell>
              <Table.Cell class="text-end align-top">
                <Amount value={tx.amount} currency={tx.currency} flow />
                {#if tx.originalAmount !== null && tx.originalCurrency}
                  <div class="text-muted-foreground text-xs">
                    <Amount
                      value={tx.originalAmount}
                      currency={tx.originalCurrency}
                    />
                  </div>
                {/if}
              </Table.Cell>
            </Table.Row>
          {/each}
        </Table.Body>
      </Table.Root>
    </div>

    <ul class="divide-y rounded-md border sm:hidden">
      {#each transactions.items as tx (tx.id)}
        <li>
          <a
            href="{resolve('/(app)/accounts/[id]', {
              id: tx.accountId,
            })}?tx={tx.id}"
            class="hover:bg-muted/50 focus-visible:ring-ring/50 grid gap-1 p-3 outline-none focus-visible:ring-[3px]"
          >
            <span class="flex items-start justify-between gap-3">
              <span class="min-w-0 font-medium break-words">{title(tx)}</span>
              <Amount
                value={tx.amount}
                currency={tx.currency}
                flow
                class="shrink-0 font-medium"
              />
            </span>
            {#if subtitle(tx)}
              <span class="text-muted-foreground truncate text-xs">
                {subtitle(tx)}
              </span>
            {/if}
            <span
              class="text-muted-foreground flex flex-wrap items-center gap-x-2 gap-y-1 text-xs"
            >
              <span class="tabular-nums">{prefs.date(tx.bookingDate)}</span>
              <span aria-hidden="true">·</span>
              <span class="min-w-0 truncate">{tx.accountName}</span>
              {#if tx.accountType !== "current"}
                <AccountTypeBadge type={tx.accountType} />
              {/if}
              <span aria-hidden="true">·</span>
              <span class="min-w-0 truncate">
                {tx.categoryName ?? "Uncategorized"}
              </span>
            </span>
            {#if tx.transfer}
              <span class="flex flex-wrap items-center gap-1.5">
                {@render transferMarker(tx)}
              </span>
            {/if}
          </a>
        </li>
      {/each}
    </ul>

    <nav
      class="flex flex-wrap items-center justify-between gap-2"
      aria-label="Pagination"
    >
      <p class="text-muted-foreground text-sm tabular-nums">
        {first}–{last} of {transactions.total}
      </p>
      <div class="flex items-center gap-2">
        <Button
          variant="outline"
          size="sm"
          href={pageHref(transactions.page - 1)}
          disabled={transactions.page <= 1}
        >
          Previous
        </Button>
        <span class="text-muted-foreground text-sm tabular-nums">
          Page {transactions.page} of {transactions.pageCount}
        </span>
        <Button
          variant="outline"
          size="sm"
          href={pageHref(transactions.page + 1)}
          disabled={transactions.page >= transactions.pageCount}
        >
          Next
        </Button>
      </div>
    </nav>
  {/if}
</div>
