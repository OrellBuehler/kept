<script lang="ts">
  import { onDestroy } from "svelte";
  import { deserialize } from "$app/forms";
  import { resolve } from "$app/paths";
  import { Button } from "$lib/components/ui/button";
  import { Spinner } from "$lib/components/ui/spinner";
  import { failureMessage } from "$lib/form-submit";
  import FileTextIcon from "@lucide/svelte/icons/file-text";
  import type { ReadCertificate } from "./types";
  import { notFound } from "./view";

  let { onRead }: { onRead: (certificate: ReadCertificate) => void } = $props();

  const FAILED = "The PDF could not be read. Please try again.";

  let input = $state<HTMLInputElement>();
  let reading = $state(false);
  let error = $state<string | null>(null);
  let missing = $state<string[] | null>(null);

  // An answer that comes after the form was closed is not for the next one.
  let closed = false;
  onDestroy(() => (closed = true));

  async function read(file: File) {
    reading = true;
    error = missing = null;
    try {
      const body = new FormData();
      body.set("file", file);
      const response = await fetch(
        `${resolve("/(app)/pension")}?/readCertificate`,
        { method: "POST", headers: { "x-sveltekit-action": "true" }, body },
      );
      // Refused before the action runs, so the answer is not an action result.
      if (response.status === 413) {
        error = "The file is too large for this server.";
        return;
      }
      const result = deserialize(await response.text());
      if (closed) return;
      if (result.type !== "success") {
        error = failureMessage(result, FAILED);
        return;
      }
      const certificate = result.data?.certificate as ReadCertificate;
      onRead(certificate);
      missing = notFound(certificate);
    } catch (err) {
      console.error("reading the certificate failed", err);
      error = FAILED;
    } finally {
      reading = false;
    }
  }
</script>

<div class="grid gap-1.5">
  <Button
    type="button"
    variant="outline"
    class="h-10 justify-self-start"
    disabled={reading}
    onclick={() => input?.click()}
  >
    {#if reading}<Spinner />{:else}<FileTextIcon />{/if}
    {reading ? "Reading the PDF" : "Fill in from a PDF"}
  </Button>
  <input
    bind:this={input}
    type="file"
    accept="application/pdf,.pdf"
    class="hidden"
    aria-label="PDF of the certificate"
    onchange={(e) => {
      const file = e.currentTarget.files?.[0];
      e.currentTarget.value = "";
      if (file) void read(file);
    }}
  />
  <div class="text-sm" aria-live="polite">
    {#if error}
      <p class="text-destructive">{error}</p>
    {:else if missing}
      <p>
        Filled in from the PDF. Compare the numbers with your certificate before
        you save.
        {#if missing.length > 0}
          Not found: {missing.join(", ")}.
        {/if}
      </p>
    {:else}
      <p class="text-muted-foreground text-xs">
        The PDF is read on your server and not kept. A photo or scan without
        text cannot be read.
      </p>
    {/if}
  </div>
</div>
