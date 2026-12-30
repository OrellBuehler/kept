<script lang="ts">
  import { enhance } from "$app/forms";
  import { untrack } from "svelte";
  import * as Dialog from "$lib/components/ui/dialog";
  import * as NativeSelect from "$lib/components/ui/native-select";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { Spinner } from "$lib/components/ui/spinner";
  import FormField from "$lib/components/FormField.svelte";
  import {
    BUDGET_PERIODS,
    categoryLabel,
    type BudgetPeriod,
    type CategoryOption,
  } from "$lib/category-types";
  import type { FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import { usePreferences } from "$lib/preferences.svelte";
  import { currencyExponent, toDecimalString, type Minor } from "$lib/money";

  interface Editable {
    budgetId: string;
    categoryId: string;
    budget: Minor;
  }

  let {
    open = $bindable(false),
    budget = null,
    currency = "",
    period = "month",
    presetCategoryId = "",
    categories,
    currencies,
  }: {
    open?: boolean;
    budget?: Editable | null;
    /** The currency of the budget being edited or added. */
    currency?: string;
    /** The period of the budget being edited, or the one a new budget starts with. */
    period?: BudgetPeriod;
    presetCategoryId?: string;
    categories: CategoryOption[];
    currencies: string[];
  } = $props();

  const prefs = usePreferences();
  const uid = $props.id();
  let pending = $state(false);
  let errors = $state<NonNullable<FormErrors>>({});
  let categoryId = $state("");
  let chosenPeriod = $state<BudgetPeriod>("month");
  let chooseCurrency = $state(false);

  $effect(() => {
    if (!open) return;
    untrack(() => {
      errors = {};
      chooseCurrency = false;
      chosenPeriod = period;
      categoryId =
        budget?.categoryId ?? (presetCategoryId || (categories[0]?.id ?? ""));
    });
  });

  const defaultCurrency = $derived(
    currency || currencies[0] || prefs.defaultCurrency,
  );
  // With one currency there is nothing to choose; the field opens on demand.
  const showCurrency = $derived(
    chooseCurrency ||
      !!errors.currency ||
      currencies.length !== 1 ||
      defaultCurrency !== currencies[0],
  );

  const editing = $derived(budget !== null);
  const yearly = $derived(chosenPeriod === "year");
  const limitLabel = $derived(yearly ? "Yearly limit" : "Monthly limit");
  const amountText = $derived(
    budget ? toDecimalString(budget.budget, currencyExponent(currency)) : "",
  );
</script>

<Dialog.Root bind:open>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto">
    <Dialog.Header>
      <Dialog.Title>{editing ? "Edit budget" : "Add budget"}</Dialog.Title>
      <Dialog.Description>
        {yearly
          ? "A spending limit from January to December, for bills that do not come every month. Subcategories count too."
          : "A monthly spending limit. Subcategories count too, except those with a yearly budget."}
      </Dialog.Description>
    </Dialog.Header>
    <form
      method="POST"
      action={editing ? "?/updateBudget" : "?/createBudget"}
      class="grid gap-4 [&_[data-slot=native-select-wrapper]]:w-full"
      use:enhance={submitHandler({
        setPending: (v) => (pending = v),
        setErrors: (e) => (errors = e),
        knownFields: ["categoryId", "currency", "amount", "period"],
        successMessage: editing ? "Budget updated" : "Budget added",
        onSuccess: () => (open = false),
      })}
    >
      {#if budget}
        <input type="hidden" name="id" value={budget.budgetId} />
      {/if}
      <FormField
        label="Category"
        for="{uid}-category"
        errors={errors.categoryId}
      >
        <NativeSelect.Root
          id="{uid}-category"
          name="categoryId"
          class="w-full"
          required
          bind:value={categoryId}
        >
          {#each categories as c (c.id)}
            <NativeSelect.Option value={c.id}>
              {categoryLabel(c, categories)}
            </NativeSelect.Option>
          {/each}
        </NativeSelect.Root>
      </FormField>
      <FormField label="Period" for="{uid}-period" errors={errors.period}>
        <NativeSelect.Root
          id="{uid}-period"
          name="period"
          class="w-full"
          bind:value={chosenPeriod}
        >
          {#each BUDGET_PERIODS as p (p)}
            <NativeSelect.Option value={p}>
              {p === "year" ? "Yearly" : "Monthly"}
            </NativeSelect.Option>
          {/each}
        </NativeSelect.Root>
      </FormField>
      <FormField
        label={showCurrency ? limitLabel : `${limitLabel} (${defaultCurrency})`}
        for="{uid}-amount"
        errors={errors.amount}
      >
        <Input
          id="{uid}-amount"
          name="amount"
          required
          inputmode="decimal"
          class="tabular-nums"
          placeholder="400.00"
          value={amountText}
          aria-invalid={!!errors.amount}
        />
      </FormField>
      {#if showCurrency}
        <FormField
          label="Currency"
          for="{uid}-currency"
          errors={errors.currency}
        >
          <Input
            id="{uid}-currency"
            name="currency"
            required
            maxlength={3}
            list="{uid}-currencies"
            class="font-mono uppercase"
            placeholder="CHF"
            value={defaultCurrency}
            aria-invalid={!!errors.currency}
          />
          <datalist id="{uid}-currencies">
            {#each currencies as c (c)}
              <option value={c}></option>
            {/each}
          </datalist>
        </FormField>
      {:else}
        <input type="hidden" name="currency" value={defaultCurrency} />
        <Button
          type="button"
          variant="link"
          size="sm"
          class="text-muted-foreground -mt-2 w-fit px-0"
          onclick={() => (chooseCurrency = true)}
        >
          Use another currency
        </Button>
      {/if}
      {#if errors.form?.length}
        <p class="text-destructive text-sm" role="alert">
          {errors.form.join(" ")}
        </p>
      {/if}
      <Dialog.Footer>
        <Button
          type="button"
          variant="outline"
          onclick={() => (open = false)}
          disabled={pending}
        >
          Cancel
        </Button>
        <Button type="submit" disabled={pending}>
          {#if pending}<Spinner />{/if}
          {editing ? "Save" : "Add budget"}
        </Button>
      </Dialog.Footer>
    </form>
  </Dialog.Content>
</Dialog.Root>
