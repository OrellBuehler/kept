<script lang="ts">
  import { tick } from "svelte";
  import { applyAction, enhance, type SubmitFunction } from "$app/forms";
  import { refreshAll } from "$app/navigation";
  import PencilIcon from "@lucide/svelte/icons/pencil";
  import Trash2Icon from "@lucide/svelte/icons/trash-2";
  import * as Card from "$lib/components/ui/card/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";
  import { Badge } from "$lib/components/ui/badge/index.js";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { Spinner } from "$lib/components/ui/spinner/index.js";
  import { Switch } from "$lib/components/ui/switch/index.js";
  import FormAlert from "$lib/components/app/form-alert.svelte";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import ConfirmActionDialog from "$lib/components/ConfirmActionDialog.svelte";
  import FormField from "$lib/components/FormField.svelte";
  import LocalTime from "$lib/components/import/LocalTime.svelte";
  import { formError, type FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import CalendarAddress from "./calendar-address.svelte";
  import type { PageProps } from "./$types";

  let { data, form }: PageProps = $props();

  type Link = PageProps["data"]["links"][number];
  type Created = { id: string; url: string; localOnly: boolean };

  const uid = $props.id();

  // Kept in this component only, so the address is in no page or history state.
  let created = $state<Created | null>(null);
  let dismissed = $state(false);
  let creating = $state(false);
  let createErrors = $state<NonNullable<FormErrors>>({});
  let formKey = $state(0);
  let editTarget = $state<Link | null>(null);
  let editOpen = $state(false);
  let saving = $state(false);
  let editErrors = $state<NonNullable<FormErrors>>({});
  let opener: HTMLElement | null = null;
  let removeTarget = $state<Link | null>(null);
  let removeOpen = $state(false);
  let nameInput = $state<HTMLInputElement | null>(null);
  let listTitle = $state<HTMLHeadingElement | null>(null);

  // Without JavaScript the address arrives as the form result.
  const result = $derived(
    created ?? (form && "url" in form ? (form as Created) : null),
  );
  const shown = $derived(
    !dismissed && result && data.links.some((l) => l.id === result.id)
      ? result
      : null,
  );
  const failure = $derived(form && "values" in form ? form : null);
  const errors = $derived(
    Object.keys(createErrors).length
      ? createErrors
      : failure?.action === "create"
        ? (failure.errors as NonNullable<FormErrors>)
        : {},
  );
  const full = $derived(data.links.length >= data.max);

  // Not submitHandler: applying the result would put the address into `page.form`.
  const create: SubmitFunction = () => {
    creating = true;
    createErrors = {};
    return async ({ result }) => {
      try {
        if (result.type === "success" && result.data) {
          await refreshAll();
          created = result.data as unknown as Created;
          dismissed = false;
          formKey += 1;
        } else if (result.type === "failure") {
          createErrors = (result.data?.errors ?? {}) as NonNullable<FormErrors>;
        } else if (result.type === "redirect") {
          await applyAction(result);
        } else if (result.type === "error") {
          console.error("form submission failed", result.error);
          createErrors = { form: ["Something went wrong. Please try again."] };
        }
      } finally {
        creating = false;
      }
    };
  };

  async function dismiss() {
    dismissed = true;
    created = null;
    await tick();
    (nameInput ?? listTitle)?.focus();
  }
</script>

<svelte:head>
  <title>Calendar · Kept</title>
</svelte:head>

{#snippet amountsSwitch(id: string, checked: boolean)}
  <div class="flex min-h-10 items-center gap-3">
    <Switch {id} name="showAmounts" {checked} aria-describedby="{id}-help" />
    <div class="grid min-w-0 gap-1">
      <Label for={id}>Show amounts</Label>
      <p id="{id}-help" class="text-muted-foreground text-xs">
        Calendar services such as Google or iCloud can then read them.
      </p>
    </div>
  </div>
{/snippet}

<PageHeader
  title="Calendar"
  description="See when bills are due in the calendar of your phone or computer."
  class="mb-6"
/>

<div class="grid grid-cols-[minmax(0,1fr)] gap-4">
  {#if shown}
    {#key shown.id}
      <CalendarAddress
        address={shown.url}
        localOnly={shown.localOnly}
        ondismiss={dismiss}
      />
    {/key}
  {/if}

  {#if data.links.length > 0}
    <Card.Root>
      <Card.Header>
        <Card.Title>
          <h2
            bind:this={listTitle}
            tabindex="-1"
            class="focus-visible:ring-ring/50 w-fit rounded-sm outline-none focus-visible:ring-[3px]"
          >
            Links
          </h2>
        </Card.Title>
      </Card.Header>
      <Card.Content>
        <ul class="divide-y">
          {#each data.links as link (link.id)}
            <li class="flex items-center gap-2 py-3 first:pt-0 last:pb-0">
              <div class="min-w-0 flex-1 text-sm">
                <p class="flex flex-wrap items-center gap-2 font-medium">
                  <span class="min-w-0 break-words">{link.name}</span>
                  {#if link.showAmounts}
                    <Badge variant="secondary">Shows amounts</Badge>
                  {/if}
                </p>
                <p class="text-muted-foreground text-xs">
                  {#if link.lastUsedAt !== null}
                    Used <LocalTime ms={link.lastUsedAt} />
                  {:else}
                    Not used yet
                  {/if}
                </p>
              </div>
              <Button
                variant="ghost"
                size="icon"
                class="max-sm:size-10"
                aria-label="Edit {link.name}"
                onclick={(event: MouseEvent) => {
                  opener = event.currentTarget as HTMLElement;
                  editErrors = {};
                  editTarget = link;
                  editOpen = true;
                }}
              >
                <PencilIcon />
              </Button>
              <Button
                variant="ghost"
                size="icon"
                class="max-sm:size-10"
                aria-label="Remove {link.name}"
                onclick={() => {
                  removeTarget = link;
                  removeOpen = true;
                }}
              >
                <Trash2Icon />
              </Button>
            </li>
          {/each}
        </ul>
      </Card.Content>
    </Card.Root>
  {/if}

  {#if full}
    <p class="text-muted-foreground text-sm">
      You have {data.max} links, which is the most possible. Remove one to create
      another.
    </p>
  {:else}
    <Card.Root>
      <Card.Header>
        <Card.Title><h2>New link</h2></Card.Title>
      </Card.Header>
      <Card.Content>
        {#key formKey}
          <form
            method="POST"
            action="?/create"
            class="grid gap-4"
            use:enhance={create}
          >
            <FormField label="Name" for="{uid}-name" errors={errors.name}>
              <Input
                bind:ref={nameInput}
                id="{uid}-name"
                name="name"
                required
                maxlength={64}
                autocomplete="off"
                placeholder="iPhone"
                class="sm:max-w-xs"
                value={failure?.action === "create" ? failure.values?.name : ""}
                aria-invalid={errors.name ? true : undefined}
              />
            </FormField>
            {@render amountsSwitch(`${uid}-amounts`, false)}
            <FormAlert message={formError(errors)} />
            <Button
              type="submit"
              disabled={creating}
              class="justify-self-start"
            >
              {#if creating}<Spinner />Creating…{:else}Create link{/if}
            </Button>
          </form>
        {/key}
      </Card.Content>
    </Card.Root>
  {/if}
</div>

<Dialog.Root bind:open={editOpen}>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto sm:max-w-md">
    <Dialog.Header>
      <Dialog.Title>Edit link</Dialog.Title>
      <Dialog.Description>The address stays the same.</Dialog.Description>
    </Dialog.Header>
    <form
      method="POST"
      action="?/update"
      class="grid gap-4"
      use:enhance={submitHandler({
        setPending: (v) => (saving = v),
        setErrors: (e) => (editErrors = e),
        knownFields: ["name"],
        successMessage: "Saved.",
        onSuccess: () => (editOpen = false),
        onApplied: () => opener?.focus(),
      })}
    >
      <input type="hidden" name="id" value={editTarget?.id ?? ""} />
      <FormField label="Name" for="{uid}-edit-name" errors={editErrors.name}>
        <Input
          id="{uid}-edit-name"
          name="name"
          required
          maxlength={64}
          autocomplete="off"
          value={editTarget?.name ?? ""}
          aria-invalid={editErrors.name ? true : undefined}
        />
      </FormField>
      {@render amountsSwitch(
        `${uid}-edit-amounts`,
        editTarget?.showAmounts ?? false,
      )}
      <FormAlert message={formError(editErrors)} />
      <Dialog.Footer>
        <Button
          type="button"
          variant="outline"
          onclick={() => (editOpen = false)}
        >
          Cancel
        </Button>
        <Button type="submit" disabled={saving}>
          {#if saving}<Spinner />Saving…{:else}Save changes{/if}
        </Button>
      </Dialog.Footer>
    </form>
  </Dialog.Content>
</Dialog.Root>

<ConfirmActionDialog
  bind:open={removeOpen}
  title="Remove {removeTarget?.name ?? 'link'}?"
  description="Calendars that use this link stop updating."
  action="?/remove"
  fields={{ id: removeTarget?.id ?? "" }}
  confirmLabel="Remove"
  successMessage="Removed."
  onDone={() => (listTitle ?? nameInput)?.focus()}
/>
