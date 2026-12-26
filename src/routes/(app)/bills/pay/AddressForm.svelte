<script lang="ts">
  import { tick } from "svelte";
  import { enhance } from "$app/forms";
  import type { SubmitFunction } from "$app/forms";
  import FormField from "$lib/components/FormField.svelte";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { Spinner } from "$lib/components/ui/spinner";
  import type { FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import type { PayableBill } from "$lib/server/payment-files/payment-files";

  let {
    bill,
    id,
    onSaved,
    onCancel,
  }: {
    bill: PayableBill;
    id: string;
    /** Called once the page shows the saved address. */
    onSaved: () => void;
    onCancel: () => void;
  } = $props();

  // The form keeps the IBAN it was opened for, also when the page reloads its data.
  // svelte-ignore state_referenced_locally
  const iban = bill.creditorIban ?? "";
  let pending = $state(false);
  let errors = $state<NonNullable<FormErrors>>({});

  const save: SubmitFunction = (input) => {
    const handle = submitHandler({
      setPending: (v) => (pending = v),
      setErrors: (e) => (errors = e),
      knownFields: [
        "creditorStreet",
        "creditorHouseNumber",
        "creditorPostalCode",
        "creditorTown",
        "creditorCountry",
      ],
      successMessage: "Address saved",
    })(input);
    return async (options) => {
      if (typeof handle !== "function") return;
      await handle(options);
      if (options.result.type === "success") {
        await tick();
        onSaved();
      }
    };
  };

  function focusFirst(node: HTMLFormElement) {
    node.querySelector<HTMLInputElement>("input:not([type=hidden])")?.focus();
  }
</script>

<form
  {id}
  method="POST"
  action="?/saveAddress"
  class="grid gap-3"
  aria-label="Address of {bill.creditorName ?? 'the sender'}"
  {@attach focusFirst}
  use:enhance={save}
>
  <input type="hidden" name="billId" value={bill.id} />
  <input type="hidden" name="creditorIban" value={iban} />
  <div class="grid grid-cols-[minmax(0,1fr)_6rem] gap-3">
    <FormField label="Street" for="{id}-street" errors={errors.creditorStreet}>
      <Input
        id="{id}-street"
        name="creditorStreet"
        maxlength={70}
        autocomplete="off"
        value={bill.creditorStreet ?? ""}
        aria-invalid={!!errors.creditorStreet}
      />
    </FormField>
    <FormField
      label="No."
      for="{id}-number"
      errors={errors.creditorHouseNumber}
    >
      <Input
        id="{id}-number"
        name="creditorHouseNumber"
        maxlength={16}
        autocomplete="off"
        value={bill.creditorHouseNumber ?? ""}
        aria-invalid={!!errors.creditorHouseNumber}
      />
    </FormField>
  </div>
  <div class="grid grid-cols-[7rem_minmax(0,1fr)] gap-3">
    <FormField
      label="Postal code"
      for="{id}-postal"
      errors={errors.creditorPostalCode}
    >
      <Input
        id="{id}-postal"
        name="creditorPostalCode"
        maxlength={16}
        autocomplete="off"
        value={bill.creditorPostalCode ?? ""}
        aria-invalid={!!errors.creditorPostalCode}
      />
    </FormField>
    <FormField label="Town" for="{id}-town" errors={errors.creditorTown}>
      <Input
        id="{id}-town"
        name="creditorTown"
        required
        maxlength={35}
        autocomplete="off"
        value={bill.creditorTown ?? ""}
        aria-invalid={!!errors.creditorTown}
      />
    </FormField>
  </div>
  <FormField
    label="Country"
    for="{id}-country"
    errors={errors.creditorCountry}
    hint="Two letters, such as CH or DE."
  >
    <Input
      id="{id}-country"
      name="creditorCountry"
      required
      minlength={2}
      maxlength={2}
      autocapitalize="characters"
      autocomplete="off"
      class="w-20 uppercase"
      value={bill.creditorCountry ?? (iban.slice(0, 2) || "CH")}
      aria-invalid={!!errors.creditorCountry}
    />
  </FormField>
  {#if errors.form?.length}
    <p class="text-destructive text-sm" role="alert">{errors.form.join(" ")}</p>
  {/if}
  <div class="flex gap-2">
    <Button type="submit" disabled={pending}>
      {#if pending}<Spinner />{/if}
      Save address
    </Button>
    <Button type="button" variant="ghost" disabled={pending} onclick={onCancel}>
      Cancel
    </Button>
  </div>
</form>
