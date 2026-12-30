<script lang="ts">
  import { enhance } from "$app/forms";
  import { untrack } from "svelte";
  import Amount from "$lib/components/Amount.svelte";
  import FormField from "$lib/components/FormField.svelte";
  import { Button } from "$lib/components/ui/button";
  import * as Dialog from "$lib/components/ui/dialog";
  import { Input } from "$lib/components/ui/input";
  import * as NativeSelect from "$lib/components/ui/native-select";
  import { Spinner } from "$lib/components/ui/spinner";
  import { minorToInput } from "$lib/amount-input";
  import type { FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import { HEALTH_CURRENCY, partsOfRefund } from "$lib/health";
  import { minor, parseAmount, type Minor } from "$lib/money";
  import { usePreferences } from "$lib/preferences.svelte";
  import type { HealthCost, HealthPayment, HealthPerson } from "./types";

  let {
    open = $bindable(false),
    cost,
    person,
    payments,
    onCloseAutoFocus,
  }: {
    open?: boolean;
    cost: HealthCost | null;
    person: HealthPerson | undefined;
    payments: HealthPayment[];
    onCloseAutoFocus: (event: Event) => void;
  } = $props();

  const ELSEWHERE = "elsewhere";
  const currency = HEALTH_CURRENCY;
  const uid = $props.id();
  const prefs = usePreferences();
  let pending = $state(false);
  let errors = $state<NonNullable<FormErrors>>({});
  let franchisePart = $state("");
  let coPayment = $state("");
  let notCovered = $state("");
  let refundFrom = $state("");
  /** Typed by hand: then a chosen payment leaves the parts alone. */
  let edited = $state(false);

  const text = (value: Minor) =>
    value === 0 ? "" : minorToInput(value, currency);

  $effect(() => {
    if (!open || !cost) return;
    const current = cost;
    untrack(() => {
      errors = {};
      edited = !current.estimated;
      franchisePart = text(current.franchisePart);
      coPayment = text(current.coPayment);
      notCovered = text(current.notCovered);
      refundFrom =
        current.refundTransactionId ?? (current.refunded ? ELSEWHERE : "");
    });
  });

  const counts = $derived(cost?.coverage === "basic");

  function read(value: string): number | null {
    if (value.trim() === "") return 0;
    try {
      return parseAmount(value);
    } catch {
      return null;
    }
  }

  /** What the insurer pays by the fields as they are; null while one of them is no amount. */
  const refund = $derived.by(() => {
    if (!cost) return null;
    const parts = [
      counts ? read(franchisePart) : 0,
      counts ? read(coPayment) : 0,
      read(notCovered),
    ];
    if (parts.some((p) => p === null)) return null;
    return minor(cost.amount - parts.reduce<number>((sum, p) => sum + p!, 0));
  });
  const refundable = $derived(cost?.payer === "me" && (refund ?? 0) > 0);

  /** What is left of a payment for this cost, which may be linked to it already. */
  function available(payment: HealthPayment): Minor {
    return minor(
      payment.left +
        (cost?.refundTransactionId === payment.id ? (cost.refund ?? 0) : 0),
    );
  }

  const usable = $derived(
    payments.filter((p) => p.left > 0 || p.id === cost?.refundTransactionId),
  );
  const likely = $derived(usable.filter((p) => p.likely));
  const others = $derived(usable.filter((p) => !p.likely));
  const chosen = $derived(payments.find((p) => p.id === refundFrom));
  const rest = $derived(
    chosen && refund !== null ? minor(available(chosen) - refund) : minor(0),
  );

  function paymentLabel(payment: HealthPayment) {
    const left = available(payment);
    return [
      prefs.date(payment.date),
      payment.name ?? "Unknown sender",
      left === payment.amount
        ? prefs.amount(payment.amount, currency)
        : `${prefs.amount(left, currency)} left`,
    ].join(" · ");
  }

  function paymentChosen() {
    if (!cost || !person || !chosen || edited) return;
    const paid = available(chosen);
    // More than the cost: it covers other bills too, so it says nothing about this one.
    if (paid <= 0 || paid > cost.amount) return;
    const parts = partsOfRefund(cost, paid, {
      franchise: person.franchise.limit - person.franchise.used,
      coPayment: person.coPayment.limit - person.coPayment.used,
    });
    franchisePart = text(parts.franchisePart);
    coPayment = text(parts.coPayment);
    notCovered = text(parts.notCovered);
  }
</script>

{#snippet option(payment: HealthPayment)}
  <NativeSelect.Option value={payment.id}>
    {paymentLabel(payment)}
  </NativeSelect.Option>
{/snippet}

<Dialog.Root bind:open>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto" {onCloseAutoFocus}>
    <Dialog.Header>
      <Dialog.Title>Insurer's statement</Dialog.Title>
      <Dialog.Description>
        {#if cost}
          {cost.provider}, <Amount value={cost.amount} {currency} />.
          {cost.estimated
            ? "The amounts are an estimate. Replace them with the ones on the statement."
            : ""}
        {/if}
      </Dialog.Description>
    </Dialog.Header>
    {#if cost}
      <form
        method="POST"
        action="?/setStatement"
        class="grid gap-4 [&_[data-slot=native-select-wrapper]]:w-full"
        use:enhance={submitHandler({
          setPending: (v) => (pending = v),
          setErrors: (e) => (errors = e),
          knownFields: [
            "franchisePart",
            "coPayment",
            "notCovered",
            ...(refundable ? ["refundTransactionId"] : []),
          ],
          successMessage: "Saved",
          onSuccess: () => (open = false),
        })}
      >
        <input type="hidden" name="id" value={cost.id} />
        {#if counts}
          <div class="grid gap-4 sm:grid-cols-2">
            <FormField
              label="Franchise"
              for="{uid}-franchise"
              errors={errors.franchisePart}
            >
              <Input
                id="{uid}-franchise"
                name="franchisePart"
                inputmode="decimal"
                autocomplete="off"
                class="tabular-nums"
                placeholder="0.00"
                bind:value={franchisePart}
                oninput={() => (edited = true)}
                aria-invalid={!!errors.franchisePart}
              />
            </FormField>
            <FormField
              label="Co-payment"
              for="{uid}-copayment"
              errors={errors.coPayment}
              hint="“Selbstbehalt”, usually 10%."
            >
              <Input
                id="{uid}-copayment"
                name="coPayment"
                inputmode="decimal"
                autocomplete="off"
                class="tabular-nums"
                placeholder="0.00"
                bind:value={coPayment}
                oninput={() => (edited = true)}
                aria-invalid={!!errors.coPayment}
              />
            </FormField>
          </div>
        {/if}
        <FormField
          label="Not covered"
          for="{uid}-notcovered"
          errors={errors.notCovered ??
            (counts ? undefined : errors.franchisePart)}
          hint={counts
            ? "What you pay on top, for example the daily hospital contribution."
            : undefined}
        >
          <Input
            id="{uid}-notcovered"
            name="notCovered"
            inputmode="decimal"
            autocomplete="off"
            class="tabular-nums"
            placeholder="0.00"
            bind:value={notCovered}
            oninput={() => (edited = true)}
            aria-invalid={!!errors.notCovered}
          />
        </FormField>
        <p class="text-sm" aria-live="polite">
          {#if refund === null}
            <span class="text-muted-foreground">Enter amounts like 12.50.</span>
          {:else if refund < 0}
            <span class="text-destructive">
              Together this is more than the cost.
            </span>
          {:else}
            {cost.payer === "me" ? "You get back" : "The insurer pays"}
            <Amount value={refund} {currency} class="font-semibold" />
          {/if}
        </p>
        {#if refundable}
          <FormField
            label="Refund"
            for="{uid}-refund"
            errors={errors.refundTransactionId}
          >
            <NativeSelect.Root
              id="{uid}-refund"
              class="w-full"
              bind:value={refundFrom}
              onchange={paymentChosen}
            >
              <NativeSelect.Option value="">Not there yet</NativeSelect.Option>
              <NativeSelect.Option value={ELSEWHERE}>
                Received on an account that is not in Kept
              </NativeSelect.Option>
              {#if likely.length > 0}
                <NativeSelect.OptGroup label="From your insurer">
                  {#each likely as payment (payment.id)}
                    {@render option(payment)}
                  {/each}
                </NativeSelect.OptGroup>
              {/if}
              {#if others.length > 0}
                <NativeSelect.OptGroup label="Money received">
                  {#each others as payment (payment.id)}
                    {@render option(payment)}
                  {/each}
                </NativeSelect.OptGroup>
              {/if}
            </NativeSelect.Root>
            {#if rest > 0}
              <p class="text-muted-foreground text-xs">
                <Amount value={rest} {currency} /> of this payment is left for other
                bills.
              </p>
            {:else if rest < 0}
              <p class="text-xs text-amber-700 dark:text-amber-400">
                This payment is <Amount value={minor(-rest)} {currency} /> short.
                Check the amounts.
              </p>
            {/if}
          </FormField>
          {#if refundFrom === ELSEWHERE}
            <input type="hidden" name="refunded" value="on" />
          {:else}
            <input
              type="hidden"
              name="refundTransactionId"
              value={refundFrom}
            />
          {/if}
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
            Save
          </Button>
        </Dialog.Footer>
      </form>
    {/if}
  </Dialog.Content>
</Dialog.Root>
