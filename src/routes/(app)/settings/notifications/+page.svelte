<script lang="ts">
  import { enhance } from "$app/forms";
  import { resolve } from "$app/paths";
  import { toast } from "svelte-sonner";
  import TriangleAlertIcon from "@lucide/svelte/icons/triangle-alert";
  import * as Alert from "$lib/components/ui/alert/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";
  import { Badge } from "$lib/components/ui/badge/index.js";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { Spinner } from "$lib/components/ui/spinner/index.js";
  import { Switch } from "$lib/components/ui/switch/index.js";
  import FormAlert from "$lib/components/app/form-alert.svelte";
  import LocalTime from "$lib/components/app/local-time.svelte";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import FormField from "$lib/components/FormField.svelte";
  import ConfirmActionDialog from "$lib/components/ConfirmActionDialog.svelte";
  import {
    CHANNEL_KINDS,
    CHANNEL_LABELS,
    type ChannelKind,
  } from "$lib/notification-types";
  import { formError, type FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import type { PageProps } from "./$types";

  let { data }: PageProps = $props();

  let triggerPending = $state(false);
  let triggerErrors = $state<NonNullable<FormErrors>>({});
  let pending = $state<string | null>(null);
  let channelErrors = $state<Record<string, NonNullable<FormErrors>>>({});
  let dialogKind = $state<ChannelKind>("ntfy");
  let dialogOpen = $state(false);
  let removeOpen = $state(false);
  let toggleForm = $state<HTMLFormElement | null>(null);

  const descriptions: Record<ChannelKind, string> = {
    ntfy: "Push messages to your phone with ntfy",
    webhook: "Send to another system",
    email: "Send to an email address",
  };

  const shownKinds = $derived(
    CHANNEL_KINDS.filter(
      (k) => data.kinds.includes(k) || data.channels.some((c) => c.kind === k),
    ),
  );
  const lockedReason = (kind: string) =>
    kind === "email" ? data.emailBlocked : null;

  const view = (kind: string) => data.channels.find((c) => c.kind === kind);

  // Without the cancel-by dates: that switch is on before anyone asked for it.
  const nothingIsSent = $derived(
    (data.settings.billDueEnabled ||
      data.settings.billOverdueEnabled ||
      data.settings.budgetEnabled ||
      data.settings.staleImportEnabled ||
      data.settings.lowBalanceEnabled ||
      data.settings.pillar3aEnabled) &&
      !data.channels.some((c) => c.enabled && !c.needsReentry),
  );

  const nothingSentReason = $derived.by(() => {
    const names = (list: typeof data.channels) =>
      list.map((c) => CHANNEL_LABELS[c.kind]).join(" and ");
    const paused = data.channels.filter((c) => !c.enabled && !c.needsReentry);
    if (paused.length > 0) {
      return `${names(paused)} ${paused.length === 1 ? "is" : "are"} paused. Choose Edit under "Send to" and turn on "Send messages here".`;
    }
    const broken = data.channels.filter((c) => c.needsReentry);
    if (broken.length > 0) {
      return `${names(broken)} must be set up again. Choose Edit under "Send to".`;
    }
    return 'Set up at least one place under "Send to" below.';
  });

  const channel = $derived(view(dialogKind));
  const locked = $derived(lockedReason(dialogKind));
  const errors = $derived(channelErrors[dialogKind] ?? {});

  const channelHandler = (
    kind: string,
    message?: string,
    onSuccess?: () => void,
  ) =>
    submitHandler({
      setPending: (v) => (pending = v ? kind : null),
      setErrors: (e) => (channelErrors[kind] = e),
      successMessage: message,
      onSuccess,
    });

  function openChannel(kind: ChannelKind) {
    channelErrors[kind] = {};
    dialogKind = kind;
    dialogOpen = true;
  }
</script>

<svelte:head>
  <title>Notifications · Kept</title>
</svelte:head>

<PageHeader
  title="Notifications"
  description="Get a message when something needs you."
  class="mb-6"
/>

<div class="grid grid-cols-[minmax(0,1fr)] gap-4">
  {#if nothingIsSent}
    <Alert.Root class="border-amber-500/50">
      <TriangleAlertIcon />
      <Alert.Title>Nothing is sent yet</Alert.Title>
      <Alert.Description>{nothingSentReason}</Alert.Description>
    </Alert.Root>
  {/if}

  <Card.Root>
    <Card.Header>
      <Card.Title>Tell me when</Card.Title>
      <Card.Description>
        Checked every hour. Messages can contain names and amounts.
      </Card.Description>
    </Card.Header>
    <Card.Content>
      <form
        method="POST"
        action="?/saveSettings"
        class="grid gap-3"
        use:enhance={submitHandler({
          setPending: (v) => (triggerPending = v),
          setErrors: (e) => (triggerErrors = e),
          successMessage: "Saved.",
        })}
      >
        <div class="flex min-h-10 flex-wrap items-center gap-x-3 gap-y-2">
          <div class="flex items-center gap-3">
            <Switch
              id="billDueEnabled"
              name="billDueEnabled"
              checked={data.settings.billDueEnabled}
            />
            <Label for="billDueEnabled">A bill is due in</Label>
          </div>
          <div class="flex items-center gap-2 ps-11 sm:ps-0">
            <Input
              name="billDueDays"
              type="number"
              min="1"
              max="60"
              class="w-20"
              aria-label="Days before due date"
              value={data.settings.billDueDays}
            />
            <span class="text-sm">days</span>
          </div>
        </div>
        {#if triggerErrors.billDueDays}
          <p class="text-destructive text-sm" role="alert">
            {triggerErrors.billDueDays[0]}
          </p>
        {/if}
        <div class="flex min-h-10 items-center gap-3">
          <Switch
            id="billOverdueEnabled"
            name="billOverdueEnabled"
            checked={data.settings.billOverdueEnabled}
          />
          <Label for="billOverdueEnabled">A bill is overdue</Label>
        </div>
        <div class="flex min-h-10 flex-wrap items-center gap-x-3 gap-y-2">
          <div class="flex items-center gap-3">
            <Switch
              id="budgetEnabled"
              name="budgetEnabled"
              checked={data.settings.budgetEnabled}
            />
            <Label for="budgetEnabled">A monthly budget reaches</Label>
          </div>
          <div class="flex items-center gap-2 ps-11 sm:ps-0">
            <Input
              name="budgetPercent"
              type="number"
              min="1"
              max="200"
              class="w-20"
              aria-label="Percent of budget"
              value={data.settings.budgetPercent}
            />
            <span class="text-sm">%</span>
          </div>
        </div>
        {#if triggerErrors.budgetPercent}
          <p class="text-destructive text-sm" role="alert">
            {triggerErrors.budgetPercent[0]}
          </p>
        {/if}
        <div class="flex min-h-10 flex-wrap items-center gap-x-3 gap-y-2">
          <div class="flex items-center gap-3">
            <Switch
              id="staleImportEnabled"
              name="staleImportEnabled"
              checked={data.settings.staleImportEnabled}
            />
            <Label for="staleImportEnabled">
              An account has had no import for
            </Label>
          </div>
          <div class="flex items-center gap-2 ps-11 sm:ps-0">
            <Input
              name="staleImportDays"
              type="number"
              min="1"
              max="365"
              class="w-20"
              aria-label="Days without an import"
              value={data.settings.staleImportDays}
            />
            <span class="text-sm">days</span>
          </div>
        </div>
        {#if triggerErrors.staleImportDays}
          <p class="text-destructive text-sm" role="alert">
            {triggerErrors.staleImportDays[0]}
          </p>
        {/if}
        <div class="flex min-h-10 items-center gap-3">
          <!-- "off" tells a switched-off switch from a client that lacks it. -->
          <input type="hidden" name="lowBalanceEnabled" value="off" />
          <Switch
            id="lowBalanceEnabled"
            name="lowBalanceEnabled"
            checked={data.settings.lowBalanceEnabled}
          />
          <Label for="lowBalanceEnabled">
            An account runs low within 30 days
          </Label>
        </div>
        <div class="flex min-h-10 items-center gap-3">
          <input type="hidden" name="pillar3aEnabled" value="off" />
          <Switch
            id="pillar3aEnabled"
            name="pillar3aEnabled"
            checked={data.settings.pillar3aEnabled}
          />
          <Label for="pillar3aEnabled">
            Pillar 3a still has room in December
          </Label>
        </div>
        {#if data.settings.cancelByEnabled !== undefined}
          <div class="flex min-h-10 flex-wrap items-center gap-x-3 gap-y-2">
            <div class="flex items-center gap-3">
              <input type="hidden" name="cancelByEnabled" value="off" />
              <Switch
                id="cancelByEnabled"
                name="cancelByEnabled"
                checked={data.settings.cancelByEnabled}
              />
              <Label for="cancelByEnabled">A cancellation deadline is in</Label>
            </div>
            <div class="flex items-center gap-2 ps-11 sm:ps-0">
              <Input
                name="cancelByDays"
                type="number"
                min="1"
                max="90"
                class="w-20"
                aria-label="Days before the last day to cancel"
                value={data.settings.cancelByDays}
              />
              <span class="text-sm">days</span>
            </div>
          </div>
          {#if triggerErrors.cancelByDays}
            <p class="text-destructive text-sm" role="alert">
              {triggerErrors.cancelByDays[0]}
            </p>
          {/if}
        {/if}
        <FormAlert message={formError(triggerErrors)} />
        <Button
          type="submit"
          disabled={triggerPending}
          class="mt-2 justify-self-start"
        >
          {#if triggerPending}<Spinner />Saving…{:else}Save changes{/if}
        </Button>
      </form>
    </Card.Content>
  </Card.Root>

  <Card.Root>
    <Card.Header>
      <Card.Title>Send to</Card.Title>
    </Card.Header>
    <Card.Content class="grid gap-3">
      <ul class="divide-y">
        {#each shownKinds as kind (kind)}
          {@const entry = view(kind)}
          <li class="flex items-center gap-3 py-3 first:pt-0 last:pb-0">
            <div class="min-w-0 flex-1 text-sm">
              <p class="flex flex-wrap items-center gap-2 font-medium">
                {CHANNEL_LABELS[kind]}
                {#if entry?.needsReentry}
                  <Badge variant="destructive">Needs re-entry</Badge>
                {:else if entry}
                  <Badge variant={entry.enabled ? "default" : "secondary"}>
                    {entry.enabled ? "On" : "Paused"}
                  </Badge>
                {/if}
              </p>
              <p class="text-muted-foreground text-xs break-words">
                {#if entry?.lastError && entry.lastErrorAt}
                  <span class="text-destructive">
                    Failed: {entry.lastError}
                  </span>
                {:else if entry?.lastSuccessAt}
                  Last sent <LocalTime ms={entry.lastSuccessAt} />
                {:else}
                  {descriptions[kind]}
                {/if}
              </p>
            </div>
            <Button
              variant="outline"
              aria-label="{entry ? 'Edit' : 'Set up'} {CHANNEL_LABELS[kind]}"
              onclick={() => openChannel(kind)}
            >
              {entry ? "Edit" : "Set up"}
            </Button>
          </li>
        {/each}
      </ul>

      {#if !data.kinds.includes("email") && !data.emailBlocked && !view("email")}
        <p class="text-muted-foreground text-xs">
          Email is not available: the administrator has not set up a mail
          server.
        </p>
      {/if}
    </Card.Content>
  </Card.Root>

  <p class="text-muted-foreground text-sm">
    <a
      href={resolve("/(app)/settings/calendar")}
      class="hover:text-foreground underline underline-offset-4"
    >
      Due dates can also appear in your calendar.
    </a>
  </p>
</div>

<Dialog.Root bind:open={dialogOpen}>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto sm:max-w-md">
    <Dialog.Header>
      <Dialog.Title>{CHANNEL_LABELS[dialogKind]}</Dialog.Title>
      <Dialog.Description>
        {#if dialogKind === "ntfy"}
          Messages are published to this topic.
        {:else if dialogKind === "webhook"}
          Kept sends each message to this address as JSON.
        {:else}
          Sent through the mail server your administrator set up.
        {/if}
      </Dialog.Description>
    </Dialog.Header>

    {#if channel?.needsReentry}
      <FormAlert
        message="The saved settings can no longer be read, probably because KEPT_SECRET_KEY changed. Nothing is sent here until you enter the settings again and save, or remove the channel."
      />
    {/if}

    {#if locked}
      <FormAlert
        message={locked === "admin"
          ? "Email notifications are limited to administrators."
          : "The administrator has not set up a mail server."}
      />
    {:else}
      <form
        method="POST"
        action="?/saveChannel"
        class="grid gap-4"
        use:enhance={channelHandler(dialogKind, "Saved.", () => {
          if (!channel) dialogOpen = false;
        })}
      >
        <input type="hidden" name="kind" value={dialogKind} />
        {#if dialogKind === "ntfy"}
          <FormField
            label="Server"
            for="ntfy-serverUrl"
            errors={errors.serverUrl}
          >
            <Input
              id="ntfy-serverUrl"
              name="serverUrl"
              type="url"
              required
              placeholder="https://ntfy.sh"
              value={channel?.fields.serverUrl ?? ""}
            />
          </FormField>
          <FormField label="Topic" for="ntfy-topic" errors={errors.topic}>
            <Input
              id="ntfy-topic"
              name="topic"
              required
              autocomplete="off"
              value={channel?.fields.topic ?? ""}
            />
          </FormField>
          <FormField
            label="Access token (optional)"
            for="ntfy-token"
            errors={errors.token}
            hint={channel?.hasSecret
              ? "A token is stored. Leave blank to keep it."
              : "Only for a protected topic. Stored encrypted."}
          >
            <Input
              id="ntfy-token"
              name="token"
              type="password"
              autocomplete="new-password"
            />
          </FormField>
        {:else if dialogKind === "webhook"}
          <FormField label="URL" for="webhook-url" errors={errors.url}>
            <Input
              id="webhook-url"
              name="url"
              type="url"
              required
              placeholder="https://example.org/hooks/kept"
              value={channel?.fields.url ?? ""}
            />
          </FormField>
          <FormField
            label="Signing secret (optional)"
            for="webhook-secret"
            errors={errors.secret}
            hint={channel?.hasSecret
              ? "A secret is stored. Leave blank to keep it."
              : "Stored encrypted, never shown again."}
          >
            <Input
              id="webhook-secret"
              name="secret"
              type="password"
              autocomplete="new-password"
            />
          </FormField>
          <p class="text-muted-foreground text-xs break-words">
            The body is {"{source, title, message, sentAt}"}. With a secret, the
            header x-kept-signature carries sha256=&lt;HMAC-SHA256 of the
            body&gt;.
          </p>
        {:else}
          <FormField label="Send to" for="email-to" errors={errors.to}>
            <Input
              id="email-to"
              name="to"
              type="email"
              required
              value={channel?.fields.to ?? ""}
            />
          </FormField>
        {/if}
        {#if dialogKind !== "email" && (channel?.needsReentry || channel?.hasSecret)}
          <label class="flex min-h-10 items-center gap-2 text-sm">
            <input type="checkbox" name="removeSecret" />
            Remove the saved secret instead of entering it again
          </label>
        {/if}
        <FormAlert message={formError(errors)} />
        <Button
          type="submit"
          disabled={pending === dialogKind}
          class="justify-self-start"
        >
          {#if pending === dialogKind}<Spinner />Saving…{:else}{channel
              ? "Save changes"
              : "Add channel"}{/if}
        </Button>
      </form>
    {/if}

    {#if channel}
      <div class="grid gap-3 border-t pt-4">
        <form
          method="POST"
          action="?/toggleChannel"
          bind:this={toggleForm}
          class="flex min-h-10 items-center gap-3"
          use:enhance={channelHandler(dialogKind)}
        >
          <input type="hidden" name="kind" value={dialogKind} />
          <input
            type="hidden"
            name="enabled"
            value={String(!channel.enabled)}
          />
          <Switch
            id="enabled-{dialogKind}"
            checked={channel.enabled}
            onCheckedChange={() => toggleForm?.requestSubmit()}
          />
          <Label for="enabled-{dialogKind}">Send messages here</Label>
        </form>
        <div class="flex flex-wrap items-center gap-2">
          {#if !locked}
            <form
              method="POST"
              action="?/testChannel"
              use:enhance={() => {
                pending = `test-${dialogKind}`;
                return async ({ result, update }) => {
                  pending = null;
                  if (
                    result.type === "success" &&
                    result.data &&
                    "result" in result.data
                  ) {
                    const r = result.data.result as
                      { ok: true } | { ok: false; reason: string };
                    if (r.ok) toast.success("Test message sent.");
                    else toast.error(r.reason);
                  }
                  await update({ navigate: false });
                };
              }}
            >
              <input type="hidden" name="kind" value={dialogKind} />
              <Button
                type="submit"
                variant="outline"
                disabled={pending === `test-${dialogKind}` ||
                  channel.needsReentry}
              >
                {#if pending === `test-${dialogKind}`}<Spinner
                  />Sending…{:else}Send test{/if}
              </Button>
            </form>
          {/if}
          <Button
            type="button"
            variant="ghost"
            class="text-destructive hover:text-destructive ms-auto"
            onclick={() => {
              dialogOpen = false;
              removeOpen = true;
            }}
          >
            Remove
          </Button>
        </div>
        <dl
          class="grid grid-cols-[max-content_minmax(0,1fr)] gap-x-4 gap-y-1 text-xs"
          aria-label="Delivery status"
        >
          <dt class="text-muted-foreground">Last delivery</dt>
          <dd>
            {#if channel.lastSuccessAt}
              <LocalTime ms={channel.lastSuccessAt} />
            {:else}
              Never
            {/if}
          </dd>
          {#if channel.lastError && channel.lastErrorAt}
            <dt class="text-muted-foreground">Last error</dt>
            <dd class="text-destructive min-w-0 break-words">
              {channel.lastError}
              (<LocalTime ms={channel.lastErrorAt} />)
            </dd>
          {/if}
        </dl>
      </div>
    {/if}
  </Dialog.Content>
</Dialog.Root>

<ConfirmActionDialog
  bind:open={removeOpen}
  title="Remove {CHANNEL_LABELS[dialogKind]}?"
  description="Kept forgets its settings and stops sending messages there."
  action="?/deleteChannel"
  fields={{ kind: dialogKind }}
  confirmLabel="Remove"
  successMessage="Removed."
/>
