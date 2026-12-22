<script lang="ts">
  import { enhance } from "$app/forms";
  import { refreshAll } from "$app/navigation";
  import { toast } from "svelte-sonner";
  import * as Card from "$lib/components/ui/card/index.js";
  import * as Field from "$lib/components/ui/field/index.js";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { NativeSelect } from "$lib/components/ui/native-select/index.js";
  import { Spinner } from "$lib/components/ui/spinner/index.js";
  import { Switch } from "$lib/components/ui/switch/index.js";
  import Disclosure from "$lib/components/app/disclosure.svelte";
  import FormAlert from "$lib/components/app/form-alert.svelte";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import { COMMON_CURRENCIES } from "$lib/account-types";
  import { fieldErrors, formError, hasError } from "$lib/form-errors";
  import { formatAmount, minor } from "$lib/money";
  import { formatDate } from "$lib/format";
  import {
    DEFAULT_PREFERENCES,
    LOCALES,
    PAGE_SIZES,
    type IbanDisplay,
  } from "$lib/preferences";
  import type { PageProps } from "./$types";

  let { data, form }: PageProps = $props();

  let pending = $state(false);
  // svelte-ignore state_referenced_locally
  let moreOpen = $state(hasError(form?.errors, "pageSize"));
  $effect(() => {
    if (hasError(form?.errors, "pageSize")) moreOpen = true;
  });

  const moreHint = $derived.by(() => {
    const changed = [];
    if (data.preferences.pageSize !== DEFAULT_PREFERENCES.pageSize) {
      changed.push(`${data.preferences.pageSize} payments per page`);
    }
    if (data.preferences.investmentCashLiquid) {
      changed.push("investment cash counts as available");
    }
    return changed.length
      ? `Changed: ${changed.join(", ")}`
      : "Payments per page, what counts as available money";
  });

  // Local draft of the form; re-seeded when the saved preferences change.
  let blurAmounts = $derived(data.preferences.blurAmounts);
  let locale = $derived<string>(data.preferences.locale);
  let investmentCashLiquid = $derived(data.preferences.investmentCashLiquid);

  const IBAN_LABELS: Record<IbanDisplay, string> = {
    full: "Show in full",
    masked: "Show only the start and the last 4 characters",
    hidden: "Never show",
  };

  const LOCALE_LABELS: Record<(typeof LOCALES)[number], string> = {
    "en-GB": "English (UK)",
    "de-CH": "Deutsch (Schweiz)",
    "de-DE": "Deutsch (Deutschland)",
    "fr-CH": "Français (Suisse)",
    "en-US": "English (US)",
  };

  const sample = $derived(
    `${formatAmount(minor(123450), "CHF", locale)} · ${formatDate("2024-03-31", locale)}`,
  );
</script>

<svelte:head>
  <title>Preferences · Kept</title>
</svelte:head>

<PageHeader title="Preferences" class="mb-6" />

<form
  method="POST"
  action="?/save"
  use:enhance={() => {
    pending = true;
    return async ({ result, update }) => {
      await update({ reset: false, navigate: false });
      pending = false;
      if (result.type === "success") {
        await refreshAll();
        toast.success("Preferences saved.");
      } else if (result.type === "error") {
        toast.error("Something went wrong. Please try again.");
      }
    };
  }}
>
  <Card.Root>
    <Card.Content>
      <Field.Group>
        <FormAlert message={formError(form?.errors)} />

        <Field.Field>
          <Label for="locale">Number and date format</Label>
          <NativeSelect id="locale" name="locale" bind:value={locale}>
            {#each LOCALES as l (l)}
              <option value={l}>{LOCALE_LABELS[l]}</option>
            {/each}
          </NativeSelect>
          <Field.Description>Example: {sample}</Field.Description>
          <Field.Error errors={fieldErrors(form?.errors, "locale")} />
        </Field.Field>

        <Field.Field>
          <Label for="defaultCurrency">Default currency</Label>
          <NativeSelect
            id="defaultCurrency"
            name="defaultCurrency"
            value={data.preferences.defaultCurrency}
          >
            {#each COMMON_CURRENCIES as c (c)}
              <option value={c}>{c}</option>
            {/each}
          </NativeSelect>
          <Field.Error errors={fieldErrors(form?.errors, "defaultCurrency")} />
        </Field.Field>

        <Field.Field>
          <Label for="ibanDisplay">IBANs on screen</Label>
          <NativeSelect
            id="ibanDisplay"
            name="ibanDisplay"
            value={data.preferences.ibanDisplay}
          >
            {#each Object.entries(IBAN_LABELS) as [value, label] (value)}
              <option {value}>{label}</option>
            {/each}
          </NativeSelect>
          <Field.Error errors={fieldErrors(form?.errors, "ibanDisplay")} />
        </Field.Field>

        <Field.Field orientation="horizontal">
          <Field.Content>
            <Field.Label for="blurAmounts">Blur amounts</Field.Label>
            <Field.Description>
              Point at an amount to read it. The eye button at the top does the
              same.
            </Field.Description>
          </Field.Content>
          <Switch
            id="blurAmounts"
            name="blurAmounts"
            bind:checked={blurAmounts}
          />
        </Field.Field>

        <Disclosure
          title="More options"
          hint={moreHint}
          bind:open={moreOpen}
          class="border-t pt-2"
        >
          <Field.Group>
            <Field.Field>
              <Label for="pageSize">Payments per page</Label>
              <NativeSelect
                id="pageSize"
                name="pageSize"
                value={String(data.preferences.pageSize)}
              >
                {#each PAGE_SIZES as n (n)}
                  <option value={String(n)}>{n}</option>
                {/each}
              </NativeSelect>
              <Field.Error errors={fieldErrors(form?.errors, "pageSize")} />
            </Field.Field>
            <Field.Field orientation="horizontal">
              <Field.Content>
                <Field.Label for="investmentCashLiquid">
                  Count cash in investment accounts as available
                </Field.Label>
                <Field.Description>
                  Securities, pension and pillar 3a never count.
                </Field.Description>
              </Field.Content>
              <Switch
                id="investmentCashLiquid"
                name="investmentCashLiquid"
                bind:checked={investmentCashLiquid}
              />
            </Field.Field>
          </Field.Group>
        </Disclosure>

        <Button type="submit" disabled={pending} class="self-start">
          {#if pending}<Spinner />Saving…{:else}Save changes{/if}
        </Button>
      </Field.Group>
    </Card.Content>
  </Card.Root>
</form>
