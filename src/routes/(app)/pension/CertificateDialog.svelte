<script lang="ts">
  import { enhance } from "$app/forms";
  import { tick, untrack } from "svelte";
  import { toast } from "svelte-sonner";
  import * as Dialog from "$lib/components/ui/dialog";
  import * as NativeSelect from "$lib/components/ui/native-select";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { Spinner } from "$lib/components/ui/spinner";
  import Disclosure from "$lib/components/app/disclosure.svelte";
  import FormField from "$lib/components/FormField.svelte";
  import type { FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import { shareToInput, toDecimalString, type Minor } from "$lib/money";
  import {
    DEFAULT_INTEREST_BPS,
    EARLIEST_PENSION_AGE,
    REFERENCE_AGE,
  } from "$lib/pension";
  import type {
    PensionAccountView,
    PensionCertificateView,
  } from "$lib/pension-types";
  import PlusIcon from "@lucide/svelte/icons/plus";
  import XIcon from "@lucide/svelte/icons/x";
  import CertificateReader from "./CertificateReader.svelte";
  import type { ReadCertificate } from "./types";

  let {
    open = $bindable(false),
    certificate = null,
    accounts,
    defaultAccountId = null,
  }: {
    open?: boolean;
    /** The certificate being edited; null adds one. */
    certificate?: PensionCertificateView | null;
    accounts: PensionAccountView[];
    defaultAccountId?: string | null;
  } = $props();

  const uid = $props.id();
  const EARLY_AGES = REFERENCE_AGE - EARLIEST_PENSION_AGE;
  const ROW_FIELDS = ["earlyAge", "earlyCapital", "earlyPension"];
  const MORE_FIELDS = ["homeWithdrawal", ...ROW_FIELDS];

  let pending = $state(false);
  let errors = $state<NonNullable<FormErrors>>({});
  let accountId = $state("");
  let moreOpen = $state(false);
  let rows = $state<
    { key: number; age: string; capital: string; pension: string }[]
  >([]);
  let nextKey = 0;
  /** What a PDF said, in place of the certificate's own numbers. */
  let read = $state.raw<ReadCertificate | null>(null);
  const values = $derived({
    asOf: read?.asOf ?? certificate?.asOf,
    savings: read?.savings ?? certificate?.savings,
    projected: read?.projected ?? certificate?.projected,
    interestBps:
      read?.interestBps ?? certificate?.interestBps ?? DEFAULT_INTEREST_BPS,
    yearlyPension: read?.yearlyPension ?? certificate?.yearlyPension,
    maxBuyIn: read?.maxBuyIn ?? certificate?.maxBuyIn,
    homeWithdrawal: read?.homeWithdrawal ?? certificate?.homeWithdrawal,
  });

  const amountText = (value: Minor | null | undefined) =>
    value === null || value === undefined ? "" : toDecimalString(value);

  const choices = $derived(
    accounts.filter((a) => !a.archived || a.id === certificate?.accountId),
  );
  const editing = $derived(certificate !== null);
  const rowErrors = $derived(ROW_FIELDS.flatMap((f) => errors[f]?.[0] ?? []));
  /** No account is chosen: the certificate gets a new one. */
  const naming = $derived(accountId === "");
  const nameErrors = $derived(
    errors.accountName ?? (naming ? errors.accountId : undefined),
  );

  $effect(() => {
    if (!open) return;
    untrack(() => {
      errors = {};
      read = null;
      accountId =
        certificate?.accountId ?? defaultAccountId ?? choices[0]?.id ?? "";
      moreOpen =
        !!certificate &&
        (certificate.homeWithdrawal !== null || certificate.early.length > 0);
      rows = rowsOf(certificate?.early ?? []);
    });
  });

  const rowsOf = (early: ReadCertificate["early"]) =>
    early.map((e) => ({
      key: nextKey++,
      age: String(e.age),
      capital: amountText(e.capital),
      pension: amountText(e.yearlyPension),
    }));

  function fillIn(found: ReadCertificate) {
    errors = {};
    // Ages of a PDF read before do not stay beside the numbers of this one.
    if (found.early.length > 0) rows = rowsOf(found.early);
    else if (read?.early.length) rows = rowsOf(certificate?.early ?? []);
    read = found;
    if (found.early.length > 0 || found.homeWithdrawal !== null) {
      moreOpen = true;
    }
  }

  async function addRow() {
    const key = nextKey++;
    rows.push({ key, age: "", capital: "", pension: "" });
    await tick();
    document.getElementById(`${uid}-age-${key}`)?.focus();
  }

  async function removeRow(index: number) {
    rows.splice(index, 1);
    await tick();
    document.getElementById(`${uid}-add-age`)?.focus();
  }
</script>

<Dialog.Root bind:open>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto">
    <Dialog.Header>
      <Dialog.Title>
        {editing ? "Edit certificate" : "Add certificate"}
      </Dialog.Title>
      <Dialog.Description>
        The numbers are on your pension certificate (Vorsorgeausweis, certificat
        de prévoyance).
      </Dialog.Description>
    </Dialog.Header>
    <CertificateReader onRead={fillIn} />
    <form
      method="POST"
      action="?/saveCertificate"
      class="grid grid-cols-[minmax(0,1fr)] gap-4 [&_[data-slot=native-select-wrapper]]:w-full"
      use:enhance={submitHandler({
        setPending: (v) => (pending = v),
        setErrors: (e) => {
          errors = e;
          if (MORE_FIELDS.some((f) => e[f])) moreOpen = true;
        },
        knownFields: [
          "accountId",
          ...(naming ? ["accountName"] : []),
          "asOf",
          "savings",
          "projected",
          "interest",
          "yearlyPension",
          "maxBuyIn",
          ...MORE_FIELDS,
        ],
        onSuccess: () => (open = false),
        onSuccessData: (data) => {
          toast.success(
            data?.balanceKept
              ? "Saved. The account already had another balance on that day, which stays."
              : "Certificate saved",
          );
        },
      })}
    >
      {#if certificate}
        <input type="hidden" name="id" value={certificate.id} />
      {/if}

      {#if choices.length > 0}
        <FormField
          label="Pension fund"
          for="{uid}-account"
          errors={naming ? undefined : errors.accountId}
          hint="Each fund has its own account."
        >
          <NativeSelect.Root
            id="{uid}-account"
            name="accountId"
            bind:value={accountId}
          >
            {#each choices as a (a.id)}
              <NativeSelect.Option value={a.id}>{a.name}</NativeSelect.Option>
            {/each}
            <NativeSelect.Option value="">
              Another pension fund
            </NativeSelect.Option>
          </NativeSelect.Root>
        </FormField>
      {/if}
      {#if naming}
        <FormField
          label={choices.length > 0 ? "Name of the fund" : "Pension fund"}
          for="{uid}-name"
          errors={nameErrors}
        >
          <Input
            id="{uid}-name"
            name="accountName"
            required
            maxlength={80}
            value={choices.length > 0 ? "" : "Pension fund"}
            aria-invalid={!!nameErrors}
          />
        </FormField>
      {/if}

      <FormField
        label="As of"
        for="{uid}-asof"
        errors={errors.asOf}
        hint="German: Vorsorgeausweis per, gültig ab. French: valable dès le."
      >
        <Input
          id="{uid}-asof"
          name="asOf"
          type="date"
          required
          value={values.asOf ?? ""}
          aria-invalid={!!errors.asOf}
        />
      </FormField>
      <FormField
        label="Savings today"
        for="{uid}-savings"
        errors={errors.savings}
        hint="German: Altersguthaben, Sparguthaben, Austrittsleistung. French: avoir de vieillesse."
      >
        <Input
          id="{uid}-savings"
          name="savings"
          required
          inputmode="decimal"
          class="tabular-nums"
          value={amountText(values.savings)}
          aria-invalid={!!errors.savings}
        />
      </FormField>
      <FormField
        label="Projected savings at 65"
        for="{uid}-projected"
        errors={errors.projected}
        hint="With interest. German: Projiziertes Altersguthaben mit Zins. French: avoir projeté avec intérêts."
      >
        <Input
          id="{uid}-projected"
          name="projected"
          required
          inputmode="decimal"
          class="tabular-nums"
          value={amountText(values.projected)}
          aria-invalid={!!errors.projected}
        />
      </FormField>
      <FormField
        label="Projection interest in %"
        for="{uid}-interest"
        errors={errors.interest}
        hint="German: Projektionszinssatz. French: taux de projection. Not on the certificate? Leave it."
      >
        <Input
          id="{uid}-interest"
          name="interest"
          inputmode="decimal"
          class="tabular-nums"
          value={shareToInput(values.interestBps)}
          aria-invalid={!!errors.interest}
        />
      </FormField>
      <FormField
        label="Yearly pension at 65 (optional)"
        for="{uid}-pension"
        errors={errors.yearlyPension}
        hint="German: Jährliche Altersrente. French: rente de vieillesse annuelle. Leave empty if the fund pays capital only."
      >
        <Input
          id="{uid}-pension"
          name="yearlyPension"
          inputmode="decimal"
          class="tabular-nums"
          value={amountText(values.yearlyPension)}
          aria-invalid={!!errors.yearlyPension}
        />
      </FormField>
      <FormField
        label="Maximum buy-in (optional)"
        for="{uid}-buyin"
        errors={errors.maxBuyIn}
        hint="German: Maximale Einkaufssumme. French: somme de rachat maximale."
      >
        <Input
          id="{uid}-buyin"
          name="maxBuyIn"
          inputmode="decimal"
          class="tabular-nums"
          value={amountText(values.maxBuyIn)}
          aria-invalid={!!errors.maxBuyIn}
        />
      </FormField>

      <Disclosure
        title="More"
        hint="Home withdrawal, retiring earlier (optional)"
        bind:open={moreOpen}
      >
        <div class="grid grid-cols-[minmax(0,1fr)] gap-4">
          <FormField
            label="Withdrawn for a home"
            for="{uid}-home"
            errors={errors.homeWithdrawal}
            hint="Only what is not paid back. German: WEF-Vorbezug. French: versement anticipé EPL."
          >
            <Input
              id="{uid}-home"
              name="homeWithdrawal"
              inputmode="decimal"
              class="tabular-nums"
              value={amountText(values.homeWithdrawal)}
              aria-invalid={!!errors.homeWithdrawal}
            />
          </FormField>

          <fieldset class="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2">
            <legend class="text-sm font-medium">Retiring earlier</legend>
            <p class="text-muted-foreground text-xs">
              One line per age on the certificate. German: Vorzeitige
              Pensionierung. French: retraite anticipée.
            </p>
            {#each rows as row, i (row.key)}
              <div
                class="grid grid-cols-2 items-end gap-2 border-t pt-2 sm:grid-cols-[4rem_minmax(0,1fr)_minmax(0,1fr)_auto] sm:border-0 sm:pt-0"
              >
                <FormField label="Age" for="{uid}-age-{row.key}">
                  <Input
                    id="{uid}-age-{row.key}"
                    name="earlyAge"
                    inputmode="numeric"
                    maxlength={2}
                    bind:value={row.age}
                    aria-invalid={!!errors.earlyAge}
                  />
                </FormField>
                <FormField
                  label="Savings"
                  for="{uid}-capital-{row.key}"
                  class="max-sm:order-1"
                >
                  <Input
                    id="{uid}-capital-{row.key}"
                    name="earlyCapital"
                    inputmode="decimal"
                    class="tabular-nums"
                    bind:value={row.capital}
                    aria-invalid={!!errors.earlyCapital}
                  />
                </FormField>
                <FormField
                  label="Yearly pension"
                  for="{uid}-early-{row.key}"
                  class="max-sm:order-1"
                >
                  <Input
                    id="{uid}-early-{row.key}"
                    name="earlyPension"
                    inputmode="decimal"
                    class="tabular-nums"
                    bind:value={row.pension}
                    aria-invalid={!!errors.earlyPension}
                  />
                </FormField>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  class="justify-self-end max-sm:size-10"
                  aria-label="Remove age {row.age || i + 1}"
                  onclick={() => removeRow(i)}
                >
                  <XIcon />
                </Button>
              </div>
            {/each}
            {#each rowErrors as message (message)}
              <p class="text-destructive text-sm" role="alert">{message}</p>
            {/each}
            {#if rows.length < EARLY_AGES}
              <Button
                id="{uid}-add-age"
                type="button"
                variant="outline"
                size="sm"
                class="w-fit max-sm:h-10"
                onclick={addRow}
              >
                <PlusIcon /> Add an age
              </Button>
            {/if}
          </fieldset>
        </div>
      </Disclosure>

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
          Save
        </Button>
      </Dialog.Footer>
    </form>
  </Dialog.Content>
</Dialog.Root>
