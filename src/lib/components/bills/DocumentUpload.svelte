<script lang="ts">
  import { enhance } from "$app/forms";
  import FileUpIcon from "@lucide/svelte/icons/file-up";
  import PaperclipIcon from "@lucide/svelte/icons/paperclip";
  import { buttonVariants } from "$lib/components/ui/button";
  import { Spinner } from "$lib/components/ui/spinner";
  import type { FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import { cn } from "$lib/utils";

  const MAX_BYTES = 20 * 1024 * 1024;

  let {
    action,
    title = "Drop a PDF here or click to choose",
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
  let errors = $state<NonNullable<FormErrors>>({});

  const messages = $derived(Object.values(errors).flat());

  function submitIfValid() {
    const file = input?.files?.[0];
    if (!file) return;
    if (file.size > MAX_BYTES) {
      errors = { file: ["The file is larger than 20 MB."] };
      if (input) input.value = "";
      return;
    }
    if (file.type !== "application/pdf" && !/\.pdf$/i.test(file.name)) {
      errors = { file: ["Choose a PDF file."] };
      if (input) input.value = "";
      return;
    }
    formEl?.requestSubmit();
  }

  function onDrop(e: DragEvent) {
    e.preventDefault();
    dragging = false;
    const file = e.dataTransfer?.files?.[0];
    if (!file || !input || pending) return;
    const dt = new DataTransfer();
    dt.items.add(file);
    input.files = dt.files;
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
      pending && "pointer-events-none opacity-70",
    )}
  >
    {#if pending}
      <Spinner class={button ? undefined : "size-6"} />
      <span class="text-sm font-medium" aria-hidden="true">{pendingLabel}</span>
    {:else if button}
      <PaperclipIcon />
      {title}
    {:else}
      <FileUpIcon class="text-muted-foreground size-6" />
      <span class="text-sm font-medium">{title}</span>
      <span class="text-muted-foreground text-xs">{hint}</span>
    {/if}
    <input
      bind:this={input}
      id="{uid}-file"
      type="file"
      name="file"
      accept="application/pdf,.pdf"
      class="sr-only"
      disabled={pending}
      onchange={submitIfValid}
    />
  </label>
  <div aria-live="polite" role="status" class="text-sm">
    {#if pending}
      <span class="sr-only">{pendingLabel}</span>
    {:else if messages.length}
      <p class="text-destructive mt-2">{messages.join(" ")}</p>
    {/if}
  </div>
</form>
