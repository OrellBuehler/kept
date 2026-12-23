<script lang="ts">
  import { enhance } from "$app/forms";
  import PlusIcon from "@lucide/svelte/icons/plus";
  import FormAlert from "$lib/components/app/form-alert.svelte";
  import FormField from "$lib/components/FormField.svelte";
  import { Button } from "$lib/components/ui/button";
  import * as Dialog from "$lib/components/ui/dialog";
  import { Input } from "$lib/components/ui/input";
  import { Spinner } from "$lib/components/ui/spinner";
  import { minorToSignedInput } from "$lib/amount-input";
  import { formError, type FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import { todayIso } from "$lib/format";
  import type { CreditLine } from "$lib/server/tax/tax";

  let {
    open = $bindable(false),
    line = null,
    currency,
  }: {
    open?: boolean;
    /** The line to edit; null adds new ones. */
    line?: CreditLine | null;
    currency: string;
  } = $props();

  const uid = $props.id();
  let pending = $state(false);
  let errors = $state<NonNullable<FormErrors>>({});
  let formKey = $state(0);
  // Kept from one added line to the next: a statement is copied in order.
  let date = $state(todayIso());

  $effect(() => {
    if (!open) return;
    errors = {};
    date = line?.date ?? todayIso();
  });
</script>

<Dialog.Root bind:open>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto">
    <Dialog.Header class="pe-6">
      <Dialog.Title>
        {line ? "Edit statement line" : "Add a statement line"}
      </Dialog.Title>
      <Dialog.Description>
        Copy one line from the tax office's account statement. Use a minus sign
        for money they paid back to you.
      </Dialog.Description>
    </Dialog.Header>
    {#key `${formKey}:${line?.id ?? ""}`}
      <form
        method="POST"
        action={line ? "?/updateCredit" : "?/addCredit"}
        class="grid grid-cols-[minmax(0,1fr)] gap-4"
        use:enhance={submitHandler({
          setPending: (v) => (pending = v),
          setErrors: (e) => (errors = e),
          knownFields: ["bookingDate", "amount", "reference", "description"],
          successMessage: line
            ? "Statement line saved"
            : "Statement line added",
          onSuccess: () => {
            if (line) open = false;
            else formKey++;
          },
        })}
      >
        <FormAlert message={formError(errors)} />
        {#if line}
          <input type="hidden" name="creditId" value={line.id} />
        {/if}
        <div class="grid gap-4 sm:grid-cols-2">
          <FormField label="Date" for="{uid}-date" errors={errors.bookingDate}>
            <Input
              id="{uid}-date"
              name="bookingDate"
              type="date"
              required
              bind:value={date}
              aria-invalid={!!errors.bookingDate}
            />
          </FormField>
          <FormField label="Amount" for="{uid}-amount" errors={errors.amount}>
            <Input
              id="{uid}-amount"
              name="amount"
              inputmode="decimal"
              required
              class="text-end tabular-nums"
              placeholder="0.00"
              value={line ? minorToSignedInput(line.amount, currency) : ""}
              aria-invalid={!!errors.amount}
            />
          </FormField>
        </div>
        <FormField
          label="Reference (optional)"
          for="{uid}-ref"
          errors={errors.reference}
        >
          <Input
            id="{uid}-ref"
            name="reference"
            maxlength={35}
            class="font-mono"
            value={line?.reference ?? ""}
            aria-invalid={!!errors.reference}
          />
        </FormField>
        <FormField
          label="Description (optional)"
          for="{uid}-desc"
          errors={errors.description}
        >
          <Input
            id="{uid}-desc"
            name="description"
            maxlength={500}
            value={line?.description ?? ""}
            aria-invalid={!!errors.description}
          />
        </FormField>
        <div class="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
          <Button
            type="button"
            variant="outline"
            disabled={pending}
            onclick={() => (open = false)}
          >
            {line ? "Cancel" : "Done"}
          </Button>
          <Button type="submit" disabled={pending}>
            {#if pending}<Spinner />{:else if !line}<PlusIcon />{/if}
            {line ? "Save" : "Add line"}
          </Button>
        </div>
      </form>
    {/key}
  </Dialog.Content>
</Dialog.Root>
