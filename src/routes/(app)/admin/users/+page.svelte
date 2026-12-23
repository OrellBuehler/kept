<script lang="ts">
  import PageHeader from "$lib/components/app/page-header.svelte";
  import { enhance } from "$app/forms";
  import { refreshAll } from "$app/navigation";
  import { toast } from "svelte-sonner";
  import UserPlusIcon from "@lucide/svelte/icons/user-plus";
  import Trash2Icon from "@lucide/svelte/icons/trash-2";
  import ShieldOffIcon from "@lucide/svelte/icons/shield-off";
  import KeyRoundIcon from "@lucide/svelte/icons/key-round";
  import EllipsisIcon from "@lucide/svelte/icons/ellipsis";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";
  import * as AlertDialog from "$lib/components/ui/alert-dialog/index.js";
  import * as Field from "$lib/components/ui/field/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import {
    NativeSelect,
    NativeSelectOption,
  } from "$lib/components/ui/native-select/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Button, buttonVariants } from "$lib/components/ui/button/index.js";
  import { Badge } from "$lib/components/ui/badge/index.js";
  import { Spinner } from "$lib/components/ui/spinner/index.js";
  import FormAlert from "$lib/components/app/form-alert.svelte";
  import AdminConfirmFields from "$lib/components/app/admin-confirm-fields.svelte";
  import CopyButton from "$lib/components/app/copy-button.svelte";
  import LocalTime from "$lib/components/app/local-time.svelte";
  import Disclosure from "$lib/components/app/disclosure.svelte";
  import { usePreferences } from "$lib/preferences.svelte";
  import { fieldErrors, formError, hasError } from "$lib/form-errors";
  import type { PageProps } from "./$types";

  let { data, form }: PageProps = $props();

  const prefs = usePreferences();
  const me = $derived(data.user.id);

  let addOpen = $state(false);
  let adding = $state(false);
  let deleteTarget = $state<(typeof data.users)[number] | null>(null);
  let deleting = $state(false);
  let lastTarget = $state<(typeof data.users)[number] | null>(null);
  let resetTarget = $state<(typeof data.users)[number] | null>(null);
  let resetting = $state(false);
  let lastReset = $state<(typeof data.users)[number] | null>(null);
  let passwordTarget = $state<(typeof data.users)[number] | null>(null);
  let passwordResetting = $state(false);
  let lastPassword = $state<(typeof data.users)[number] | null>(null);
  let temporaryPassword = $state<string | null>(null);
  let confirmError = $state<string | undefined>();
  const ACTION_LABELS: Record<string, string> = {
    user_create: "Created user",
    user_delete: "Deleted user",
    user_reset_two_factor: "Reset two-factor",
    user_reset_password: "Reset password",
    backup_download: "Downloaded backup",
    backup_link_issued: "Issued backup link",
    admin_confirm_failed: "Failed confirmation",
    admin_confirm_rate_limited: "Confirmation rate limited",
  };

  const createFailure = $derived(form && "values" in form ? form : null);
  const formatDate = (d: Date) => prefs.date(d.toISOString().slice(0, 10));
</script>

<svelte:head>
  <title>Users · Kept</title>
</svelte:head>

<PageHeader title="Users" description="People who can sign in." class="mb-6">
  {#snippet actions()}
    <Button onclick={() => (addOpen = true)}>
      <UserPlusIcon />
      Add user
    </Button>
  {/snippet}
</PageHeader>

<div class="grid grid-cols-[minmax(0,1fr)] gap-4">
  <Card.Root class="py-0">
    <Card.Content class="px-0">
      <ul class="divide-y">
        {#each data.users as user (user.id)}
          {@const canDelete = user.id !== me}
          <li class="flex items-center gap-3 px-4 py-3">
            <div class="min-w-0 flex-1">
              <p class="flex min-w-0 items-center gap-2">
                <span class="truncate font-medium">{user.username}</span>
                {#if user.role === "admin"}
                  <Badge variant="secondary">Admin</Badge>
                {/if}
              </p>
              <p class="text-muted-foreground truncate text-sm">
                {[user.displayName, `Added ${formatDate(user.createdAt)}`]
                  .filter(Boolean)
                  .join(" · ")}
              </p>
            </div>
            {#if user.twoFactor || canDelete}
              <DropdownMenu.Root>
                <DropdownMenu.Trigger
                  class={buttonVariants({
                    variant: "ghost",
                    size: "icon-lg",
                  })}
                  aria-label={`More actions for ${user.username}`}
                >
                  <EllipsisIcon />
                </DropdownMenu.Trigger>
                <DropdownMenu.Content align="end" class="w-56">
                  {#if user.id !== me}
                    <DropdownMenu.Item
                      onSelect={() => {
                        confirmError = undefined;
                        temporaryPassword = null;
                        passwordTarget = lastPassword = user;
                      }}
                    >
                      <KeyRoundIcon /> Reset password
                    </DropdownMenu.Item>
                  {/if}
                  {#if user.twoFactor}
                    <DropdownMenu.Item
                      onSelect={() => {
                        confirmError = undefined;
                        resetTarget = lastReset = user;
                      }}
                    >
                      <ShieldOffIcon /> Reset two-factor
                    </DropdownMenu.Item>
                  {/if}
                  {#if canDelete}
                    <DropdownMenu.Item
                      variant="destructive"
                      onSelect={() => {
                        confirmError = undefined;
                        deleteTarget = lastTarget = user;
                      }}
                    >
                      <Trash2Icon /> Delete user
                    </DropdownMenu.Item>
                  {/if}
                </DropdownMenu.Content>
              </DropdownMenu.Root>
            {/if}
          </li>
        {/each}
      </ul>
    </Card.Content>
  </Card.Root>

  <Card.Root>
    <Card.Content>
      <Disclosure title="Recent admin activity">
        {#if data.audit.length === 0}
          <p class="text-muted-foreground text-sm">Nothing recorded yet.</p>
        {:else}
          <ul class="divide-y">
            {#each data.audit as entry (entry.id)}
              <li class="py-2 text-sm break-words">
                <p>
                  {ACTION_LABELS[entry.action] ?? entry.action}
                  {#if entry.targetUsername}
                    <span class="font-medium">{entry.targetUsername}</span>
                  {/if}
                  {#if entry.details}
                    <span class="text-muted-foreground text-xs">
                      ({entry.details})
                    </span>
                  {/if}
                </p>
                <p class="text-muted-foreground text-xs">
                  {entry.actorUsername} ·
                  <LocalTime ms={entry.createdAt.getTime()} />
                </p>
              </li>
            {/each}
          </ul>
        {/if}
      </Disclosure>
    </Card.Content>
  </Card.Root>
</div>

<Dialog.Root bind:open={addOpen}>
  <Dialog.Content class="sm:max-w-md">
    <Dialog.Header>
      <Dialog.Title>Add user</Dialog.Title>
      <Dialog.Description>
        The new user can change the password after signing in.
      </Dialog.Description>
    </Dialog.Header>
    <form
      method="POST"
      action="?/create"
      class="flex flex-col gap-4"
      use:enhance={() => {
        adding = true;
        return async ({ result, update }) => {
          await update({ reset: result.type === "success", navigate: false });
          adding = false;
          if (result.type === "success") {
            addOpen = false;
            toast.success(`Added user ${result.data?.username ?? ""}`.trim());
          } else if (result.type === "error") {
            toast.error("Could not add the user. Please try again.");
          }
        };
      }}
    >
      <FormAlert message={formError(createFailure?.errors)} />
      <Field.Group>
        <Field.Field>
          <Field.Label for="new-username">Username</Field.Label>
          <Input
            id="new-username"
            name="username"
            autocomplete="off"
            autocapitalize="none"
            spellcheck={false}
            required
            value={createFailure?.values?.username ?? ""}
            aria-invalid={hasError(createFailure?.errors, "username")}
          />
          <Field.Error
            errors={fieldErrors(createFailure?.errors, "username")}
          />
        </Field.Field>
        <Field.Field>
          <Field.Label for="new-displayName">
            Display name <span class="text-muted-foreground">(optional)</span>
          </Field.Label>
          <Input
            id="new-displayName"
            name="displayName"
            autocomplete="off"
            value={createFailure?.values?.displayName ?? ""}
            aria-invalid={hasError(createFailure?.errors, "displayName")}
          />
          <Field.Error
            errors={fieldErrors(createFailure?.errors, "displayName")}
          />
        </Field.Field>
        <Field.Field>
          <Field.Label for="new-password">Password</Field.Label>
          <Input
            id="new-password"
            name="password"
            type="password"
            autocomplete="new-password"
            required
            minlength={10}
            aria-invalid={hasError(createFailure?.errors, "password")}
          />
          <Field.Description>At least 10 characters.</Field.Description>
          <Field.Error
            errors={fieldErrors(createFailure?.errors, "password")}
          />
        </Field.Field>
        <Field.Field>
          <Field.Label for="new-role">Role</Field.Label>
          <NativeSelect
            id="new-role"
            name="role"
            class="w-full"
            value={createFailure?.values?.role ?? "member"}
          >
            <NativeSelectOption value="member">Member</NativeSelectOption>
            <NativeSelectOption value="admin">Admin</NativeSelectOption>
          </NativeSelect>
          <Field.Error errors={fieldErrors(createFailure?.errors, "role")} />
        </Field.Field>
        <AdminConfirmFields
          idPrefix="new"
          mode={data.confirmMode}
          errors={createFailure?.errors}
          description="Confirm it is you before adding a user."
        />
      </Field.Group>
      <Dialog.Footer>
        <Button
          type="button"
          variant="outline"
          onclick={() => (addOpen = false)}
        >
          Cancel
        </Button>
        <Button type="submit" disabled={adding}>
          {#if adding}<Spinner />Adding…{:else}Add user{/if}
        </Button>
      </Dialog.Footer>
    </form>
  </Dialog.Content>
</Dialog.Root>

<AlertDialog.Root
  open={deleteTarget !== null}
  onOpenChange={(o) => {
    if (!o && !deleting) deleteTarget = null;
  }}
>
  <AlertDialog.Content>
    <AlertDialog.Header>
      <AlertDialog.Title>Delete {lastTarget?.username}?</AlertDialog.Title>
      <AlertDialog.Description>
        This permanently removes the user and signs them out everywhere. This
        cannot be undone.
      </AlertDialog.Description>
    </AlertDialog.Header>
    <form
      method="POST"
      action="?/delete"
      class="flex flex-col gap-4"
      use:enhance={() => {
        deleting = true;
        confirmError = undefined;
        const name = lastTarget?.username;
        return async ({ result, update }) => {
          await update({ navigate: false });
          deleting = false;
          if (result.type === "success") {
            toast.success(`Deleted user ${name ?? ""}`.trim());
            deleteTarget = null;
          } else if (result.type === "failure") {
            const errors = result.data?.errors as
              Record<string, string[]> | undefined;
            confirmError =
              errors?.adminPassword?.[0] ??
              errors?.adminCode?.[0] ??
              errors?.form?.[0] ??
              "Could not delete the user.";
          } else if (result.type === "error") {
            toast.error("Could not delete the user. Please try again.");
            deleteTarget = null;
          }
        };
      }}
    >
      <input type="hidden" name="userId" value={lastTarget?.id ?? ""} />
      <FormAlert message={confirmError} />
      <AdminConfirmFields
        idPrefix="delete"
        mode={data.confirmMode}
        errors={undefined}
      />
      <AlertDialog.Footer>
        <AlertDialog.Cancel type="button" disabled={deleting}>
          Cancel
        </AlertDialog.Cancel>
        <Button type="submit" variant="destructive" disabled={deleting}>
          {#if deleting}<Spinner />Deleting…{:else}Delete user{/if}
        </Button>
      </AlertDialog.Footer>
    </form>
  </AlertDialog.Content>
</AlertDialog.Root>

<AlertDialog.Root
  open={resetTarget !== null}
  onOpenChange={(o) => {
    if (!o && !resetting) resetTarget = null;
  }}
>
  <AlertDialog.Content>
    <AlertDialog.Header>
      <AlertDialog.Title>
        Reset two-factor for {lastReset?.username}?
      </AlertDialog.Title>
      <AlertDialog.Description>
        Removes their authenticator app and passkeys and signs them out
        everywhere. Use it when they lost their device.
      </AlertDialog.Description>
    </AlertDialog.Header>
    <form
      method="POST"
      action="?/resetTwoFactor"
      class="flex flex-col gap-4"
      use:enhance={() => {
        resetting = true;
        confirmError = undefined;
        const name = lastReset?.username;
        return async ({ result, update }) => {
          await update({ navigate: false });
          resetting = false;
          if (result.type === "success") {
            toast.success(`Reset two-factor for ${name ?? ""}`.trim());
            resetTarget = null;
          } else if (result.type === "failure") {
            const errors = result.data?.errors as
              Record<string, string[]> | undefined;
            confirmError =
              errors?.adminPassword?.[0] ??
              errors?.adminCode?.[0] ??
              errors?.form?.[0] ??
              "Could not reset two-factor authentication.";
          } else if (result.type === "error") {
            toast.error("Could not reset two-factor authentication.");
            resetTarget = null;
          }
        };
      }}
    >
      <input type="hidden" name="userId" value={lastReset?.id ?? ""} />
      <FormAlert message={confirmError} />
      <AdminConfirmFields
        idPrefix="reset"
        mode={data.confirmMode}
        errors={undefined}
      />
      <AlertDialog.Footer>
        <AlertDialog.Cancel type="button" disabled={resetting}>
          Cancel
        </AlertDialog.Cancel>
        <Button type="submit" variant="destructive" disabled={resetting}>
          {#if resetting}<Spinner />Resetting…{:else}Reset two-factor{/if}
        </Button>
      </AlertDialog.Footer>
    </form>
  </AlertDialog.Content>
</AlertDialog.Root>

<AlertDialog.Root
  open={passwordTarget !== null}
  onOpenChange={(o) => {
    if (!o && !passwordResetting) {
      passwordTarget = null;
      temporaryPassword = null;
    }
  }}
>
  <AlertDialog.Content>
    {#if temporaryPassword}
      <AlertDialog.Header>
        <AlertDialog.Title>
          Temporary password for {lastPassword?.username}
        </AlertDialog.Title>
        <AlertDialog.Description>
          Copy it now, it is not shown again. Give it to them and ask them to
          change it under Settings > Account after signing in.
        </AlertDialog.Description>
      </AlertDialog.Header>
      <code
        class="bg-muted block rounded-md border px-3 py-2 text-center font-mono text-base break-all select-all"
      >
        {temporaryPassword}
      </code>
      <AlertDialog.Footer>
        <CopyButton
          value={temporaryPassword}
          label="Copy password"
          copiedMessage="Password copied"
        />
        <Button
          type="button"
          onclick={() => {
            passwordTarget = null;
            temporaryPassword = null;
          }}
        >
          Done
        </Button>
      </AlertDialog.Footer>
    {:else}
      <AlertDialog.Header>
        <AlertDialog.Title>
          Reset password for {lastPassword?.username}?
        </AlertDialog.Title>
        <AlertDialog.Description>
          Their password is replaced by a temporary one and they are signed out
          on every device. Two-factor, API tokens and connected apps stay.
        </AlertDialog.Description>
      </AlertDialog.Header>
      <form
        method="POST"
        action="?/resetPassword"
        class="flex flex-col gap-4"
        use:enhance={() => {
          passwordResetting = true;
          confirmError = undefined;
          return async ({ result }) => {
            // Not update(): the password stays in this dialog only.
            passwordResetting = false;
            if (result.type === "success") {
              temporaryPassword = String(result.data?.temporaryPassword ?? "");
              await refreshAll();
            } else if (result.type === "failure") {
              const errors = result.data?.errors as
                Record<string, string[]> | undefined;
              confirmError =
                errors?.adminPassword?.[0] ??
                errors?.adminCode?.[0] ??
                errors?.form?.[0] ??
                "Could not reset the password.";
            } else {
              toast.error("Could not reset the password. Please try again.");
              passwordTarget = null;
            }
          };
        }}
      >
        <input type="hidden" name="userId" value={lastPassword?.id ?? ""} />
        <FormAlert message={confirmError} />
        <AdminConfirmFields
          idPrefix="password-reset"
          mode={data.confirmMode}
          errors={undefined}
        />
        <AlertDialog.Footer>
          <AlertDialog.Cancel type="button" disabled={passwordResetting}>
            Cancel
          </AlertDialog.Cancel>
          <Button
            type="submit"
            variant="destructive"
            disabled={passwordResetting}
          >
            {#if passwordResetting}<Spinner />Resetting…{:else}Reset password{/if}
          </Button>
        </AlertDialog.Footer>
      </form>
    {/if}
  </AlertDialog.Content>
</AlertDialog.Root>
