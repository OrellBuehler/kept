<script lang="ts">
  import { enhance } from "$app/forms";
  import { untrack } from "svelte";
  import FormField from "$lib/components/FormField.svelte";
  import { Button } from "$lib/components/ui/button";
  import * as Dialog from "$lib/components/ui/dialog";
  import { Input } from "$lib/components/ui/input";
  import * as NativeSelect from "$lib/components/ui/native-select";
  import { Spinner } from "$lib/components/ui/spinner";
  import { minorToInput } from "$lib/amount-input";
  import type { FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import { HEALTH_CURRENCY } from "$lib/health";
  import {
    HEALTH_COVERAGE_LABELS,
    HEALTH_COVERAGES,
    HEALTH_PAYER_LABELS,
    HEALTH_PAYERS,
    type HealthCoverage,
    type HealthPayer,
  } from "$lib/health-types";
  import { usePreferences } from "$lib/preferences.svelte";
  import type { HealthBill, HealthCost, HealthPerson } from "./types";

  let {
    open = $bindable(false),
    cost,
    startBill,
    people,
    bills,
    today,
    onSaved,
    onCloseAutoFocus,
  }: {
    open?: boolean;
    /** Null to add one. */
    cost: HealthCost | null;
    /** The bill a new cost starts from. */
    startBill: string | null;
    people: HealthPerson[];
    bills: HealthBill[];
    today: string;
    /** `year` is the one the cost counts for. */
    onSaved: (year: number) => void;
    onCloseAutoFocus: (event: Event) => void;
  } = $props();

  const uid = $props.id();
  const prefs = usePreferences();
  let pending = $state(false);
  let errors = $state<NonNullable<FormErrors>>({});
  let billId = $state("");
  let provider = $state("");
  let amount = $state("");
  let treatmentDate = $state("");
  let personId = $state("");
  let coverage = $state<HealthCoverage>("basic");
  let payer = $state<HealthPayer>("me");

  $effect(() => {
    if (!open) return;
    untrack(() => {
      errors = {};
      billId = cost?.billId ?? "";
      provider = cost?.provider ?? "";
      amount = cost ? minorToInput(cost.amount, HEALTH_CURRENCY) : "";
      treatmentDate = cost?.treatmentDate ?? today;
      personId = cost?.personId ?? people[0]?.id ?? "";
      coverage = cost?.coverage ?? "basic";
      payer = cost?.payer ?? "me";
      if (!cost && startBill) {
        billId = startBill;
        fillFromBill();
      }
    });
  });

  const likely = $derived(bills.filter((b) => b.likely));
  const others = $derived(bills.filter((b) => !b.likely));

  function fillFromBill() {
    const bill = bills.find((b) => b.id === billId);
    if (!bill) return;
    provider = bill.name ?? "";
    amount =
      bill.amount !== null && bill.currency === HEALTH_CURRENCY
        ? minorToInput(bill.amount, HEALTH_CURRENCY)
        : "";
    if (bill.date) treatmentDate = bill.date;
  }

  function billLabel(bill: HealthBill) {
    return [
      bill.name ?? "Unnamed bill",
      ...(bill.date ? [prefs.date(bill.date)] : []),
      ...(bill.amount !== null
        ? [prefs.amount(bill.amount, bill.currency)]
        : []),
    ].join(" · ");
  }

  const payerHint = $derived(
    payer === "insurer"
      ? "Usual for hospitals and pharmacies. The insurer then sends you a bill for your part. That bill is no health cost of its own."
      : undefined,
  );
</script>

<Dialog.Root bind:open>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto" {onCloseAutoFocus}>
    <Dialog.Header>
      <Dialog.Title>
        {cost ? "Edit health cost" : "Add health cost"}
      </Dialog.Title>
      <Dialog.Description>
        A bill of a doctor, pharmacy, lab or hospital.
      </Dialog.Description>
    </Dialog.Header>
    <form
      method="POST"
      action={cost ? "?/updateCost" : "?/createCost"}
      class="grid gap-4 [&_[data-slot=native-select-wrapper]]:w-full"
      use:enhance={submitHandler({
        setPending: (v) => (pending = v),
        setErrors: (e) => (errors = e),
        knownFields: [
          "personId",
          "treatmentDate",
          "provider",
          "amount",
          "coverage",
          "payer",
          "submittedOn",
          "note",
        ],
        successMessage: cost ? "Saved" : "Health cost added",
        onSuccess: () => (open = false),
        onApplied: () => onSaved(Number(treatmentDate.slice(0, 4))),
      })}
    >
      {#if cost}
        <input type="hidden" name="id" value={cost.id} />
        <input type="hidden" name="billId" value={billId} />
      {:else if bills.length > 0}
        <FormField label="From a bill" for="{uid}-bill" errors={errors.billId}>
          <NativeSelect.Root
            id="{uid}-bill"
            name="billId"
            class="w-full"
            bind:value={billId}
            onchange={fillFromBill}
          >
            <NativeSelect.Option value="">
              None, enter it by hand
            </NativeSelect.Option>
            {#if likely.length > 0}
              <NativeSelect.OptGroup label="Probably health costs">
                {#each likely as bill (bill.id)}
                  <NativeSelect.Option value={bill.id}>
                    {billLabel(bill)}
                  </NativeSelect.Option>
                {/each}
              </NativeSelect.OptGroup>
            {/if}
            {#if others.length > 0}
              <NativeSelect.OptGroup label="Other bills">
                {#each others as bill (bill.id)}
                  <NativeSelect.Option value={bill.id}>
                    {billLabel(bill)}
                  </NativeSelect.Option>
                {/each}
              </NativeSelect.OptGroup>
            {/if}
          </NativeSelect.Root>
        </FormField>
      {/if}
      {#if people.length > 1}
        <FormField label="Person" for="{uid}-person" errors={errors.personId}>
          <NativeSelect.Root
            id="{uid}-person"
            name="personId"
            class="w-full"
            bind:value={personId}
          >
            {#each people as p (p.id)}
              <NativeSelect.Option value={p.id}>{p.name}</NativeSelect.Option>
            {/each}
          </NativeSelect.Root>
        </FormField>
      {:else}
        <input type="hidden" name="personId" value={personId} />
      {/if}
      <FormField
        label="Treated by"
        for="{uid}-provider"
        errors={errors.provider}
      >
        <Input
          id="{uid}-provider"
          name="provider"
          required
          maxlength={140}
          autocomplete="off"
          bind:value={provider}
          aria-invalid={!!errors.provider}
        />
      </FormField>
      <div class="grid gap-4 sm:grid-cols-2">
        <FormField
          label="Amount ({HEALTH_CURRENCY})"
          for="{uid}-amount"
          errors={errors.amount}
        >
          <Input
            id="{uid}-amount"
            name="amount"
            required
            inputmode="decimal"
            autocomplete="off"
            class="tabular-nums"
            placeholder="0.00"
            bind:value={amount}
            aria-invalid={!!errors.amount}
          />
        </FormField>
        <FormField
          label="Treated on"
          for="{uid}-date"
          errors={errors.treatmentDate}
          hint="Its year decides which franchise counts, not the date of the bill."
        >
          <Input
            id="{uid}-date"
            name="treatmentDate"
            type="date"
            required
            bind:value={treatmentDate}
            aria-invalid={!!errors.treatmentDate}
          />
        </FormField>
      </div>
      <FormField
        label="Insurance"
        for="{uid}-coverage"
        errors={errors.coverage}
        hint={coverage === "exempt"
          ? "For example maternity and some prevention."
          : coverage === "none"
            ? "For example most dental care. You can still deduct it from taxes."
            : undefined}
      >
        <NativeSelect.Root
          id="{uid}-coverage"
          name="coverage"
          class="w-full"
          bind:value={coverage}
        >
          {#each HEALTH_COVERAGES as value (value)}
            <NativeSelect.Option {value}>
              {HEALTH_COVERAGE_LABELS[value]}
            </NativeSelect.Option>
          {/each}
        </NativeSelect.Root>
      </FormField>
      {#if coverage === "none"}
        <input type="hidden" name="payer" value={cost?.payer ?? "me"} />
      {:else}
        <FormField
          label="Who pays the bill"
          for="{uid}-payer"
          errors={errors.payer}
          hint={payerHint}
        >
          <NativeSelect.Root
            id="{uid}-payer"
            name="payer"
            class="w-full"
            bind:value={payer}
          >
            {#each HEALTH_PAYERS as value (value)}
              <NativeSelect.Option {value}>
                {HEALTH_PAYER_LABELS[value]}
              </NativeSelect.Option>
            {/each}
          </NativeSelect.Root>
        </FormField>
        {#if payer === "me"}
          <FormField
            label="Sent to the insurer on (optional)"
            for="{uid}-submitted"
            errors={errors.submittedOn}
          >
            <Input
              id="{uid}-submitted"
              name="submittedOn"
              type="date"
              value={cost?.submittedOn ?? ""}
              aria-invalid={!!errors.submittedOn}
            />
          </FormField>
        {/if}
      {/if}
      <FormField label="Note (optional)" for="{uid}-note" errors={errors.note}>
        <Input
          id="{uid}-note"
          name="note"
          maxlength={500}
          autocomplete="off"
          value={cost?.note ?? ""}
        />
      </FormField>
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
          {cost ? "Save" : "Add health cost"}
        </Button>
      </Dialog.Footer>
    </form>
  </Dialog.Content>
</Dialog.Root>
