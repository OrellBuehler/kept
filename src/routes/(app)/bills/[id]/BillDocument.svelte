<script lang="ts">
  import { resolve } from "$app/paths";
  import { onMount } from "svelte";
  import { MediaQuery } from "svelte/reactivity";
  import ExternalLinkIcon from "@lucide/svelte/icons/external-link";
  import FileTextIcon from "@lucide/svelte/icons/file-text";
  import DocumentUpload from "$lib/components/bills/DocumentUpload.svelte";
  import { Button } from "$lib/components/ui/button";
  import * as Card from "$lib/components/ui/card";
  import type { PageProps } from "./$types";

  let {
    billId,
    document,
  }: { billId: string; document: PageProps["data"]["document"] } = $props();

  const documentUrl = $derived(
    resolve("/(app)/bills/[id]/document", { id: billId }),
  );

  const desktop = new MediaQuery("min-width: 768px");
  let mounted = $state(false);
  onMount(() => (mounted = true));

  function fileSize(bytes: number) {
    return bytes < 1024 * 1024
      ? `${Math.max(1, Math.round(bytes / 1024))} KB`
      : `${(bytes / 1024 / 1024).toFixed(1)} MB`;
  }
</script>

{#snippet upload(title: string)}
  <DocumentUpload
    action="?/attachDocument"
    button
    {title}
    pendingLabel="Uploading…"
    successMessage="PDF attached"
  />
{/snippet}

{#if document}
  <Card.Root>
    <Card.Header>
      <h2 class="text-base leading-none font-semibold">PDF</h2>
    </Card.Header>
    <Card.Content class="grid gap-4">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="flex min-w-0 items-center gap-2 text-sm">
          <FileTextIcon class="text-muted-foreground size-4 shrink-0" />
          <span class="truncate">{document.fileName}</span>
          <span class="text-muted-foreground shrink-0 text-xs">
            {fileSize(document.size)}
          </span>
        </div>
        <Button
          variant="outline"
          href={documentUrl}
          target="_blank"
          rel="noopener noreferrer"
        >
          <ExternalLinkIcon /> Open PDF
        </Button>
      </div>
      {#if mounted && desktop.current}
        {#key document.id}
          <iframe
            src={documentUrl}
            title="Bill PDF"
            class="bg-muted h-[70vh] w-full rounded-md border"
          ></iframe>
        {/key}
      {/if}
      {@render upload("Replace with PDF or photo")}
    </Card.Content>
  </Card.Root>
{:else}
  {@render upload("Attach a PDF or photo")}
{/if}
