<script lang="ts">
  import { enhance } from "$app/forms";
  import { resolve } from "$app/paths";
  import PlusIcon from "@lucide/svelte/icons/plus";
  import BanIcon from "@lucide/svelte/icons/ban";
  import PencilIcon from "@lucide/svelte/icons/pencil";
  import EyeOffIcon from "@lucide/svelte/icons/eye-off";
  import EllipsisIcon from "@lucide/svelte/icons/ellipsis";
  import HistoryIcon from "@lucide/svelte/icons/history";
  import {
    API_SCOPE_LABELS,
    HIDDEN_FIELD_LABELS,
    type ApiScope,
    type HiddenField,
  } from "$lib/api-tokens";
  import { categoryLabel } from "$lib/category-types";
  import {
    fieldErrors,
    formError,
    hasError,
    type FormErrors,
  } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import { usePreferences } from "$lib/preferences.svelte";
  import AccessFields from "$lib/components/app/access-fields.svelte";
  import HiddenFieldsFieldset from "$lib/components/app/hidden-fields.svelte";
  import * as Card from "$lib/components/ui/card/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu/index.js";
  import * as Field from "$lib/components/ui/field/index.js";
  import { Badge } from "$lib/components/ui/badge/index.js";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Spinner } from "$lib/components/ui/spinner/index.js";
  import AdminConfirmFields from "$lib/components/app/admin-confirm-fields.svelte";
  import Disclosure from "$lib/components/app/disclosure.svelte";
  import FormAlert from "$lib/components/app/form-alert.svelte";
  import LocalTime from "$lib/components/app/local-time.svelte";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import ConfirmActionDialog from "$lib/components/ConfirmActionDialog.svelte";
  import TokenSecret from "./token-secret.svelte";
  import type { PageProps } from "./$types";

  let { data, form }: PageProps = $props();

  const prefs = usePreferences();
  const uid = $props.id();

  type Token = (typeof data.tokens)[number];
  type Connection = (typeof data.connections)[number];

  let createOpen = $state(false);
  let pending = $state(false);
  let errors = $state<NonNullable<FormErrors>>({});
  let scopes = $state<string[]>([]);
  let restrict = $state(false);
  let categoryIds = $state<string[]>([]);
  let restrictAccounts = $state(false);
  let accountIds = $state<string[]>([]);
  let hiddenFields = $state<HiddenField[]>([]);
  let secret = $state<{ name: string; token: string } | null>(null);
  let revokeTarget = $state<Token | null>(null);
  let revokeOpen = $state(false);
  let revokeConnection = $state<Connection | null>(null);
  let revokeConnectionOpen = $state(false);
  let renameTarget = $state<Connection | null>(null);
  let renameOpen = $state(false);
  let renamePending = $state(false);
  let renameErrors = $state<NonNullable<FormErrors>>({});
  let hiddenTarget = $state<{
    kind: "token" | "connection";
    id: string;
    name: string;
    scopes: string[];
  } | null>(null);
  let hiddenOpen = $state(false);
  let hiddenPending = $state(false);
  let hiddenErrors = $state<NonNullable<FormErrors>>({});
  let hiddenChoice = $state<HiddenField[]>([]);

  const names = $derived(
    new Map(
      data.categories.map((c) => [c.id, categoryLabel(c, data.categories)]),
    ),
  );
  const accountNames = $derived(
    new Map(data.accounts.map((a) => [a.id, a.name])),
  );
  const failure = $derived(form && "values" in form ? form : null);
  // Without JavaScript the one-time token arrives as the form result.
  const shown = $derived(
    secret ??
      (form && "created" in form
        ? (form as { name: string; token: string })
        : null),
  );
  let dismissed = $state(false);

  function statusOf(
    credential: Token | Connection,
  ): "active" | "revoked" | "expired" {
    if (credential.revokedAt !== null) return "revoked";
    if (credential.expiresAt !== null && credential.expiresAt <= Date.now())
      return "expired";
    return "active";
  }

  type Entry =
    | { kind: "token"; credential: Token }
    | { kind: "connection"; credential: Connection };

  const tokens = $derived(
    data.tokens.map((credential): Entry => ({ kind: "token", credential })),
  );
  const connections = $derived(
    data.connections.map((credential): Entry => ({
      kind: "connection",
      credential,
    })),
  );
  const isActive = (entry: Entry) => statusOf(entry.credential) === "active";
  const inactive = $derived(
    [...tokens, ...connections].filter((e) => !isActive(e)),
  );
  const activeTokens = $derived(tokens.filter(isActive));
  const activeConnections = $derived(connections.filter(isActive));

  function openCreate() {
    errors = {};
    scopes = [];
    restrict = false;
    categoryIds = [];
    restrictAccounts = false;
    accountIds = [];
    hiddenFields = [];
    createOpen = true;
  }

  function openHidden(
    kind: "token" | "connection",
    credential: Token | Connection,
  ) {
    hiddenErrors = {};
    hiddenTarget = {
      kind,
      id: credential.id,
      name: credential.name,
      scopes: credential.scopes,
    };
    hiddenChoice = [...credential.hiddenFields];
    hiddenOpen = true;
  }
</script>

<svelte:head>
  <title>API tokens · Kept</title>
</svelte:head>

{#snippet row(entry: Entry)}
  {@const credential = entry.credential}
  {@const status = statusOf(credential)}
  <li class="grid gap-1 py-3 text-sm first:pt-0 last:pb-0">
    <div class="flex items-start gap-3">
      <div class="min-w-0 flex-1">
        <p class="flex flex-wrap items-center gap-2 font-medium">
          <span class="break-words">{credential.name}</span>
          {#if status !== "active"}
            <Badge variant="outline">
              {status === "revoked" ? "Revoked" : "Expired"}
            </Badge>
          {/if}
        </p>
        <p class="text-muted-foreground text-xs">
          {#if credential.lastUsedAt !== null}
            Last used <LocalTime ms={credential.lastUsedAt} />
          {:else}
            Never used
          {/if}
          {#if credential.expiresAt !== null}
            · {status === "active"
              ? "expires"
              : status === "expired"
                ? "expired"
                : "end date"}
            {prefs.date(
              new Date(credential.expiresAt).toISOString().slice(0, 10),
            )}
          {/if}
        </p>
      </div>
      <DropdownMenu.Root>
        <DropdownMenu.Trigger>
          {#snippet child({ props })}
            <Button
              {...props}
              variant="ghost"
              size="icon"
              aria-label="Actions for {credential.name}"
            >
              <EllipsisIcon />
            </Button>
          {/snippet}
        </DropdownMenu.Trigger>
        <DropdownMenu.Content align="end">
          <DropdownMenu.Item>
            {#snippet child({ props })}
              <a
                {...props}
                href="{resolve(
                  '/(app)/settings/changes',
                )}?token={credential.id}"
              >
                <HistoryIcon /> See what it changed
              </a>
            {/snippet}
          </DropdownMenu.Item>
          {#if entry.kind === "connection"}
            <DropdownMenu.Item
              onSelect={() => {
                renameErrors = {};
                renameTarget = entry.credential;
                renameOpen = true;
              }}
            >
              <PencilIcon /> Rename
            </DropdownMenu.Item>
          {/if}
          {#if status === "active"}
            <DropdownMenu.Item
              onSelect={() => openHidden(entry.kind, credential)}
            >
              <EyeOffIcon /> What it must not see
            </DropdownMenu.Item>
            <DropdownMenu.Separator />
            <DropdownMenu.Item
              variant="destructive"
              onSelect={() => {
                if (entry.kind === "token") {
                  revokeTarget = entry.credential;
                  revokeOpen = true;
                } else {
                  revokeConnection = entry.credential;
                  revokeConnectionOpen = true;
                }
              }}
            >
              <BanIcon /> Revoke
            </DropdownMenu.Item>
          {/if}
        </DropdownMenu.Content>
      </DropdownMenu.Root>
    </div>

    <Disclosure title="Details">
      <dl
        class="grid grid-cols-[max-content_minmax(0,1fr)] gap-x-4 gap-y-1.5 pb-1"
      >
        <dt class="text-muted-foreground">Can</dt>
        <dd class="min-w-0">
          <ul class="grid gap-0.5">
            {#each credential.scopes as scope (scope)}
              <li>{API_SCOPE_LABELS[scope as ApiScope] ?? scope}</li>
            {/each}
          </ul>
        </dd>
        <dt class="text-muted-foreground">Categories</dt>
        <dd class="min-w-0 break-words">
          {#if credential.categoryIds === null}
            All
          {:else}
            {credential.categoryIds
              .map((id) => names.get(id) ?? "Deleted category")
              .join(", ")}
          {/if}
        </dd>
        <dt class="text-muted-foreground">Accounts</dt>
        <dd class="min-w-0 break-words">
          {#if credential.accountIds === null}
            All
          {:else}
            {credential.accountIds
              .map((id) => accountNames.get(id) ?? "Deleted account")
              .join(", ")}
          {/if}
        </dd>
        <dt class="text-muted-foreground">Must not see</dt>
        <dd class="min-w-0">
          {#if credential.hiddenFields.length === 0}
            Nothing hidden
          {:else}
            {credential.hiddenFields
              .map((field) => HIDDEN_FIELD_LABELS[field].title)
              .join(", ")}
          {/if}
        </dd>
        <dt class="text-muted-foreground">
          {entry.kind === "token" ? "Created" : "Connected"}
        </dt>
        <dd><LocalTime ms={credential.createdAt} /></dd>
        {#if entry.kind === "token"}
          <dt class="text-muted-foreground">Starts with</dt>
          <dd class="font-mono text-xs break-all">
            {entry.credential.prefix}…
          </dd>
        {/if}
      </dl>
    </Disclosure>
  </li>
{/snippet}

<PageHeader
  title="API tokens"
  description="Let another app or AI assistant use your data. You choose what it may do and see."
  class="mb-6"
>
  {#snippet actions()}
    <Button type="button" onclick={openCreate}>
      <PlusIcon /> Create token
    </Button>
  {/snippet}
</PageHeader>

<div class="grid grid-cols-[minmax(0,1fr)] gap-4">
  {#if shown && !dismissed}
    <TokenSecret
      name={shown.name}
      secret={shown.token}
      ondismiss={() => {
        dismissed = true;
        secret = null;
      }}
    />
  {/if}

  <Card.Root>
    <Card.Header>
      <Card.Title>Tokens</Card.Title>
    </Card.Header>
    <Card.Content>
      {#if activeTokens.length === 0}
        <p class="text-muted-foreground text-sm">No active tokens.</p>
      {:else}
        <ul class="divide-y">
          {#each activeTokens as entry (entry.credential.id)}
            {@render row(entry)}
          {/each}
        </ul>
      {/if}
    </Card.Content>
  </Card.Root>

  {#if activeConnections.length > 0}
    <Card.Root>
      <Card.Header>
        <Card.Title>Connected apps</Card.Title>
        <Card.Description>Apps you signed in to.</Card.Description>
      </Card.Header>
      <Card.Content>
        <ul class="divide-y">
          {#each activeConnections as entry (entry.credential.id)}
            {@render row(entry)}
          {/each}
        </ul>
      </Card.Content>
    </Card.Root>
  {/if}

  {#if inactive.length > 0}
    <Disclosure title="Revoked and expired ({inactive.length})">
      <Card.Root>
        <Card.Content>
          <ul class="divide-y">
            {#each inactive as entry (entry.credential.id)}
              {@render row(entry)}
            {/each}
          </ul>
        </Card.Content>
      </Card.Root>
    </Disclosure>
  {/if}

  <Disclosure title="How to connect">
    <ul class="text-muted-foreground grid list-disc gap-2 ps-5 text-sm">
      <li>
        Another app: create a token and use it on
        <code class="text-xs break-all">/api/external/v1/</code>.
      </li>
      <li>
        An AI assistant: add <code class="text-xs">/api/mcp</code> as an MCP server.
        Paste a token, or sign in when it asks; it then appears under Connected apps.
      </li>
      <li>
        Neither ever gets access to your login or settings. You can revoke
        access at any time, and changes are listed in the change log.
      </li>
    </ul>
  </Disclosure>
</div>

<Dialog.Root bind:open={createOpen}>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
    <Dialog.Header>
      <Dialog.Title>Create API token</Dialog.Title>
      <Dialog.Description>
        The token is shown once, right after you create it.
      </Dialog.Description>
    </Dialog.Header>
    <form
      method="POST"
      action="?/create"
      class="grid gap-4"
      use:enhance={submitHandler({
        setPending: (v) => (pending = v),
        setErrors: (e) => (errors = e),
        knownFields: [
          "name",
          "scopes",
          "categoryIds",
          "accountIds",
          "hiddenFields",
          "expires",
          "adminPassword",
          "adminCode",
        ],
        onSuccessData: (d) => {
          if (d && typeof d.token === "string") {
            secret = { name: String(d.name ?? ""), token: d.token };
            dismissed = false;
            createOpen = false;
          }
        },
      })}
    >
      <FormAlert message={formError(errors) ?? formError(failure?.errors)} />
      <Field.Group>
        <Field.Field>
          <Field.Label for="{uid}-name">Name</Field.Label>
          <Input
            id="{uid}-name"
            name="name"
            required
            maxlength={64}
            autocomplete="off"
            placeholder="Home app"
            value={failure?.values?.name ?? ""}
            aria-invalid={hasError(errors, "name")}
          />
          <Field.Error errors={fieldErrors(errors, "name")} />
        </Field.Field>

        <AccessFields
          idPrefix={uid}
          scopeGroups={data.scopeGroups}
          scopeConflicts={data.scopeConflicts}
          categories={data.categories}
          accounts={data.accounts}
          {errors}
          expires={failure?.values?.expires ?? ""}
          bind:scopes
          bind:restrict
          bind:categoryIds
          bind:restrictAccounts
          bind:accountIds
          bind:hiddenFields
        />

        <AdminConfirmFields
          idPrefix={uid}
          mode={data.confirmMode}
          {errors}
          description="Confirm it is you before creating a token."
        />
      </Field.Group>
      <Dialog.Footer>
        <Button
          type="button"
          variant="outline"
          onclick={() => (createOpen = false)}
        >
          Cancel
        </Button>
        <Button type="submit" disabled={pending}>
          {#if pending}<Spinner />Creating…{:else}Create token{/if}
        </Button>
      </Dialog.Footer>
    </form>
  </Dialog.Content>
</Dialog.Root>

<Dialog.Root bind:open={hiddenOpen}>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
    <Dialog.Header>
      <Dialog.Title>
        What "{hiddenTarget?.name ?? ""}" must not see
      </Dialog.Title>
      <Dialog.Description>
        Takes effect on its next request. To change its permissions, create a
        new one.
      </Dialog.Description>
    </Dialog.Header>
    <form
      method="POST"
      action={hiddenTarget?.kind === "connection"
        ? "?/updateConnectionHidden"
        : "?/updateHidden"}
      class="grid gap-4"
      use:enhance={submitHandler({
        setPending: (v) => (hiddenPending = v),
        setErrors: (e) => (hiddenErrors = e),
        knownFields: ["hiddenFields"],
        successMessage: "Saved.",
        onSuccess: () => (hiddenOpen = false),
      })}
    >
      <FormAlert message={formError(hiddenErrors)} />
      <input
        type="hidden"
        name={hiddenTarget?.kind === "connection" ? "connectionId" : "tokenId"}
        value={hiddenTarget?.id ?? ""}
      />
      <HiddenFieldsFieldset
        idPrefix="{uid}-edit"
        bind:hiddenFields={hiddenChoice}
        scopes={hiddenTarget?.scopes ?? []}
        scopeConflicts={data.scopeConflicts}
        errors={hiddenErrors}
        lockConflicts
      />
      <Dialog.Footer>
        <Button
          type="button"
          variant="outline"
          onclick={() => (hiddenOpen = false)}
        >
          Cancel
        </Button>
        <Button type="submit" disabled={hiddenPending}>
          {#if hiddenPending}<Spinner />Saving…{:else}Save{/if}
        </Button>
      </Dialog.Footer>
    </form>
  </Dialog.Content>
</Dialog.Root>

<Dialog.Root bind:open={renameOpen}>
  <Dialog.Content class="sm:max-w-md">
    <Dialog.Header>
      <Dialog.Title>Rename app</Dialog.Title>
      <Dialog.Description>
        The name is shown here and in the change log from now on. Entries
        already written keep the name they were made under.
      </Dialog.Description>
    </Dialog.Header>
    <form
      method="POST"
      action="?/renameConnection"
      class="grid gap-4"
      use:enhance={submitHandler({
        setPending: (v) => (renamePending = v),
        setErrors: (e) => (renameErrors = e),
        knownFields: ["name"],
        successMessage: "App renamed.",
        onSuccess: () => (renameOpen = false),
      })}
    >
      <FormAlert message={formError(renameErrors)} />
      <input type="hidden" name="connectionId" value={renameTarget?.id ?? ""} />
      <Field.Field>
        <Field.Label for="{uid}-rename">Name</Field.Label>
        <Input
          id="{uid}-rename"
          name="name"
          required
          maxlength={200}
          autocomplete="off"
          value={renameTarget?.name ?? ""}
          aria-invalid={hasError(renameErrors, "name")}
        />
        <Field.Error errors={fieldErrors(renameErrors, "name")} />
      </Field.Field>
      <Dialog.Footer>
        <Button
          type="button"
          variant="outline"
          onclick={() => (renameOpen = false)}
        >
          Cancel
        </Button>
        <Button type="submit" disabled={renamePending}>
          {#if renamePending}<Spinner />Saving…{:else}Save{/if}
        </Button>
      </Dialog.Footer>
    </form>
  </Dialog.Content>
</Dialog.Root>

<ConfirmActionDialog
  bind:open={revokeOpen}
  title={`Revoke "${revokeTarget?.name ?? ""}"?`}
  description="The token stops working immediately. Apps using it get an error until you give them a new one. This cannot be undone."
  action="?/revoke"
  fields={{ tokenId: revokeTarget?.id ?? "" }}
  confirmLabel="Revoke token"
  successMessage="Token revoked."
/>

<ConfirmActionDialog
  bind:open={revokeConnectionOpen}
  title={`Revoke "${revokeConnection?.name ?? ""}"?`}
  description="The app is signed out immediately and can no longer reach your data. It has to ask for your permission again to connect. This cannot be undone."
  action="?/revokeConnection"
  fields={{ connectionId: revokeConnection?.id ?? "" }}
  confirmLabel="Revoke app"
  successMessage="App revoked."
/>
