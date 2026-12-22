<script lang="ts">
  import { enhance } from "$app/forms";
  import { resolve } from "$app/paths";
  import RefreshCwIcon from "@lucide/svelte/icons/refresh-cw";
  import ExternalLinkIcon from "@lucide/svelte/icons/external-link";
  import * as Card from "$lib/components/ui/card/index.js";
  import * as Table from "$lib/components/ui/table/index.js";
  import { Badge } from "$lib/components/ui/badge/index.js";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Spinner } from "$lib/components/ui/spinner/index.js";
  import Disclosure from "$lib/components/app/disclosure.svelte";
  import FormAlert from "$lib/components/app/form-alert.svelte";
  import LocalTime from "$lib/components/app/local-time.svelte";
  import { cn } from "$lib/utils";
  import { formError, type FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import type { syncConnection } from "$lib/server/integrations/paperless/sync";
  import type { PageData } from "./$types";

  type Connection = NonNullable<PageData["connection"]>;

  let {
    connection,
    lastSync,
    documents,
    uploads,
    syncResult,
    onresult,
  }: {
    onresult: (result: NonNullable<typeof syncResult>) => void;
    connection: Connection;
    lastSync: PageData["lastSync"];
    documents: PageData["recentDocuments"];
    uploads: PageData["uploads"];
    syncResult: Awaited<ReturnType<typeof syncConnection>> | null;
  } = $props();

  let pending = $state(false);
  let errors = $state<NonNullable<FormErrors>>({});

  const failedDocuments = $derived(
    documents.filter((d) => d.status === "failed").length,
  );
  const failedUploads = $derived(
    uploads.filter((u) => u.status === "failed").length,
  );
  // Opened by a failure, otherwise left as the user had it.
  // svelte-ignore state_referenced_locally
  let documentsOpen = $state(failedDocuments > 0);
  // svelte-ignore state_referenced_locally
  let uploadsOpen = $state(failedUploads > 0);
  $effect(() => {
    if (failedDocuments > 0) documentsOpen = true;
  });
  $effect(() => {
    if (failedUploads > 0) uploadsOpen = true;
  });
  const foldTitle = (label: string, total: number, failed: number) =>
    `${label} (${total}${failed > 0 ? `, ${failed} failed` : ""})`;

  const counts = $derived(
    syncResult
      ? (
          [
            ["Imported", syncResult.imported],
            ["Updated", syncResult.updated],
            ["Unchanged", syncResult.unchanged],
            ["Skipped", syncResult.skipped],
            ["Failed", syncResult.failed],
            ["Removed", syncResult.removed],
            ["Flagged", syncResult.flagged],
            ["Will retry", syncResult.pending],
            ["Missing", syncResult.missing.length],
          ] as const
        ).filter(([, value]) => value > 0)
      : [],
  );

  const DOC_STATUS = {
    imported:
      "border-transparent bg-emerald-100 text-emerald-900 dark:bg-emerald-400/15 dark:text-emerald-300",
    skipped: "border-border bg-secondary text-secondary-foreground",
    failed:
      "border-transparent bg-red-100 text-red-900 dark:bg-red-400/15 dark:text-red-300",
  } as const;

  const UPLOAD_STATUS = {
    success: DOC_STATUS.imported,
    pending:
      "border-transparent bg-amber-100 text-amber-900 dark:bg-amber-400/15 dark:text-amber-300",
    failed: DOC_STATUS.failed,
  } as const;

  const REPORT_KINDS: Record<string, string> = {
    statement: "Account statement",
    bills: "Bills overview",
    "net-worth": "Net worth",
  };
</script>

<Card.Root>
  <Card.Header>
    <Card.Title>Sync</Card.Title>
    <Card.Description>
      {#if connection.tokenUnreadable}
        <span class="text-destructive">
          The token must be entered again under Connection.
        </span>
      {:else if !connection.enabled}
        Paused. Turn it on under Connection.
      {:else if lastSync?.message}
        <span class="text-destructive">
          The last attempt failed. Details under Connection.
        </span>
      {:else if lastSync?.at}
        Last sync <LocalTime ms={lastSync.at} />
      {:else}
        Not synced yet
      {/if}
    </Card.Description>
  </Card.Header>
  <Card.Content class="grid grid-cols-[minmax(0,1fr)] gap-4">
    <form
      method="POST"
      action="?/syncNow"
      class="grid grid-cols-[minmax(0,1fr)] gap-4"
      use:enhance={(input) => {
        const handle = submitHandler({
          setPending: (v) => (pending = v),
          setErrors: (e) => (errors = e),
          successMessage: "Sync finished.",
        })(input);
        return async (args) => {
          // A failed run still reports what it did before it stopped.
          if (args.result.type === "failure" && args.result.data?.result) {
            onresult(args.result.data.result as NonNullable<typeof syncResult>);
          }
          const callback = await handle;
          await callback?.(args);
        };
      }}
    >
      <FormAlert message={formError(errors)} />
      <Button
        type="submit"
        disabled={pending || !connection.enabled || !connection.billSource}
        class="justify-self-start"
      >
        {#if pending}<Spinner />Syncing…{:else}<RefreshCwIcon />Sync now{/if}
      </Button>
      {#if !connection.billSource}
        <p class="text-muted-foreground text-xs">
          First choose below which documents are bills.
        </p>
      {/if}
    </form>

    {#if syncResult}
      <p class="text-sm" role="status" aria-label="Result of the last sync">
        {#if counts.length === 0}
          No documents to import.
        {:else}
          {counts.map(([label, value]) => `${label} ${value}`).join(" · ")}
        {/if}
      </p>
    {/if}

    {#if documents.length > 0}
      <Disclosure
        title={foldTitle("Recent documents", documents.length, failedDocuments)}
        bind:open={documentsOpen}
      >
        <Table.Root>
          <Table.Header>
            <Table.Row>
              <Table.Head>Document</Table.Head>
              <Table.Head>Status</Table.Head>
              <Table.Head>Bill / problem</Table.Head>
              <Table.Head class="text-end">Updated</Table.Head>
            </Table.Row>
          </Table.Header>
          <Table.Body>
            {#each documents as doc (doc.id)}
              <Table.Row>
                <Table.Cell>
                  <a
                    href={doc.paperlessUrl}
                    target="_blank"
                    rel="noopener noreferrer external"
                    class="inline-flex items-center gap-1 font-medium underline-offset-4 hover:underline"
                  >
                    #{doc.paperlessId}
                    <ExternalLinkIcon class="size-3" aria-hidden="true" />
                    <span class="sr-only">(opens Paperless in a new tab)</span>
                  </a>
                </Table.Cell>
                <Table.Cell>
                  <Badge variant="outline" class={cn(DOC_STATUS[doc.status])}>
                    {doc.status}
                  </Badge>
                </Table.Cell>
                <Table.Cell class="max-w-[16rem] whitespace-normal">
                  {#if doc.billId}
                    <a
                      href={resolve("/(app)/bills/[id]", { id: doc.billId })}
                      class="underline-offset-4 hover:underline"
                    >
                      Open bill
                    </a>
                  {/if}
                  {#if doc.error}
                    <span
                      class="text-muted-foreground block text-xs break-words"
                    >
                      {doc.error}
                    </span>
                  {/if}
                  {#if !doc.billId && !doc.error}
                    <span class="text-muted-foreground">-</span>
                  {/if}
                </Table.Cell>
                <Table.Cell class="text-end text-xs whitespace-nowrap">
                  <LocalTime ms={doc.updatedAt} />
                </Table.Cell>
              </Table.Row>
            {/each}
          </Table.Body>
        </Table.Root>
      </Disclosure>
    {/if}

    {#if uploads.length > 0}
      <Disclosure
        title={foldTitle("Report uploads", uploads.length, failedUploads)}
        bind:open={uploadsOpen}
      >
        <ul class="divide-y rounded-md border">
          {#each uploads as upload (upload.id)}
            <li
              class="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2 text-sm"
            >
              <span class="font-medium">
                {REPORT_KINDS[upload.reportKind] ?? upload.reportKind}
              </span>
              <Badge variant="outline" class={cn(UPLOAD_STATUS[upload.status])}>
                {upload.status}
              </Badge>
              {#if upload.paperlessDocumentId !== null}
                <a
                  href="{connection.baseUrl}/documents/{upload.paperlessDocumentId}/details"
                  target="_blank"
                  rel="noopener noreferrer external"
                  class="inline-flex items-center gap-1 underline-offset-4 hover:underline"
                >
                  Paperless #{upload.paperlessDocumentId}
                  <ExternalLinkIcon class="size-3" aria-hidden="true" />
                  <span class="sr-only">(opens Paperless in a new tab)</span>
                </a>
              {/if}
              {#if upload.error}
                <span class="text-muted-foreground min-w-0 text-xs break-words">
                  {upload.error}
                </span>
              {/if}
              <span class="text-muted-foreground ms-auto text-xs">
                <LocalTime ms={upload.createdAt} />
              </span>
            </li>
          {/each}
        </ul>
      </Disclosure>
    {/if}
  </Card.Content>
</Card.Root>
