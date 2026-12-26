<script lang="ts">
  import { enhance } from "$app/forms";
  import { afterNavigate } from "$app/navigation";
  import { resolve } from "$app/paths";
  import { page } from "$app/state";
  import { tick, untrack } from "svelte";
  import { SvelteSet, SvelteURLSearchParams } from "svelte/reactivity";
  import { toast } from "svelte-sonner";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import * as Empty from "$lib/components/ui/empty";
  import * as NativeSelect from "$lib/components/ui/native-select";
  import * as Popover from "$lib/components/ui/popover";
  import { Button, buttonVariants } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { Spinner } from "$lib/components/ui/spinner";
  import Amount from "$lib/components/Amount.svelte";
  import FormField from "$lib/components/FormField.svelte";
  import AddPaymentDialog from "$lib/components/payments/AddPaymentDialog.svelte";
  import DateAmountFields from "$lib/components/payments/DateAmountFields.svelte";
  import { failureMessage } from "$lib/form-submit";
  import { minor } from "$lib/money";
  import { usePreferences } from "$lib/preferences.svelte";
  import InfoIcon from "@lucide/svelte/icons/info";
  import ListIcon from "@lucide/svelte/icons/list";
  import PlusIcon from "@lucide/svelte/icons/plus";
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
    "atLeast",
    "atMost",
    "direction",
    "direct",
    "currency",
    "transfers",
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
      filters.atLeast !== "" ||
      filters.atMost !== "" ||
      filters.direction !== "all" ||
      filters.currency !== "" ||
      !filters.transfers,
  );
  const nothingYet = $derived(transactions.total === 0 && !hasFilters);

  const openAccounts = $derived(data.accounts.filter((a) => !a.archived));
  let addOpen = $state(false);

  let form = $state<HTMLFormElement | null>(null);
  let filtersOpen = $state(untrack(() => hasErrors));
  let closeAfterLoad = false;
  let selecting = $state(false);
  const selected = new SvelteSet<string>();
  let bulkChoice = $state("");
  let applying = $state(false);
  // Only what this page shows can be selected.
  const selectedIds = $derived(
    data.transactions.items.map((t) => t.id).filter((id) => selected.has(id)),
  );
  const allSelected = $derived(
    selectedIds.length > 0 &&
      selectedIds.length === data.transactions.items.length,
  );

  function stopSelecting() {
    selecting = false;
    selected.clear();
    bulkChoice = "";
  }

  function selectAll(all: boolean) {
    selected.clear();
    if (all) for (const t of data.transactions.items) selected.add(t.id);
  }

  // Every load that rejects a value shows it, also when it is the same value again.
  afterNavigate(() => {
    selected.clear();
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

  // Under a category filter the totals leave out the rest of a split payment.
  const countsParts = $derived(
    (filters.category !== "" || filters.uncategorized) &&
      transactions.items.some((tx) => tx.splits.length > 0),
  );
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
        receipts: tx.receipts,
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
        href: without("category", "direct"),
      });
    if (filters.direct)
      out.push({ label: "Without subcategories", href: without("direct") });
    if (filters.currency !== "")
      out.push({ label: filters.currency, href: without("currency") });
    if (!filters.transfers)
      out.push({ label: "Without own transfers", href: without("transfers") });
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
    if (filters.atLeast !== "" && !errors.atLeast)
      out.push({ label: `From ${filters.atLeast}`, href: without("atLeast") });
    if (filters.atMost !== "" && !errors.atMost)
      out.push({ label: `Up to ${filters.atMost}`, href: without("atMost") });
    if (filters.min !== "" && !errors.min)
      out.push({ label: `Min ${filters.min}`, href: without("min") });
    if (filters.max !== "" && !errors.max)
      out.push({ label: `Max ${filters.max}`, href: without("max") });
    return out;
  });

  // Money in and out as received and spent: moving money between own accounts is neither.
  const totals = $derived(
    data.totals.map((t) => {
      const moved = minor(t.transfers.inflow);
      const movedOut = minor(-t.transfers.outflow);
      // One transfer shows on both sides; with an account filter the sides are different transfers.
      const oneFigure =
        moved === 0 ||
        movedOut === 0 ||
        (moved === movedOut && filters.account.length === 0);
      return {
        currency: t.currency,
        count: t.count,
        inflow: minor(t.inflow - t.transfers.inflow),
        outflow: minor(t.outflow - t.transfers.outflow),
        transfers: t.transfers.count,
        onlyTransfers: t.transfers.count === t.count,
        moved: oneFigure ? (moved === 0 ? movedOut : moved) : null,
        movedIn: moved,
        movedOut,
      };
    }),
  );
  const offerWithoutTransfers = $derived(
    totals.some((t) => t.transfers > 0 && !t.onlyTransfers),
  );
  const withoutTransfersHref = $derived(
    hrefWith((p) => {
      p.set("transfers", "false");
      p.delete("page");
    }),
  );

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
  {#snippet addPayment()}
    <Button class="h-10" onclick={() => (addOpen = true)}>
      <PlusIcon /> Add payment
    </Button>
  {/snippet}
  <PageHeader
    title="Payments"
    actions={openAccounts.length > 0 ? addPayment : undefined}
  />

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
      <!-- Set by links, without a field of their own. -->
      {#if filters.direct && categoryChoice === filters.category}
        <input type="hidden" name="direct" value="true" />
      {/if}
      {#if filters.currency !== ""}
        <input type="hidden" name="currency" value={filters.currency} />
      {/if}
      {#if !filters.transfers}
        <input type="hidden" name="transfers" value="false" />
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

        <DateAmountFields {filters} {errors} today={data.today} />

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
    <div class="flex flex-wrap items-start justify-between gap-2">
      <div
        class="text-muted-foreground grid gap-0.5 text-sm"
        role="group"
        aria-label="Totals"
      >
        {#each totals as total (total.currency)}
          <p class="flex flex-wrap items-center gap-x-3">
            <span class="tabular-nums">
              {total.count}
              {total.count === 1 ? "payment" : "payments"}
            </span>
            {#if total.onlyTransfers}
              <span>
                {total.count === 1 ? "It is a transfer" : "All are transfers"}
                between your accounts
              </span>
            {:else}
              <span>
                Money in
                <Amount value={total.inflow} currency={total.currency} flow />
              </span>
              <span>
                Money out
                <Amount value={total.outflow} currency={total.currency} />
              </span>
            {/if}
          </p>
          {#if total.transfers > 0}
            <p class="text-xs">
              {total.onlyTransfers ? "" : "Without"}
              {#if total.moved !== null}
                <Amount value={total.moved} currency={total.currency} />
                moved between your accounts
              {:else}
                <Amount value={total.movedIn} currency={total.currency} /> in and
                <Amount value={total.movedOut} currency={total.currency} /> out between
                your accounts
              {/if}
            </p>
          {/if}
        {/each}
        {#if offerWithoutTransfers}
          <!-- eslint-disable svelte/no-navigation-without-resolve -->
          <a
            href={withoutTransfersHref}
            class="hover:text-foreground focus-visible:ring-ring/50 flex min-h-8 w-fit items-center rounded-sm text-xs underline underline-offset-4 outline-none focus-visible:ring-[3px]"
            data-sveltekit-reset="false"
          >
            Leave transfers out of the list
          </a>
          <!-- eslint-enable svelte/no-navigation-without-resolve -->
        {/if}
        {#if countsParts}
          <p class="text-xs">Split payments count with their part.</p>
        {/if}
      </div>
      <div class="ms-auto flex shrink-0 items-center gap-1">
        {#if data.categories.length > 0}
          <Button
            variant="ghost"
            size="sm"
            onclick={() => (selecting ? stopSelecting() : (selecting = true))}
          >
            {selecting ? "Cancel" : "Select"}
          </Button>
        {/if}
        <Button
          variant="ghost"
          size="sm"
          href="{resolve('/(app)/payments/export')}{page.url.search}"
          data-sveltekit-reload
          download
        >
          Export CSV
        </Button>
        <Popover.Root>
          <Popover.Trigger
            class={buttonVariants({ variant: "ghost", size: "icon-sm" })}
            aria-label="About these totals"
          >
            <InfoIcon />
          </Popover.Trigger>
          <Popover.Content align="end" class="w-64 text-sm">
            Totals cover everything that matches, on all pages.
            {filters.uncategorized
              ? "Transfers between your own accounts need no category and are left out."
              : filters.transfers
                ? "Transfers between your own accounts are listed, but count as neither money in nor out."
                : "Transfers between your own accounts are left out."}
          </Popover.Content>
        </Popover.Root>
      </div>
    </div>

    <PaymentList
      {rows}
      groupByDay={data.sort.key === "date"}
      linkState={{ fromPayments: true }}
      selection={selecting ? selected : undefined}
    />

    <Pager
      page={transactions.page}
      pageSize={transactions.pageSize}
      pageCount={transactions.pageCount}
      total={transactions.total}
      href={pageHref}
    />

    {#if selecting}
      <form
        method="POST"
        action="?/categorize"
        class="bg-card sticky bottom-[calc(var(--bottom-bar-offset)+0.5rem)] z-20 flex flex-wrap items-center gap-2 rounded-lg border p-2 shadow-lg"
        aria-label="Categorize the selected payments"
        use:enhance={() => {
          applying = true;
          const kept = filters.uncategorized
            ? data.transactions.items.filter(
                (t) => selected.has(t.id) && t.categoryId !== null,
              ).length
            : 0;
          return async ({ result, update }) => {
            applying = false;
            if (result.type === "success") {
              const n = Number(result.data?.categorized ?? 0);
              const what = `${n} ${n === 1 ? "payment" : "payments"}`;
              toast.success(
                bulkChoice === "none"
                  ? `${what} left without a category`
                  : `${what} categorized`,
                kept === 0
                  ? undefined
                  : {
                      description: `${kept} split ${kept === 1 ? "payment" : "payments"} left as before. Open a payment to file the part without a category.`,
                    },
              );
              stopSelecting();
            } else {
              toast.error(failureMessage(result));
            }
            await update({ reset: false, navigate: false });
          };
        }}
      >
        <label class="flex min-h-9 items-center gap-2 px-1 text-sm">
          <input
            type="checkbox"
            class="accent-primary size-4"
            checked={allSelected}
            indeterminate={selectedIds.length > 0 && !allSelected}
            onchange={(e) => selectAll(e.currentTarget.checked)}
          />
          Select all
        </label>
        <span class="text-muted-foreground text-sm tabular-nums" role="status">
          {selectedIds.length} selected
        </span>
        {#each selectedIds as id (id)}
          <input type="hidden" name="transactionId" value={id} />
        {/each}
        <input
          type="hidden"
          name="categoryId"
          value={bulkChoice === "none" ? "" : bulkChoice}
        />
        {#if filters.uncategorized}
          <input type="hidden" name="onlyUncategorized" value="true" />
        {/if}
        <div class="ms-auto flex gap-2">
          <NativeSelect.Root
            aria-label="Category"
            class="max-w-60 min-w-36"
            bind:value={bulkChoice}
          >
            <NativeSelect.Option value="" disabled>
              Category
            </NativeSelect.Option>
            {#each categoryOptions as option (option.id)}
              <NativeSelect.Option value={option.id}>
                {option.label}
              </NativeSelect.Option>
            {/each}
            <NativeSelect.Option value="none">No category</NativeSelect.Option>
          </NativeSelect.Root>
          <Button
            type="submit"
            disabled={applying || selectedIds.length === 0 || bulkChoice === ""}
          >
            {#if applying}<Spinner />{/if}
            Apply
          </Button>
        </div>
      </form>
    {/if}
  {/if}
</div>

<AddPaymentDialog
  bind:open={addOpen}
  accounts={openAccounts}
  categories={data.categories}
  preferred={filters.account.length === 1 ? filters.account[0] : null}
  chooseAccount
/>
