<script lang="ts">
  import PageHeader from "$lib/components/app/page-header.svelte";
  import { resolve } from "$app/paths";
  import { cn } from "$lib/utils";
  import * as Empty from "$lib/components/ui/empty";
  import { Button } from "$lib/components/ui/button";
  import ConfirmActionDialog from "$lib/components/ConfirmActionDialog.svelte";
  import { type ShareBasis } from "$lib/money";
  import { usePreferences } from "$lib/preferences.svelte";
  import ChevronLeftIcon from "@lucide/svelte/icons/chevron-left";
  import ChevronRightIcon from "@lucide/svelte/icons/chevron-right";
  import PiggyBankIcon from "@lucide/svelte/icons/piggy-bank";
  import PlusIcon from "@lucide/svelte/icons/plus";
  import type { BudgetPeriod } from "$lib/category-types";
  import type { PageProps } from "./$types";
  import BudgetCard from "./BudgetCard.svelte";
  import BudgetFormDialog from "./BudgetFormDialog.svelte";
  import type { BudgetCurrency, BudgetRow } from "./types";

  const prefs = usePreferences();

  let { data }: PageProps = $props();

  let formOpen = $state(false);
  let editing = $state<BudgetRow | null>(null);
  let formCurrency = $state("");
  let formPeriod = $state<BudgetPeriod>("month");
  let presetCategoryId = $state("");
  let deleteOpen = $state(false);
  let deleting = $state<BudgetRow | null>(null);

  const monthLabel = $derived(prefs.month(data.month));
  const expenseCategories = $derived(
    data.categories.filter((c) => c.kind === "expense"),
  );
  const empty = $derived(
    expenseCategories.length === 0 || data.report.currencies.length === 0,
  );
  const budgetsOf = (c: BudgetCurrency) => [
    ...c.rows,
    ...(c.yearly?.rows ?? []),
  ];
  // A currency card without budgets carries its own "Add budget" button.
  const anyBudget = $derived(
    data.report.currencies.some((c) => budgetsOf(c).length > 0),
  );

  function monthQuery(month: string) {
    const base = `?month=${month}`;
    return data.hasShared ? `${base}&basis=${data.basis}` : base;
  }
  function basisQuery(basis: ShareBasis) {
    return `?month=${data.month}&basis=${basis}`;
  }

  // Preselects a category that has no budget yet, so saving does not fail.
  function unused(currency: string) {
    const used = new Set(
      data.report.currencies
        .filter((c) => !currency || c.currency === currency)
        .flatMap((c) => budgetsOf(c).map((r) => r.categoryId)),
    );
    return expenseCategories.find((c) => !used.has(c.id))?.id ?? "";
  }

  function add(currency = "", categoryId = "") {
    editing = null;
    formCurrency = currency;
    formPeriod = "month";
    presetCategoryId = categoryId || unused(currency);
    formOpen = true;
  }
  function edit(row: BudgetRow, currency: string, period: BudgetPeriod) {
    editing = row;
    formCurrency = currency;
    formPeriod = period;
    presetCategoryId = "";
    formOpen = true;
  }
  function askDelete(row: BudgetRow) {
    deleting = row;
    deleteOpen = true;
  }
</script>

<svelte:head>
  <title>Budgets · Kept</title>
</svelte:head>

<PageHeader title="Budgets" class="mb-4">
  {#snippet actions()}
    <nav class="flex items-center gap-1" aria-label="Month">
      <Button
        variant="outline"
        size="icon"
        aria-label="Previous month"
        href="{resolve('/(app)/budgets')}{monthQuery(data.previousMonth)}"
      >
        <ChevronLeftIcon />
      </Button>
      <span class="min-w-32 text-center text-sm font-medium">{monthLabel}</span>
      <Button
        variant="outline"
        size="icon"
        aria-label="Next month"
        href="{resolve('/(app)/budgets')}{monthQuery(data.nextMonth)}"
      >
        <ChevronRightIcon />
      </Button>
      {#if data.month !== data.currentMonth}
        <Button
          variant="ghost"
          href="{resolve('/(app)/budgets')}{monthQuery(data.currentMonth)}"
        >
          This month
        </Button>
      {/if}
    </nav>
    {#if !empty && anyBudget}
      <Button onclick={() => add()}>
        <PlusIcon /> Add budget
      </Button>
    {/if}
  {/snippet}
</PageHeader>

{#if data.hasShared}
  <div class="mb-4 flex flex-wrap items-center gap-x-3 gap-y-1">
    <nav
      class="bg-muted inline-flex rounded-lg p-0.5"
      aria-label="Count shared accounts"
    >
      {#each [{ value: "share", label: "My share" }, { value: "total", label: "Total" }] as option (option.value)}
        <a
          href="{resolve('/(app)/budgets')}{basisQuery(
            option.value as ShareBasis,
          )}"
          data-sveltekit-reset="false"
          aria-current={data.basis === option.value ? "page" : undefined}
          class={cn(
            "focus-visible:ring-ring/50 rounded-md px-3 py-2 text-xs font-medium transition-colors outline-none focus-visible:ring-[3px] sm:py-1.5",
            data.basis === option.value
              ? "bg-background text-foreground shadow-sm"
              : "text-muted-foreground hover:text-foreground",
          )}
        >
          {option.label}
        </a>
      {/each}
    </nav>
    <p class="text-muted-foreground text-xs">
      {data.basis === "share"
        ? "Shared accounts count at your share."
        : "Shared accounts count in full."}
    </p>
  </div>
{/if}

{#if expenseCategories.length === 0}
  <Empty.Root class="border border-dashed">
    <Empty.Header>
      <Empty.Media variant="icon"><PiggyBankIcon /></Empty.Media>
      <Empty.Title>Create a category first</Empty.Title>
      <Empty.Description>
        A budget is a monthly or yearly spending limit for a category, such as
        groceries. Add a category first.
      </Empty.Description>
    </Empty.Header>
    <Empty.Content>
      <Button href={resolve("/(app)/settings/categories")}>
        Manage categories
      </Button>
    </Empty.Content>
  </Empty.Root>
{:else if data.report.currencies.length === 0}
  <Empty.Root class="border border-dashed">
    <Empty.Header>
      <Empty.Media variant="icon"><PiggyBankIcon /></Empty.Media>
      <Empty.Title>No budgets yet</Empty.Title>
      <Empty.Description>
        A budget is a monthly or yearly spending limit for a category. You then
        see what is left of it.
      </Empty.Description>
    </Empty.Header>
    <Empty.Content>
      <Button onclick={() => add()}>
        <PlusIcon /> Add budget
      </Button>
    </Empty.Content>
  </Empty.Root>
{:else}
  <div class="grid grid-cols-[minmax(0,1fr)] gap-4">
    {#each data.report.currencies as report (report.currency)}
      {@const common = {
        currency: report.currency,
        month: data.month,
        onAdd: add,
        onEdit: edit,
        onDelete: askDelete,
      }}
      {@const yearly = report.yearly?.rows ?? []}
      {#if report.rows.length > 0 || report.unbudgeted.length > 0 || yearly.length === 0}
        <BudgetCard
          {...common}
          period="month"
          section={report}
          unbudgeted={report.unbudgeted}
          apart={yearly}
        />
      {/if}
      {#if report.yearly && yearly.length > 0}
        <BudgetCard {...common} period="year" section={report.yearly} />
      {/if}
    {/each}
  </div>
{/if}

<BudgetFormDialog
  bind:open={formOpen}
  budget={editing}
  currency={formCurrency}
  period={formPeriod}
  {presetCategoryId}
  categories={expenseCategories}
  currencies={data.currencies}
/>

<ConfirmActionDialog
  bind:open={deleteOpen}
  title="Delete the budget for {deleting?.categoryName ?? 'this category'}?"
  description="Your payments are not affected."
  action="?/deleteBudget"
  fields={{ id: deleting?.budgetId ?? "" }}
  successMessage="Budget deleted"
/>
