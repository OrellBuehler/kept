<script lang="ts">
  import { enhance } from "$app/forms";
  import { toast } from "svelte-sonner";
  import RefreshCwIcon from "@lucide/svelte/icons/refresh-cw";
  import * as Card from "$lib/components/ui/card/index.js";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { Spinner } from "$lib/components/ui/spinner/index.js";
  import { Switch } from "$lib/components/ui/switch/index.js";
  import Disclosure from "$lib/components/app/disclosure.svelte";
  import FormAlert from "$lib/components/app/form-alert.svelte";
  import LocalTime from "$lib/components/app/local-time.svelte";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import { formError, type FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import type { refreshPrices } from "$lib/server/investments";
  import type { PageProps } from "./$types";

  let { data }: PageProps = $props();

  let savePending = $state(false);
  let saveErrors = $state<NonNullable<FormErrors>>({});
  let refreshPending = $state(false);
  let refreshErrors = $state<NonNullable<FormErrors>>({});

  type RefreshResult = Awaited<ReturnType<typeof refreshPrices>>;

  function summary(r: RefreshResult) {
    const parts = [
      `${r.securities} ${r.securities === 1 ? "security" : "securities"}`,
      `${r.fxPairs} currency ${r.fxPairs === 1 ? "pair" : "pairs"}`,
    ];
    return `Updated ${parts.join(" and ")} (${r.prices} prices, ${r.fxRates} rates).`;
  }
</script>

<svelte:head>
  <title>Market data · Kept</title>
</svelte:head>

<PageHeader
  title="Market data"
  description="Daily prices for your securities. Without it you enter them by hand."
  class="mb-6"
/>

<Card.Root>
  <Card.Content class="grid gap-4">
    <form
      method="POST"
      action="?/save"
      class="grid gap-3"
      use:enhance={submitHandler({
        setPending: (v) => (savePending = v),
        setErrors: (e) => (saveErrors = e),
        successMessage: "Market data settings saved.",
      })}
    >
      <FormAlert message={formError(saveErrors)} />
      <div class="flex min-h-10 items-center gap-3">
        <Switch id="enabled" name="enabled" checked={data.settings.enabled} />
        <Label for="enabled">Fetch prices from Yahoo Finance</Label>
      </div>
      {#if !data.providerAvailable}
        <p class="text-muted-foreground text-sm">
          No market data provider is available in this installation.
        </p>
      {/if}
      <Disclosure title="What is sent to Yahoo Finance">
        <div class="text-muted-foreground grid gap-2 text-sm">
          <ul class="list-disc ps-5">
            <li>
              The ticker symbols of your securities (for example
              <span class="font-mono">VWRL.SW</span>) and currency pairs (for
              example <span class="font-mono">USDCHF=X</span>), with a date
              range.
            </li>
            <li>
              The text you type when you look up a security by ISIN or name.
            </li>
            <li>Your server's IP address, as with any web request.</li>
          </ul>
          <p>
            Quantities, amounts, trades, account names, payments and balances
            are never sent. Prices are fetched about every six hours.
          </p>
        </div>
      </Disclosure>
      <Button type="submit" class="justify-self-start" disabled={savePending}>
        {#if savePending}<Spinner />Saving…{:else}Save changes{/if}
      </Button>
    </form>

    {#if data.settings.enabled || data.settings.lastRunAt !== null}
      <div class="flex flex-wrap items-center gap-3 border-t pt-4 text-sm">
        <div class="min-w-0 flex-1">
          <p>
            <span class="text-muted-foreground">Last update:</span>
            {#if data.settings.lastRunAt !== null}
              <LocalTime ms={data.settings.lastRunAt} />
            {:else}
              never
            {/if}
          </p>
          {#if data.settings.lastError}
            <p class="text-destructive break-words">
              {data.settings.lastError}
            </p>
          {/if}
        </div>
        {#if data.settings.enabled}
          <form
            method="POST"
            action="?/refresh"
            class="grid gap-2"
            use:enhance={(input) => {
              const handle = submitHandler({
                setPending: (v) => (refreshPending = v),
                setErrors: (e) => (refreshErrors = e),
              })(input);
              return async (args) => {
                if (args.result.type === "success") {
                  const r = args.result.data?.result as RefreshResult;
                  if (r.errors.length > 0) {
                    toast.warning(
                      `${summary(r)} ${r.errors.length} ${r.errors.length === 1 ? "request" : "requests"} failed, see the message on this page.`,
                    );
                  } else {
                    toast.success(summary(r));
                  }
                }
                const callback = await handle;
                await callback?.(args);
              };
            }}
          >
            <Button
              type="submit"
              variant="outline"
              disabled={refreshPending || !data.providerAvailable}
            >
              {#if refreshPending}
                <Spinner />Updating…
              {:else}
                <RefreshCwIcon />Update now
              {/if}
            </Button>
          </form>
        {/if}
        {#if formError(refreshErrors)}
          <div class="w-full">
            <FormAlert message={formError(refreshErrors)} />
          </div>
        {/if}
      </div>
    {/if}
  </Card.Content>
</Card.Root>
