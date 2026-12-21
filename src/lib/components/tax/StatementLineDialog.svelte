<script lang="ts">
  import { enhance } from "$app/forms";
  import PlusIcon from "@lucide/svelte/icons/plus";
  import FormAlert from "$lib/components/app/form-alert.svelte";
  import FormField from "$lib/components/FormField.svelte";
  import { Button } from "$lib/components/ui/button";
  import * as Dialog from "$lib/components/ui/dialog";
  import { Input } from "$lib/components/ui/input";
  import { Spinner } from "$lib/components/ui/spinner";
  import { formError, type FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import { todayIso } from "$lib/format";

  let { open = $bindable(false) }: { open?: boolean } = $props();

  const uid = $props.id();
  let pending = $state(false);
  let errors = $state<NonNullable<FormErrors>>({});
  let formKey = $state(0);

  $effect(() => {
    if (open) errors = {};
  });
</script>

<Dialog.Root bind:open>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto">
    <Dialog.Header class="pe-6">
      <Dialog.Title>Add a statement line</Dialog.Title>
      <Dialog.Description>
        Copy one line from the tax office's account statement. Use a minus sign
        for money they paid back to you.
      </Dialog.Description>
    </Dialog.Header>
    {#key formKey}
      <form
        method="POST"
        action="?/addCredit"
        class="grid grid-cols-[minmax(0,1fr)] gap-4"
        use:enhance={submitHandler({
          setPending: (v) => (pending = v),
          setErrors: (e) => (errors = e),
          knownFields: ["bookingDate", "amount", "reference", "description"],
          successMessage: "Statement line added",
          onSuccess: () => formKey++,
        })}
      >
        <FormAlert message={formError(errors)} />
        <div class="grid gap-4 sm:grid-cols-2">
          <FormField label="Date" for="{uid}-date" errors={errors.bookingDate}>
            <Input
              id="{uid}-date"
              name="bookingDate"
              type="date"
              required
              value={todayIso()}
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
            Done
          </Button>
          <Button type="submit" disabled={pending}>
            {#if pending}<Spinner />{:else}<PlusIcon />{/if}
            Add line
          </Button>
        </div>
      </form>
    {/key}
  </Dialog.Content>
</Dialog.Root>
