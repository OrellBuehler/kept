<script lang="ts">
  import { tick } from "svelte";
  import { enhance, type SubmitFunction } from "$app/forms";
  import PlusIcon from "@lucide/svelte/icons/plus";
  import XIcon from "@lucide/svelte/icons/x";
  import Amount from "$lib/components/Amount.svelte";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import * as NativeSelect from "$lib/components/ui/native-select";
  import { Spinner } from "$lib/components/ui/spinner";
  import { minorToInput } from "$lib/amount-input";
  import { categoryLabel, type CategoryOption } from "$lib/category-types";
  import type { FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import { MAX_SPLIT_NOTE, MAX_SPLIT_PARTS } from "$lib/ledger-types";
  import { minor } from "$lib/money";
  import {
    categoriesForRow,
    checkSplit,
    isBlankRow,
    type SplitRow,
  } from "./split-editor";
  import type { PageData } from "./$types";

  type Tx = PageData["transactions"]["items"][number];

  let {
    transaction,
    categories,
    currency,
    ownTransfer,
  }: {
    transaction: Tx;
    categories: CategoryOption[];
    currency: string;
    ownTransfer: boolean;
  } = $props();

  type EditorRow = SplitRow & { key: number; noteOpen: boolean };

  const uid = $props.id();
  let root = $state<HTMLDivElement>();
  let editing = $state(false);
  let rows = $state<EditorRow[]>([]);
  let tried = $state(false);
  let pending = $state(false);
  let removing = $state(false);
  let errors = $state<NonNullable<FormErrors>>({});
  let nextKey = 0;

  const splits = $derived(transaction.splits);
  const offered = $derived(
    !ownTransfer &&
      !transaction.transfer &&
      transaction.source !== "mirror" &&
      categories.some((c) => c.id !== transaction.categoryId),
  );
  const main = $derived(
    categories.find((c) => c.id === transaction.categoryId),
  );
  const mainName = $derived(main ? categoryLabel(main, categories) : null);
  const restSaved = $derived(
    minor(
      splits.reduce<number>((sum, s) => sum - s.amount, transaction.amount),
    ),
  );
  const check = $derived(checkSplit(transaction, rows, currency));
  const usedUp = $derived(
    tried && check.rest <= 0 && !check.rows.some((r) => r.category || r.amount),
  );
  const canAdd = $derived(
    rows.length < MAX_SPLIT_PARTS &&
      categories.some(
        (c) =>
          c.id !== transaction.categoryId &&
          !rows.some((r) => r.categoryId === c.id),
      ),
  );
  const serverErrors = $derived([...new Set(Object.values(errors).flat())]);

  const newRow = (values: Partial<SplitRow> = {}): EditorRow => ({
    categoryId: "",
    amount: "",
    note: "",
    ...values,
    key: nextKey++,
    noteOpen: !!values.note,
  });

  async function focus(selector: string) {
    await tick();
    root?.querySelector<HTMLElement>(selector)?.focus();
  }

  function open() {
    rows =
      splits.length > 0
        ? splits.map((s) =>
            newRow({
              categoryId: s.categoryId ?? "",
              amount: minorToInput(s.amount, currency),
              note: s.note ?? "",
            }),
          )
        : [newRow()];
    tried = false;
    errors = {};
    editing = true;
    void focus("select[name=partCategoryId]");
  }

  function close() {
    editing = false;
    void focus("[data-split-open]");
  }

  function addRow() {
    const row = newRow();
    rows.push(row);
    void focus(`[data-row="${row.key}"] select`);
  }

  function removeRow(index: number) {
    rows.splice(index, 1);
    const next = rows[Math.min(index, rows.length - 1)];
    void focus(next ? `[data-row="${next.key}"] select` : "[data-split-add]");
  }

  function openNote(row: EditorRow) {
    row.noteOpen = true;
    void focus(`[data-row="${row.key}"] input[name=partNote]`);
  }

  /** A row's error; a blank row only has one when there is nothing else to save. */
  function rowError(index: number) {
    if (!tried) return {};
    const row = rows[index]!;
    if (check.filled === 0 && isBlankRow(row)) {
      return {
        category: "Choose a category.",
        amount: "Enter an amount above zero.",
      };
    }
    return check.rows[index] ?? {};
  }

  const handler = submitHandler({
    setPending: (v) => (pending = v),
    setErrors: (e) => (errors = e),
    successMessage: "Payment split saved",
  });

  const save: SubmitFunction = async (input) => {
    tried = true;
    const invalid =
      (rows.length > 0 && check.filled === 0) ||
      check.rows.some((r) => r.category || r.amount) ||
      check.rest <= 0;
    if (invalid) {
      input.cancel();
      errors = {};
      await focus("[aria-invalid=true]");
      return;
    }
    const after = await handler(input);
    return async (options) => {
      await after?.(options);
      if (options.result.type === "success") close();
    };
  };

  const removeHandler = submitHandler({
    setPending: (v) => (removing = v),
    setErrors: (e) => (errors = e),
    successMessage: "Split removed",
  });

  const remove: SubmitFunction = async (input) => {
    const after = await removeHandler(input);
    return async (options) => {
      await after?.(options);
      if (options.result.type === "success") await focus("[data-split-open]");
    };
  };
</script>

<div bind:this={root} class="grid grid-cols-[minmax(0,1fr)] gap-2">
  {#if editing}
    <form
      method="POST"
      action="?/setSplits"
      class="grid grid-cols-[minmax(0,1fr)] gap-3 rounded-lg border p-3"
      aria-label="Split between categories"
      novalidate
      use:enhance={save}
    >
      <input type="hidden" name="transactionId" value={transaction.id} />
      {#each rows as row, i (row.key)}
        {@const error = rowError(i)}
        <fieldset
          data-row={row.key}
          class="grid min-w-0 grid-cols-[minmax(0,1fr)_2.75rem] items-center gap-x-1 gap-y-2"
        >
          <legend class="sr-only">Part {i + 1}</legend>
          <div class="min-w-0 *:w-full">
            <NativeSelect.Root
              name="partCategoryId"
              aria-label="Category of part {i + 1}"
              class="h-11 w-full"
              aria-invalid={!!error.category}
              aria-describedby={error.category
                ? `${uid}-${row.key}-category`
                : undefined}
              bind:value={row.categoryId}
            >
              <NativeSelect.Option value="">Category</NativeSelect.Option>
              {#each categoriesForRow(categories, transaction.categoryId, rows, i) as c (c.id)}
                <NativeSelect.Option value={c.id}>
                  {categoryLabel(c, categories)}
                </NativeSelect.Option>
              {/each}
            </NativeSelect.Root>
          </div>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            class="text-muted-foreground size-11"
            aria-label="Remove part {i + 1}"
            onclick={() => removeRow(i)}
          >
            <XIcon />
          </Button>
          {#if error.category}
            <p
              id="{uid}-{row.key}-category"
              class="text-destructive col-span-2 text-sm"
            >
              {error.category}
            </p>
          {/if}
          <div class="flex items-center gap-2">
            <span class="text-muted-foreground text-sm" aria-hidden="true">
              {currency}
            </span>
            <Input
              name="partAmount"
              inputmode="decimal"
              autocomplete="off"
              placeholder="0.00"
              aria-label="Amount of part {i + 1} in {currency}"
              class="h-11 text-end tabular-nums"
              aria-invalid={!!error.amount || usedUp}
              aria-describedby={error.amount
                ? `${uid}-${row.key}-amount`
                : usedUp
                  ? `${uid}-rest`
                  : undefined}
              bind:value={row.amount}
            />
          </div>
          {#if error.amount}
            <p
              id="{uid}-{row.key}-amount"
              class="text-destructive col-span-2 text-sm"
            >
              {error.amount}
            </p>
          {/if}
          {#if row.noteOpen}
            <Input
              name="partNote"
              maxlength={MAX_SPLIT_NOTE}
              placeholder="Note"
              aria-label="Note for part {i + 1}"
              class="col-start-1 h-11"
              bind:value={row.note}
            />
          {:else}
            <input type="hidden" name="partNote" value="" />
            <Button
              type="button"
              variant="link"
              class="text-muted-foreground col-start-1 h-11 justify-self-start px-0"
              onclick={() => openNote(row)}
            >
              Add a note
            </Button>
          {/if}
        </fieldset>
      {/each}

      {#if canAdd}
        <Button
          type="button"
          variant="outline"
          class="h-11 justify-self-start"
          data-split-add
          onclick={addRow}
        >
          <PlusIcon /> Add another part
        </Button>
      {/if}

      <p id="{uid}-rest" class="text-sm" aria-live="polite">
        {#if check.rest > 0}
          <Amount value={check.rest} {currency} />
          {mainName ? `stays in ${mainName}` : "stays without a category"}
        {:else}
          <span class="text-destructive">
            {check.rest < 0
              ? "The parts add up to more than the payment."
              : "The parts use up the whole payment."}
          </span>
        {/if}
      </p>

      {#if serverErrors.length > 0}
        <p class="text-destructive text-sm" role="alert">
          {serverErrors.join(" ")}
        </p>
      {/if}

      <div class="flex justify-end gap-2">
        <Button
          type="button"
          variant="ghost"
          class="h-11"
          disabled={pending}
          onclick={close}
        >
          Cancel
        </Button>
        <Button type="submit" class="h-11" disabled={pending}>
          {#if pending}<Spinner />{/if}
          Save split
        </Button>
      </div>
    </form>
  {:else if splits.length > 0}
    <ul
      class="grid grid-cols-[minmax(0,1fr)] gap-1.5 text-sm"
      aria-label="Split between categories"
    >
      <li class="flex items-start justify-between gap-3">
        <span class="min-w-0 wrap-anywhere">
          {mainName ?? "No category"}
          <span class="text-muted-foreground">(the rest)</span>
        </span>
        <Amount value={restSaved} {currency} flow />
      </li>
      {#each splits as part (part.id)}
        {@const category = categories.find((c) => c.id === part.categoryId)}
        <li class="flex items-start justify-between gap-3">
          <span class="grid min-w-0 wrap-anywhere">
            {category
              ? categoryLabel(category, categories)
              : (part.categoryName ?? "No category")}
            {#if part.note}
              <span class="text-muted-foreground text-xs">{part.note}</span>
            {/if}
          </span>
          <Amount value={part.amount} {currency} flow />
        </li>
      {/each}
    </ul>
    <div class="flex flex-wrap gap-x-4">
      {#if offered}
        <Button
          type="button"
          variant="link"
          class="h-11 px-0"
          data-split-open
          aria-label="Change split"
          onclick={open}
        >
          Change
        </Button>
      {/if}
      <form method="POST" action="?/setSplits" use:enhance={remove}>
        <input type="hidden" name="transactionId" value={transaction.id} />
        <Button
          type="submit"
          variant="link"
          class="text-muted-foreground h-11 px-0"
          disabled={removing}
        >
          {#if removing}<Spinner />{/if}
          Remove split
        </Button>
      </form>
    </div>
    {#if serverErrors.length > 0}
      <p class="text-destructive text-sm" role="alert">
        {serverErrors.join(" ")}
      </p>
    {/if}
  {:else if offered}
    <Button
      type="button"
      variant="link"
      class="text-muted-foreground h-11 justify-self-start px-0"
      data-split-open
      onclick={open}
    >
      Split between categories
    </Button>
  {/if}
</div>
