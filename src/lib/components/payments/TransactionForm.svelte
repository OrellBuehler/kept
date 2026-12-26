<script lang="ts">
  import type { Snippet } from "svelte";
  import { enhance } from "$app/forms";
  import FoldChevron from "$lib/components/app/fold-chevron.svelte";
  import * as Collapsible from "$lib/components/ui/collapsible";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import * as NativeSelect from "$lib/components/ui/native-select";
  import { Textarea } from "$lib/components/ui/textarea";
  import { Spinner } from "$lib/components/ui/spinner";
  import FormField from "$lib/components/FormField.svelte";
  import { categoryLabel, type CategoryOption } from "$lib/category-types";
  import { minorToInput } from "$lib/amount-input";
  import { todayIso } from "$lib/format";
  import type { FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import { cn } from "$lib/utils";
  import type { TransactionView } from "$lib/server/ledger/transactions";

  /** Folded away until they hold something. */
  const MORE_FIELDS = [
    "valueDate",
    "counterpartyIban",
    "description",
    "reference",
    "note",
  ] as const;

  let {
    action,
    currency,
    transaction = null,
    top,
    noteOnly = false,
    categories = [],
    submitLabel,
    successMessage,
    onSuccess,
    onCancel,
  }: {
    action: string;
    /** Unknown until an account is chosen. */
    currency?: string;
    transaction?: TransactionView | null;
    /** Rendered above the fields, inside the form. */
    top?: Snippet;
    /** Imported rows: only the note is editable. */
    noteOnly?: boolean;
    /** Offered for a new payment; an existing one has its own category control. */
    categories?: CategoryOption[];
    submitLabel: string;
    successMessage: string;
    onSuccess?: () => void;
    onCancel?: () => void;
  } = $props();

  const uid = $props.id();
  let pending = $state(false);
  let errors = $state<NonNullable<FormErrors>>({});
  // svelte-ignore state_referenced_locally
  let direction = $state<"out" | "in">(
    transaction && transaction.amount > 0 ? "in" : "out",
  );
  // svelte-ignore state_referenced_locally
  let amountText = $state(
    transaction ? minorToInput(transaction.amount, currency!) : "",
  );

  const signedAmount = $derived(
    amountText.trim() === ""
      ? ""
      : (direction === "out" ? "-" : "") + amountText.trim(),
  );

  let moreOpen = $state(MORE_FIELDS.some((key) => !!transaction?.[key]));

  function onAmountInput(e: Event & { currentTarget: HTMLInputElement }) {
    const v = e.currentTarget.value.trimStart();
    if (v.startsWith("-")) {
      direction = "out";
      amountText = v.slice(1);
      e.currentTarget.value = amountText;
    } else if (v.startsWith("+")) {
      direction = "in";
      amountText = v.slice(1);
      e.currentTarget.value = amountText;
    } else {
      amountText = v;
    }
  }
</script>

{#snippet noteField()}
  <FormField label="Note (optional)" for="{uid}-note" errors={errors.note}>
    <Textarea
      id="{uid}-note"
      name="note"
      rows={3}
      maxlength={1000}
      value={transaction?.note ?? ""}
      aria-invalid={!!errors.note}
    />
  </FormField>
{/snippet}

<form
  method="POST"
  {action}
  class="grid gap-4"
  use:enhance={submitHandler({
    setPending: (v) => (pending = v),
    setErrors: (e) => {
      errors = e;
      if (MORE_FIELDS.some((key) => e[key]?.length)) moreOpen = true;
    },
    knownFields: noteOnly
      ? ["note"]
      : [
          "bookingDate",
          "valueDate",
          "amount",
          "counterpartyName",
          "counterpartyIban",
          "description",
          "reference",
          "note",
          "categoryId",
        ],
    successMessage,
    onSuccess: () => onSuccess?.(),
  })}
>
  {#if transaction}
    <input type="hidden" name="transactionId" value={transaction.id} />
  {/if}

  {@render top?.()}

  {#if noteOnly}
    {@render noteField()}
  {:else}
    <FormField label="Date" for="{uid}-date" errors={errors.bookingDate}>
      <Input
        id="{uid}-date"
        name="bookingDate"
        type="date"
        class="sm:w-56"
        required
        value={transaction?.bookingDate ?? todayIso()}
        aria-invalid={!!errors.bookingDate}
      />
    </FormField>
    <FormField
      label={currency ? `Amount (${currency})` : "Amount"}
      for="{uid}-amount"
      errors={errors.amount}
    >
      <input type="hidden" name="amount" value={signedAmount} />
      <div class="flex flex-wrap gap-2">
        <div class="flex shrink-0" role="group" aria-label="Direction">
          <Button
            type="button"
            variant={direction === "out" ? "default" : "outline"}
            class="rounded-e-none"
            aria-pressed={direction === "out"}
            onclick={() => (direction = "out")}
          >
            Money out
          </Button>
          <Button
            type="button"
            variant={direction === "in" ? "default" : "outline"}
            class={cn("rounded-s-none border-s-0")}
            aria-pressed={direction === "in"}
            onclick={() => (direction = "in")}
          >
            Money in
          </Button>
        </div>
        <Input
          id="{uid}-amount"
          data-autofocus
          inputmode="decimal"
          autocomplete="off"
          placeholder="0.00"
          class="w-auto min-w-32 flex-1 text-end tabular-nums"
          value={amountText}
          oninput={onAmountInput}
          aria-invalid={!!errors.amount}
        />
      </div>
    </FormField>

    <FormField
      label="Paid to or received from (optional)"
      for="{uid}-counterparty"
      errors={errors.counterpartyName}
    >
      <Input
        id="{uid}-counterparty"
        name="counterpartyName"
        maxlength={140}
        value={transaction?.counterpartyName ?? ""}
        aria-invalid={!!errors.counterpartyName}
      />
    </FormField>
    {#if !transaction && categories.length > 0}
      <FormField
        label="Category (optional)"
        for="{uid}-category"
        errors={errors.categoryId}
      >
        <NativeSelect.Root
          id="{uid}-category"
          name="categoryId"
          class="w-full"
          aria-invalid={!!errors.categoryId}
        >
          <NativeSelect.Option value="">Automatic</NativeSelect.Option>
          {#each categories as c (c.id)}
            <NativeSelect.Option value={c.id}>
              {categoryLabel(c, categories)}
            </NativeSelect.Option>
          {/each}
        </NativeSelect.Root>
      </FormField>
    {/if}

    <Collapsible.Root bind:open={moreOpen} class="rounded-lg border">
      <Collapsible.Trigger
        class="focus-visible:ring-ring/50 flex w-full items-center gap-2 rounded-lg p-3 text-start text-sm outline-none focus-visible:ring-[3px]"
      >
        <FoldChevron />
        <span class="grid min-w-0">
          <span class="font-medium">More options</span>
          <span class="text-muted-foreground text-xs">
            Value date, IBAN, description, reference and note. All optional.
          </span>
        </span>
      </Collapsible.Trigger>
      <Collapsible.Content forceMount>
        {#snippet child({ props, open })}
          <div
            {...props}
            class={cn(
              "grid grid-cols-[minmax(0,1fr)] gap-4 p-3 pt-1",
              !open && "hidden",
            )}
          >
            <FormField
              label="Value date (optional)"
              for="{uid}-value-date"
              errors={errors.valueDate}
            >
              <Input
                id="{uid}-value-date"
                name="valueDate"
                type="date"
                class="sm:w-56"
                value={transaction?.valueDate ?? ""}
                aria-invalid={!!errors.valueDate}
              />
            </FormField>
            <FormField
              label="Their IBAN (optional)"
              for="{uid}-cp-iban"
              errors={errors.counterpartyIban}
            >
              <Input
                id="{uid}-cp-iban"
                name="counterpartyIban"
                class="font-mono"
                autocomplete="off"
                value={transaction?.counterpartyIban ?? ""}
                aria-invalid={!!errors.counterpartyIban}
              />
            </FormField>
            <FormField
              label="Description (optional)"
              for="{uid}-description"
              errors={errors.description}
            >
              <Input
                id="{uid}-description"
                name="description"
                maxlength={500}
                value={transaction?.description ?? ""}
                aria-invalid={!!errors.description}
              />
            </FormField>
            <FormField
              label="Reference (optional)"
              for="{uid}-reference"
              errors={errors.reference}
            >
              <Input
                id="{uid}-reference"
                name="reference"
                class="font-mono"
                maxlength={35}
                value={transaction?.reference ?? ""}
                aria-invalid={!!errors.reference}
              />
            </FormField>
            {@render noteField()}
          </div>
        {/snippet}
      </Collapsible.Content>
    </Collapsible.Root>
  {/if}

  {#if errors.form?.length}
    <p class="text-destructive text-sm" role="alert">{errors.form.join(" ")}</p>
  {/if}

  <div class="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
    {#if onCancel}
      <Button
        type="button"
        variant="outline"
        onclick={onCancel}
        disabled={pending}
      >
        Cancel
      </Button>
    {/if}
    <Button type="submit" disabled={pending}>
      {#if pending}<Spinner />{/if}
      {submitLabel}
    </Button>
  </div>
</form>
