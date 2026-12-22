<script lang="ts">
  import { untrack } from "svelte";
  import { toast } from "svelte-sonner";
  import * as Card from "$lib/components/ui/card/index.js";
  import Disclosure from "$lib/components/app/disclosure.svelte";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import type { testConnection } from "$lib/server/integrations/paperless/connection";
  import type { WorkflowRecipe } from "$lib/server/integrations/paperless/setup";
  import type { syncConnection } from "$lib/server/integrations/paperless/sync";
  import ConnectionCard from "./connection-card.svelte";
  import ReportCard from "./report-card.svelte";
  import MappingCard from "./mapping-card.svelte";
  import SourceCard from "./source-card.svelte";
  import SyncCard from "./sync-card.svelte";
  import WebhookCard from "./webhook-card.svelte";
  import type { PageProps } from "./$types";

  let { data, form }: PageProps = $props();

  // Results arrive once through `form` and are replaced by the next action,
  // so the ones that must stay visible are kept here.
  let secret = $state<{
    value: string;
    from: "save" | "rotateSecret";
    recipe: WorkflowRecipe | null;
  } | null>(null);
  let testResult = $state<Awaited<ReturnType<typeof testConnection>> | null>(
    null,
  );
  let testError = $state<string | null>(null);
  let syncResult = $state<Awaited<ReturnType<typeof syncConnection>> | null>(
    null,
  );

  $effect(() => {
    if (!form) return;
    if (form.action === "save" || form.action === "rotateSecret") {
      if ("webhookSecret" in form && form.webhookSecret) {
        if (form.action === "save") connectionFirst = true;
        secret = {
          value: form.webhookSecret,
          from: form.action,
          recipe: form.recipe ?? null,
        };
      }
      if (form.action === "save" && "test" in form && form.test) {
        if ("result" in form.test) {
          testResult = form.test.result;
          testError = null;
        } else {
          testResult = null;
          testError = form.test.error;
        }
      }
    } else if (form.action === "test" && "result" in form) {
      testResult = form.result as typeof testResult;
      testError = null;
    } else if (form.action === "syncNow" && "result" in form) {
      syncResult = form.result as typeof syncResult;
      testResult = null;
      testError = null;
    } else if (form.action === "uploadReport" && "upload" in form) {
      if (form.alreadyUploaded) toast.info("Already sent");
      else if (form.upload?.status === "success")
        toast.success("Sent to Paperless");
      else if (form.upload?.status === "pending") toast.info("Upload queued");
      else
        toast.error(
          "Paperless did not accept the report. See Report uploads under Sync.",
        );
    } else if (form.action === "disconnect") {
      secret = null;
      testResult = null;
      testError = null;
      syncResult = null;
      connectionFirst = false;
    }
  });

  const recipe = $derived(secret?.recipe ?? data.recipe);

  // Decided on arrival and on first connect only, so that a card never moves
  // away from under the pointer after a test or a sync.
  let connectionFirst = $state(
    untrack(
      () => !!data.lastSync?.message || !!data.connection?.tokenUnreadable,
    ),
  );
  const syncShown = $derived(
    !!data.connection?.billSource ||
      data.uploads.length > 0 ||
      !!data.lastSync?.at,
  );

  const setupSteps = [
    "In Paperless, create a dedicated user and an API token under My Profile. Give it view, change and add on documents, plus view on tags, saved views, custom fields and tasks.",
    "Enter the address and token above and connect. Turn on self-signed certificates only if Paperless needs it.",
    "Copy the webhook secret that is shown once after connecting.",
    "Choose where bills come from: a tag or a saved view.",
    "Optionally map custom fields so Paperless shows the amount, due date, reference and status.",
    "Optionally create the Paperless workflow from the recipe, for instant import.",
    "Press Sync now.",
  ];
</script>

<svelte:head>
  <title>Paperless-ngx · Kept</title>
</svelte:head>

<PageHeader
  title="Paperless-ngx"
  description="Optional: import bills from Paperless and link them to their documents. Kept works fully without it."
  class="mb-6"
/>

<div class="grid grid-cols-[minmax(0,1fr)] gap-4">
  {#if data.connection}
    {#if syncShown}
      <SyncCard
        connection={data.connection}
        lastSync={data.lastSync}
        documents={data.recentDocuments}
        uploads={data.uploads}
        {syncResult}
        onresult={(r) => (syncResult = r)}
      />
    {/if}
    {#if data.lookups}
      <SourceCard connection={data.connection} lookups={data.lookups} />
      <MappingCard
        connection={data.connection}
        lookups={data.lookups}
        billStatuses={data.billStatuses}
      />
    {/if}
    {#if data.webhookUrl && recipe}
      <WebhookCard
        webhookUrl={data.webhookUrl}
        {recipe}
        secret={secret?.from === "rotateSecret" ? secret.value : null}
        ondismisssecret={() => (secret = null)}
      />
    {/if}
    <ReportCard accounts={data.accounts} />
  {/if}

  <div class={["min-w-0", connectionFirst && "order-first"]}>
    <ConnectionCard
      {data}
      secret={secret?.from === "save" ? secret.value : null}
      {testResult}
      {testError}
      ondismisssecret={() => (secret = null)}
    />
  </div>

  {#if !data.connection}
    <Card.Root>
      <Card.Content>
        <Disclosure title="How to set it up">
          <div class="grid gap-3 text-sm">
            <ol class="grid list-decimal grid-cols-[minmax(0,1fr)] gap-2 ps-5">
              {#each setupSteps as step (step)}
                <li class="ps-1">{step}</li>
              {/each}
            </ol>
            <p class="text-muted-foreground text-xs">
              Needs Paperless-ngx {data.minVersion} or newer; 2.18 or newer is recommended.
              {data.notes.privateHosts}
            </p>
          </div>
        </Disclosure>
      </Card.Content>
    </Card.Root>
  {/if}
</div>
