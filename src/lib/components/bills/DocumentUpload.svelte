<script lang="ts">
  import { tick } from "svelte";
  import { enhance } from "$app/forms";
  import FileUpIcon from "@lucide/svelte/icons/file-up";
  import PaperclipIcon from "@lucide/svelte/icons/paperclip";
  import { buttonVariants } from "$lib/components/ui/button";
  import { Spinner } from "$lib/components/ui/spinner";
  import type { FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import { photoToPdf } from "$lib/image-pdf";
  import { cn } from "$lib/utils";

  const MAX_BYTES = 20 * 1024 * 1024;
  const PHOTO_TYPE = /^image\/(jpeg|png|webp|heic|heif)$/;
  const PHOTO_NAME = /\.(jpe?g|png|webp|heic|heif)$/i;

  let {
    action,
    title,
    hint = "QR-bill or invoice, up to 20 MB",
    pendingLabel = "Reading the bill…",
    successMessage,
    button = false,
  }: {
    action: string;
    title?: string;
    hint?: string;
    pendingLabel?: string;
    successMessage?: string;
    /** A small button instead of the drop zone, for when the upload is a side matter. */
    button?: boolean;
  } = $props();

  const uid = $props.id();
  let formEl = $state<HTMLFormElement>();
  let input = $state<HTMLInputElement>();
  let pending = $state(false);
  let dragging = $state(false);
  let converting = $state(false);
  const busy = $derived(pending || converting);
  const busyLabel = $derived(
    converting ? "Preparing the photo…" : pendingLabel,
  );
  let errors = $state<NonNullable<FormErrors>>({});

  const messages = $derived(Object.values(errors).flat());

  function setFile(file: File) {
    if (!input) return;
    const dt = new DataTransfer();
    dt.items.add(file);
    input.files = dt.files;
  }

  function reject(message: string) {
    errors = { file: [message] };
    if (input) input.value = "";
  }

  async function asPdf(photo: File): Promise<File | null> {
    converting = true;
    try {
      const name = photo.name.replace(/\.[^.]*$/, "") || "bill";
      return new File([await photoToPdf(photo)], `${name}.pdf`, {
        type: "application/pdf",
      });
    } catch (error) {
      console.warn("photo conversion failed", error);
      reject(
        "This photo could not be read. Save it as JPEG or PNG and try again.",
      );
      return null;
    } finally {
      converting = false;
    }
  }

  async function submitIfValid() {
    let file = input?.files?.[0];
    if (!file) return;
    errors = {};
    if (file.type !== "application/pdf" && !/\.pdf$/i.test(file.name)) {
      if (!PHOTO_TYPE.test(file.type) && !PHOTO_NAME.test(file.name)) {
        reject("Choose a PDF or a photo.");
        return;
      }
      const pdf = await asPdf(file);
      if (!pdf) return;
      file = pdf;
      setFile(pdf);
      // A disabled input is left out of the form data.
      await tick();
    }
    if (file.size > MAX_BYTES) {
      reject("The file is larger than 20 MB.");
      return;
    }
    formEl?.requestSubmit();
  }

  function onDrop(e: DragEvent) {
    e.preventDefault();
    dragging = false;
    const file = e.dataTransfer?.files?.[0];
    if (!file || !input || busy) return;
    setFile(file);
    submitIfValid();
  }
</script>

<form
  bind:this={formEl}
  method="POST"
  {action}
  enctype="multipart/form-data"
  class="grid"
  use:enhance={submitHandler({
    setPending: (v) => (pending = v),
    setErrors: (e) => {
      errors = e;
      if (Object.keys(e).length > 0 && input) input.value = "";
    },
    knownFields: ["file"],
    successMessage,
    onSuccess: () => {
      if (input) input.value = "";
    },
  })}
>
  <label
    for="{uid}-file"
    ondragover={(e) => {
      e.preventDefault();
      dragging = true;
    }}
    ondragleave={() => (dragging = false)}
    ondrop={onDrop}
    class={cn(
      "focus-within:ring-ring/50 cursor-pointer focus-within:ring-[3px]",
      button
        ? cn(buttonVariants({ variant: "outline" }), "w-fit")
        : "hover:bg-muted/50 flex flex-col items-center justify-center gap-2 rounded-lg border border-dashed px-4 py-10 text-center transition-colors",
      dragging && "border-primary bg-primary/5",
      busy && "pointer-events-none opacity-70",
    )}
  >
    {#if busy}
      <Spinner class={button ? undefined : "size-6"} />
      <span class="text-sm font-medium" aria-hidden="true">{busyLabel}</span>
    {:else if button}
      <PaperclipIcon />
      {title}
    {:else}
      <FileUpIcon class="text-muted-foreground size-6" />
      <span class="text-sm font-medium">
        {#if title}
          {title}
        {:else}
          <span class="pointer-coarse:hidden">
            Drop a PDF or photo here, or click to choose
          </span>
          <span class="hidden pointer-coarse:inline">
            Tap to choose a PDF or photo
          </span>
        {/if}
      </span>
      <span class="text-muted-foreground text-xs">{hint}</span>
    {/if}
    <input
      bind:this={input}
      id="{uid}-file"
      type="file"
      name="file"
      accept="application/pdf,.pdf,image/jpeg,image/png,image/webp,image/heic,image/heif,.heic,.heif"
      class="sr-only"
      disabled={busy}
      onchange={submitIfValid}
    />
  </label>
  <div aria-live="polite" role="status" class="text-sm">
    {#if busy}
      <span class="sr-only">{busyLabel}</span>
    {:else if messages.length}
      <p class="text-destructive mt-2">{messages.join(" ")}</p>
    {/if}
  </div>
</form>
