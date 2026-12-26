<script lang="ts">
  import { deserialize, enhance } from "$app/forms";
  import { refreshAll } from "$app/navigation";
  import { resolve } from "$app/paths";
  import { onDestroy, tick } from "svelte";
  import { toast } from "svelte-sonner";
  import FileTextIcon from "@lucide/svelte/icons/file-text";
  import PaperclipIcon from "@lucide/svelte/icons/paperclip";
  import XIcon from "@lucide/svelte/icons/x";
  import { Button } from "$lib/components/ui/button";
  import { Spinner } from "$lib/components/ui/spinner";
  import { failureMessage, submitHandler } from "$lib/form-submit";
  import { formatBytes } from "$lib/import-ui";
  import {
    MAX_RECEIPTS_PER_PAYMENT,
    RECEIPT_ACCEPT,
    type ReceiptView,
  } from "$lib/receipt-types";
  import { shrinkPhoto, sizeProblem, typeProblem } from "$lib/receipt-upload";
  import { cn } from "$lib/utils";

  let {
    accountId,
    transactionId,
    receipts,
  }: {
    accountId: string;
    transactionId: string;
    receipts: ReceiptView[];
  } = $props();

  interface Upload {
    key: number;
    file: File;
    error: string | null;
  }

  const uid = $props.id();
  let uploads = $state<Upload[]>([]);
  let announcement = $state("");
  let removing = $state("");
  let dragging = $state(false);
  let input = $state<HTMLInputElement | null>(null);
  let addButton = $state<HTMLElement | null>(null);
  let heading = $state<HTMLElement | null>(null);

  const sending = $derived(uploads.filter((u) => u.error === null));
  const full = $derived(receipts.length >= MAX_RECEIPTS_PER_PAYMENT);

  let mounted = true;
  onDestroy(() => (mounted = false));

  let queue = Promise.resolve();
  let nextKey = 0;
  // Read once: when the sheet moves on to another payment while files are still
  // being sent, the props belong to that one.
  // svelte-ignore state_referenced_locally
  const target = {
    transactionId,
    url: `${resolve("/(app)/accounts/[id]", { id: accountId })}?/addReceipt`,
  };

  const tooMany = `A payment can have at most ${MAX_RECEIPTS_PER_PAYMENT} files.`;

  function add(files: Iterable<File>) {
    let room = MAX_RECEIPTS_PER_PAYMENT - receipts.length - sending.length;
    uploads = sending;
    for (const file of files) {
      const key = nextKey++;
      const error = typeProblem(file) ?? (room <= 0 ? tooMany : null);
      uploads.push({ key, file, error });
      if (error === null) {
        room--;
        queue = queue.then(() => send(key, file));
      }
    }
  }

  async function send(key: number, original: File) {
    let error: string | null;
    const failed = "Could not add the file. Please try again.";
    try {
      const file = await shrinkPhoto(original);
      error = sizeProblem(file.size);
      if (error === null) {
        const body = new FormData();
        body.set("transactionId", target.transactionId);
        body.set("file", file);
        const response = await fetch(target.url, {
          method: "POST",
          headers: { "x-sveltekit-action": "true" },
          body,
        });
        // Refused before the action runs, so the answer is not an action result.
        if (response.status === 413) {
          error = "The file is too large for this server.";
        } else {
          const result = deserialize(await response.text());
          if (result.type === "success") {
            const known = mounted && receipts.map((r) => r.id);
            await refreshAll();
            const ids = (result.data?.receiptIds ?? []) as string[];
            // The server keeps one receipt per content and payment.
            if (known && ids.every((id) => known.includes(id))) {
              announcement = `${original.name} is already attached`;
              toast.info(announcement);
            } else {
              announcement = `${original.name} added`;
            }
          } else {
            error = failureMessage(result, failed);
          }
        }
      }
    } catch (err) {
      console.error("receipt upload failed", err);
      error = failed;
    }
    if (error === null) {
      uploads = uploads.filter((u) => u.key !== key);
      return;
    }
    const upload = uploads.find((u) => u.key === key);
    if (upload) upload.error = error;
    if (!mounted) toast.error(`${original.name}: ${error}`);
  }

  /** The button is gone at the limit, so the heading stands in for it. */
  const focusAdd = () => (full ? heading : addButton)?.focus();

  function dismiss(key: number) {
    uploads = uploads.filter((u) => u.key !== key);
    void tick().then(focusAdd);
  }

  const hasFiles = (e: DragEvent) =>
    e.dataTransfer?.types.includes("Files") ?? false;
</script>

<section
  class={cn(
    "-m-2 grid gap-2 rounded-lg border border-dashed border-transparent p-2",
    dragging && "border-primary bg-primary/5",
  )}
  aria-labelledby="{uid}-title"
  ondragover={(e) => {
    if (!hasFiles(e)) return;
    e.preventDefault();
    dragging = true;
  }}
  ondragleave={(e) => {
    if (!e.currentTarget.contains(e.relatedTarget as Node | null)) {
      dragging = false;
    }
  }}
  ondrop={(e) => {
    if (!hasFiles(e)) return;
    e.preventDefault();
    dragging = false;
    add(e.dataTransfer?.files ?? []);
  }}
>
  <h3
    id="{uid}-title"
    bind:this={heading}
    tabindex="-1"
    class="text-sm leading-none font-medium outline-none"
  >
    Receipts
  </h3>

  {#if receipts.length > 0 || uploads.length > 0}
    <ul class="grid grid-cols-[minmax(0,1fr)] gap-1">
      {#each receipts as receipt (receipt.id)}
        {@const href = resolve("/(app)/payments/[id]/receipts/[receiptId]", {
          id: transactionId,
          receiptId: receipt.id,
        })}
        <li class="flex items-center gap-1">
          <!-- eslint-disable svelte/no-navigation-without-resolve -->
          <a
            {href}
            target="_blank"
            rel="noopener"
            class="hover:bg-muted/50 focus-visible:ring-ring/50 flex min-w-0 flex-1 items-center gap-3 rounded-md py-1 outline-none focus-visible:ring-[3px]"
          >
            {#if receipt.mimeType.startsWith("image/")}
              <img
                src={href}
                alt={receipt.fileName}
                loading="lazy"
                class="bg-muted size-12 shrink-0 rounded-md object-cover"
              />
            {:else}
              <span
                class="bg-muted text-muted-foreground flex size-12 shrink-0 items-center justify-center rounded-md"
                aria-hidden="true"
              >
                <FileTextIcon class="size-5" />
              </span>
            {/if}
            <span class="grid min-w-0">
              <span class="truncate text-sm">{receipt.fileName}</span>
              <span class="text-muted-foreground text-xs">
                {formatBytes(receipt.size)}
              </span>
            </span>
          </a>
          <!-- eslint-enable svelte/no-navigation-without-resolve -->
          <form
            method="POST"
            action="?/removeReceipt"
            use:enhance={submitHandler({
              setPending: (v) => (removing = v ? receipt.id : ""),
              setErrors: (e) => {
                const message = Object.values(e).flat()[0];
                if (message) toast.error(message);
              },
              successMessage: "Receipt removed",
              onSuccess: focusAdd,
            })}
          >
            <input type="hidden" name="transactionId" value={transactionId} />
            <input type="hidden" name="receiptId" value={receipt.id} />
            <Button
              type="submit"
              variant="ghost"
              size="icon"
              class="size-10"
              disabled={removing !== ""}
              aria-label="Remove {receipt.fileName}"
            >
              {#if removing === receipt.id}<Spinner />{:else}<XIcon />{/if}
            </Button>
          </form>
        </li>
      {/each}
      {#each uploads as upload (upload.key)}
        <li class="flex items-center gap-1">
          <div class="flex min-w-0 flex-1 items-center gap-3 py-1">
            <span
              class="bg-muted text-muted-foreground flex size-12 shrink-0 items-center justify-center rounded-md"
              aria-hidden="true"
            >
              {#if upload.error === null}
                <Spinner />
              {:else}
                <FileTextIcon class="size-5" />
              {/if}
            </span>
            <span class="grid min-w-0">
              <span class="truncate text-sm">{upload.file.name}</span>
              {#if upload.error === null}
                <span class="text-muted-foreground text-xs">Adding…</span>
              {:else}
                <span class="text-destructive text-xs" role="alert">
                  {upload.error}
                </span>
              {/if}
            </span>
          </div>
          {#if upload.error !== null}
            <Button
              type="button"
              variant="ghost"
              size="icon"
              class="size-10"
              aria-label="Dismiss the error for {upload.file.name}"
              onclick={() => dismiss(upload.key)}
            >
              <XIcon />
            </Button>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}

  {#if full}
    <p class="text-muted-foreground text-xs">
      This payment has {MAX_RECEIPTS_PER_PAYMENT} files, the most it can have. Remove
      one to add another.
    </p>
  {:else}
    <Button
      bind:ref={addButton}
      type="button"
      variant="outline"
      class="h-10 justify-self-start"
      onclick={() => input?.click()}
    >
      <PaperclipIcon />
      Add receipt
    </Button>
  {/if}
  <input
    bind:this={input}
    type="file"
    accept={RECEIPT_ACCEPT}
    multiple
    class="hidden"
    onchange={(e) => {
      add(e.currentTarget.files ?? []);
      e.currentTarget.value = "";
    }}
  />
  <p class="sr-only" role="status">
    {sending.length > 0
      ? `Adding ${sending.length === 1 ? sending[0]!.file.name : `${sending.length} files`}`
      : announcement}
  </p>
</section>
