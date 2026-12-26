<script lang="ts">
  import FoldChevron from "$lib/components/app/fold-chevron.svelte";
  import { enhance } from "$app/forms";
  import { Button } from "$lib/components/ui/button";
  import * as Collapsible from "$lib/components/ui/collapsible";
  import { Input } from "$lib/components/ui/input";
  import { Textarea } from "$lib/components/ui/textarea";
  import * as Select from "$lib/components/ui/select";
  import { Spinner } from "$lib/components/ui/spinner";
  import FormField from "$lib/components/FormField.svelte";
  import { COMMON_CURRENCIES } from "$lib/account-types";
  import Disclosure from "$lib/components/app/disclosure.svelte";
  import {
    ADDRESS_FIELDS,
    addressForIban,
    addressState,
    addressValues,
    BILL_FIELDS,
    formatAddress,
    KIND_LABELS,
    REFERENCE_TYPE_LABELS,
    type BillFormValues,
  } from "$lib/bill-display";
  import { BILL_KINDS, BILL_REFERENCE_TYPES } from "$lib/bill-types";
  import { formatReference } from "$lib/references";
  import type { FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import { formatIban, normalizeIban } from "$lib/iban";
  import { cn } from "$lib/utils";

  /** The fields most bills do not need, folded away until they hold something. */
  const MORE_FIELDS = [
    "kind",
    "invoiceNumber",
    "creditorIban",
    ...ADDRESS_FIELDS,
    "issueDate",
    "referenceType",
    "reference",
    "message",
    "expectedAccountId",
    "taxYear",
    "notes",
  ] as const;

  let {
    action,
    values,
    accounts,
    documentId = null,
    submitLabel,
    successMessage,
    lockKindAndCurrency = false,
    onSuccess,
    onCancel,
    saved,
  }: {
    action: string;
    values: BillFormValues;
    accounts: { id: string; name: string; currency: string }[];
    documentId?: string | null;
    submitLabel: string;
    successMessage?: string;
    /** The bill has payments, so its kind and currency can no longer change. */
    lockKindAndCurrency?: boolean;
    onSuccess?: () => void;
    onCancel?: () => void;
    /** The stored IBAN and address, when `values` may already differ from them. */
    saved?: BillFormValues;
  } = $props();

  const uid = $props.id();
  let pending = $state(false);
  let errors = $state<NonNullable<FormErrors>>({});
  // svelte-ignore state_referenced_locally
  let kind = $state(values.kind);
  // svelte-ignore state_referenced_locally
  let referenceType = $state(values.referenceType);
  // svelte-ignore state_referenced_locally
  let expectedAccountId = $state(values.expectedAccountId);
  // svelte-ignore state_referenced_locally
  let currency = $state(values.currency);
  let moreOpen = $state(
    MORE_FIELDS.some((key) =>
      key === "kind" ? values.kind !== "invoice" : values[key] !== "",
    ),
  );

  // svelte-ignore state_referenced_locally
  const before = saved ?? values;
  // svelte-ignore state_referenced_locally
  let creditor = $state(
    // A PDF that brought a new IBAN without an address leaves the old one behind.
    ADDRESS_FIELDS.every((key) => values[key] === before[key])
      ? addressForIban(
          addressState(before.creditorIban, addressValues(values)),
          values.creditorIban,
        )
      : addressState(values.creditorIban, addressValues(values)),
  );
  // svelte-ignore state_referenced_locally
  let iban = $state(values.creditorIban);
  // svelte-ignore state_referenced_locally
  let addressOpen = $state(creditor.removed !== null);
  const addressLine = $derived(formatAddress(creditor.address));

  function ibanChanged(e: Event & { currentTarget: HTMLInputElement }) {
    iban = e.currentTarget.value;
    creditor = addressForIban(creditor, iban);
  }

  const accountLabel = $derived(
    accounts.find((a) => a.id === expectedAccountId)?.name ?? "None",
  );

  function groupIban(e: FocusEvent & { currentTarget: HTMLInputElement }) {
    const v = e.currentTarget.value.trim();
    if (v) e.currentTarget.value = formatIban(v);
  }

  function groupReference(e: FocusEvent & { currentTarget: HTMLInputElement }) {
    const v = e.currentTarget.value.trim();
    if (v) e.currentTarget.value = formatReference(v);
  }
</script>

<form
  method="POST"
  {action}
  class="grid grid-cols-[minmax(0,1fr)] gap-4"
  use:enhance={submitHandler({
    setPending: (v) => (pending = v),
    setErrors: (e) => {
      errors = e;
      if (MORE_FIELDS.some((key) => e[key]?.length)) moreOpen = true;
      if (ADDRESS_FIELDS.some((key) => e[key]?.length)) addressOpen = true;
    },
    knownFields: BILL_FIELDS,
    successMessage,
    onSuccess: () => onSuccess?.(),
  })}
>
  {#if documentId}
    <input type="hidden" name="documentId" value={documentId} />
  {/if}
  <input type="hidden" name="kind" value={kind} />
  <input type="hidden" name="referenceType" value={referenceType} />
  <input type="hidden" name="expectedAccountId" value={expectedAccountId} />

  <FormField label="From" for="{uid}-creditor" errors={errors.creditorName}>
    <Input
      id="{uid}-creditor"
      name="creditorName"
      maxlength={140}
      autocomplete="off"
      placeholder="Company or person"
      value={values.creditorName}
      aria-invalid={!!errors.creditorName}
    />
  </FormField>

  <div class="grid grid-cols-[minmax(0,1fr)_7rem] gap-4">
    <FormField
      label="Amount"
      for="{uid}-amount"
      errors={errors.amount}
      hint="Leave empty if there is no fixed amount."
    >
      <Input
        id="{uid}-amount"
        name="amount"
        inputmode="decimal"
        autocomplete="off"
        placeholder="0.00"
        class="text-end tabular-nums"
        value={values.amount}
        aria-invalid={!!errors.amount}
      />
    </FormField>
    <FormField
      label="Currency"
      for="{uid}-currency"
      errors={errors.currency}
      hint={lockKindAndCurrency ? "Locked: has payments." : undefined}
    >
      {#if lockKindAndCurrency}
        <input type="hidden" name="currency" value={currency} />
      {/if}
      <Input
        id="{uid}-currency"
        name={lockKindAndCurrency ? undefined : "currency"}
        list="{uid}-currencies"
        required
        maxlength={3}
        minlength={3}
        autocapitalize="characters"
        autocomplete="off"
        class="font-mono uppercase"
        bind:value={currency}
        disabled={lockKindAndCurrency}
        aria-invalid={!!errors.currency}
      />
      <datalist id="{uid}-currencies">
        {#each COMMON_CURRENCIES as c (c)}
          <option value={c}></option>
        {/each}
      </datalist>
    </FormField>
  </div>

  <FormField label="Due date" for="{uid}-due" errors={errors.dueDate}>
    <Input
      id="{uid}-due"
      name="dueDate"
      type="date"
      class="sm:w-56"
      value={values.dueDate}
      aria-invalid={!!errors.dueDate}
    />
  </FormField>

  <Collapsible.Root bind:open={moreOpen} class="rounded-lg border">
    <Collapsible.Trigger
      class="focus-visible:ring-ring/50 flex w-full items-center gap-2 rounded-lg p-3 text-start text-sm outline-none focus-visible:ring-[3px]"
    >
      <FoldChevron />
      <span class="grid min-w-0">
        <span class="font-medium">More options</span>
        <span class="text-muted-foreground text-xs">
          IBAN, reference, tax year, notes and more. All optional.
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
          <div class="grid gap-4 sm:grid-cols-2">
            <FormField
              label="Type"
              for="{uid}-kind"
              errors={errors.kind}
              hint={lockKindAndCurrency
                ? "Locked: payments are linked to this bill."
                : "A credit note is money owed to you."}
            >
              <Select.Root
                type="single"
                bind:value={kind}
                disabled={lockKindAndCurrency}
              >
                <Select.Trigger
                  id="{uid}-kind"
                  aria-label="Type"
                  class="w-full"
                >
                  {KIND_LABELS[kind]}
                </Select.Trigger>
                <Select.Content>
                  {#each BILL_KINDS as k (k)}
                    <Select.Item value={k} label={KIND_LABELS[k]}>
                      {KIND_LABELS[k]}
                    </Select.Item>
                  {/each}
                </Select.Content>
              </Select.Root>
            </FormField>
            <FormField
              label="Invoice number"
              for="{uid}-number"
              errors={errors.invoiceNumber}
            >
              <Input
                id="{uid}-number"
                name="invoiceNumber"
                maxlength={100}
                autocomplete="off"
                value={values.invoiceNumber}
                aria-invalid={!!errors.invoiceNumber}
              />
            </FormField>
          </div>

          <FormField
            label="IBAN to pay to"
            for="{uid}-iban"
            errors={errors.creditorIban}
          >
            <Input
              id="{uid}-iban"
              name="creditorIban"
              class="font-mono"
              autocomplete="off"
              spellcheck={false}
              value={values.creditorIban}
              onchange={ibanChanged}
              onblur={groupIban}
              aria-invalid={!!errors.creditorIban}
            />
          </FormField>

          {#snippet part(
            key: (typeof ADDRESS_FIELDS)[number],
            label: string,
            maxlength: number,
          )}
            <FormField {label} for="{uid}-{key}" errors={errors[key]}>
              <Input
                id="{uid}-{key}"
                name={key}
                {maxlength}
                autocomplete="off"
                value={creditor.address[key]}
                oninput={(e) => {
                  creditor.address[key] = e.currentTarget.value;
                  creditor.owner = normalizeIban(iban);
                }}
                aria-invalid={!!errors[key]}
              />
            </FormField>
          {/snippet}

          <div class="grid gap-1">
            <p class="text-muted-foreground text-sm empty:hidden" role="status">
              {#if creditor.removed && !addressLine}
                Address removed, it belonged to the other IBAN.
              {/if}
            </p>
            <Disclosure
              title="Address"
              hint={addressOpen ? undefined : addressLine || undefined}
              bind:open={addressOpen}
            >
              <div class="grid gap-3">
                <div class="grid grid-cols-[minmax(0,1fr)_6rem] gap-3">
                  {@render part("creditorStreet", "Street", 70)}
                  {@render part("creditorHouseNumber", "No.", 16)}
                </div>
                <div class="grid grid-cols-[7rem_minmax(0,1fr)] gap-3">
                  {@render part("creditorPostalCode", "Postal code", 16)}
                  {@render part("creditorTown", "Town", 35)}
                </div>
                <div class="w-24">
                  {@render part("creditorCountry", "Country", 2)}
                </div>
              </div>
            </Disclosure>
          </div>

          <div class="grid gap-4 sm:grid-cols-[1fr_2fr]">
            <FormField
              label="Reference type"
              for="{uid}-reftype"
              errors={errors.referenceType}
            >
              <Select.Root type="single" bind:value={referenceType}>
                <Select.Trigger
                  id="{uid}-reftype"
                  aria-label="Reference type"
                  class="w-full"
                >
                  <span class="truncate">
                    {REFERENCE_TYPE_LABELS[referenceType]}
                  </span>
                </Select.Trigger>
                <Select.Content>
                  <Select.Item value="" label={REFERENCE_TYPE_LABELS[""]}>
                    {REFERENCE_TYPE_LABELS[""]}
                  </Select.Item>
                  {#each BILL_REFERENCE_TYPES as t (t)}
                    <Select.Item value={t} label={REFERENCE_TYPE_LABELS[t]}>
                      {REFERENCE_TYPE_LABELS[t]}
                    </Select.Item>
                  {/each}
                </Select.Content>
              </Select.Root>
            </FormField>
            <FormField
              label="Reference"
              for="{uid}-reference"
              errors={errors.reference}
            >
              <Input
                id="{uid}-reference"
                name="reference"
                class="font-mono"
                autocomplete="off"
                spellcheck={false}
                maxlength={40}
                value={values.reference}
                onblur={groupReference}
                aria-invalid={!!errors.reference}
              />
            </FormField>
          </div>

          <FormField
            label="Message"
            for="{uid}-message"
            errors={errors.message}
          >
            <Input
              id="{uid}-message"
              name="message"
              maxlength={500}
              autocomplete="off"
              value={values.message}
              aria-invalid={!!errors.message}
            />
          </FormField>

          <div class="grid gap-4 sm:grid-cols-2">
            <FormField
              label="Issue date"
              for="{uid}-issue"
              errors={errors.issueDate}
            >
              <Input
                id="{uid}-issue"
                name="issueDate"
                type="date"
                value={values.issueDate}
                aria-invalid={!!errors.issueDate}
              />
            </FormField>
            <FormField
              label="Account you pay from"
              for="{uid}-account"
              errors={errors.expectedAccountId}
            >
              <Select.Root type="single" bind:value={expectedAccountId}>
                <Select.Trigger
                  id="{uid}-account"
                  aria-label="Account you pay from"
                  class="w-full"
                >
                  <span class="truncate">{accountLabel}</span>
                </Select.Trigger>
                <Select.Content>
                  <Select.Item value="" label="None">None</Select.Item>
                  {#each accounts as a (a.id)}
                    <Select.Item value={a.id} label={a.name}>
                      {a.name} ({a.currency})
                    </Select.Item>
                  {/each}
                </Select.Content>
              </Select.Root>
            </FormField>
          </div>

          <FormField
            label="Tax year"
            for="{uid}-taxyear"
            errors={errors.taxYear}
            hint="Only for tax bills: the payment then counts on the Taxes page."
          >
            <Input
              id="{uid}-taxyear"
              name="taxYear"
              inputmode="numeric"
              maxlength={4}
              autocomplete="off"
              class="tabular-nums sm:w-56"
              placeholder="YYYY"
              value={values.taxYear}
              aria-invalid={!!errors.taxYear}
            />
          </FormField>

          <FormField label="Notes" for="{uid}-notes" errors={errors.notes}>
            <Textarea
              id="{uid}-notes"
              name="notes"
              rows={3}
              maxlength={2000}
              value={values.notes}
              aria-invalid={!!errors.notes}
            />
          </FormField>
        </div>
      {/snippet}
    </Collapsible.Content>
  </Collapsible.Root>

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
