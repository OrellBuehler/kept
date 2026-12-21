<script lang="ts">
  import { tick } from "svelte";
  import { enhance } from "$app/forms";
  import { toast } from "svelte-sonner";
  import * as Card from "$lib/components/ui/card/index.js";
  import * as Field from "$lib/components/ui/field/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Spinner } from "$lib/components/ui/spinner/index.js";
  import FormAlert from "$lib/components/app/form-alert.svelte";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import { fieldErrors, formError, hasError } from "$lib/form-errors";
  import type { PageProps } from "./$types";

  let { data, form }: PageProps = $props();

  let open = $derived(!!form && "errors" in form);
  let pending = $state(false);
  let newPassword = $state("");
  let confirm = $state("");
  let touchedConfirm = $state(false);

  const mismatch = $derived(touchedConfirm && confirm !== newPassword);

  async function openForm() {
    open = true;
    await tick();
    document.getElementById("currentPassword")?.focus();
  }

  function closeForm() {
    open = false;
    newPassword = "";
    confirm = "";
    touchedConfirm = false;
  }
</script>

<svelte:head>
  <title>Account · Kept</title>
</svelte:head>

<PageHeader title="Account" class="mb-6" />

<div class="grid gap-4">
  <Card.Root>
    <Card.Content>
      <dl
        class="grid grid-cols-[max-content_minmax(0,1fr)] items-center gap-x-6 gap-y-3 text-sm"
      >
        <dt class="text-muted-foreground">Username</dt>
        <dd class="font-medium break-words">{data.user.username}</dd>
        {#if data.user.displayName}
          <dt class="text-muted-foreground">Display name</dt>
          <dd class="break-words">{data.user.displayName}</dd>
        {/if}
        <dt class="text-muted-foreground">Role</dt>
        <dd>{data.user.role === "admin" ? "Administrator" : "Member"}</dd>
      </dl>
    </Card.Content>
  </Card.Root>

  <Card.Root>
    <Card.Header>
      <Card.Title>Password</Card.Title>
      <Card.Description>
        Changing it signs out your other devices.
      </Card.Description>
      {#if !open}
        <Card.Action class="self-center">
          <Button variant="outline" onclick={openForm}>Change password</Button>
        </Card.Action>
      {/if}
    </Card.Header>
    {#if open}
      <Card.Content>
        <form
          method="POST"
          action="?/changePassword"
          class="flex flex-col gap-4"
          use:enhance={({ cancel }) => {
            touchedConfirm = true;
            if (confirm !== newPassword) {
              cancel();
              document.getElementById("confirm")?.focus();
              return;
            }
            pending = true;
            return async ({ result, update }) => {
              await update({ navigate: false });
              pending = false;
              if (result.type === "success") {
                closeForm();
                toast.success("Password changed.");
              } else if (result.type === "error") {
                toast.error("Something went wrong. Please try again.");
              }
            };
          }}
        >
          <FormAlert message={formError(form?.errors)} />
          <Field.Group>
            <Field.Field>
              <Field.Label for="currentPassword">Current password</Field.Label>
              <Input
                id="currentPassword"
                name="currentPassword"
                type="password"
                autocomplete="current-password"
                required
                aria-invalid={hasError(form?.errors, "currentPassword")}
              />
              <Field.Error
                errors={fieldErrors(form?.errors, "currentPassword")}
              />
            </Field.Field>
            <Field.Field>
              <Field.Label for="newPassword">New password</Field.Label>
              <Input
                id="newPassword"
                name="newPassword"
                type="password"
                autocomplete="new-password"
                required
                minlength={10}
                bind:value={newPassword}
                aria-invalid={hasError(form?.errors, "newPassword")}
              />
              <Field.Description>At least 10 characters.</Field.Description>
              <Field.Error errors={fieldErrors(form?.errors, "newPassword")} />
            </Field.Field>
            <Field.Field>
              <Field.Label for="confirm">Repeat new password</Field.Label>
              <Input
                id="confirm"
                type="password"
                autocomplete="new-password"
                required
                bind:value={confirm}
                onblur={() => (touchedConfirm = confirm.length > 0)}
                aria-invalid={mismatch}
                aria-describedby={mismatch ? "confirm-error" : undefined}
              />
              {#if mismatch}
                <Field.Error id="confirm-error">
                  Passwords do not match.
                </Field.Error>
              {/if}
            </Field.Field>
          </Field.Group>
          <div class="flex flex-wrap gap-2">
            <Button type="submit" disabled={pending}>
              {#if pending}<Spinner />Saving…{:else}Change password{/if}
            </Button>
            <Button type="button" variant="ghost" onclick={closeForm}>
              Cancel
            </Button>
          </div>
        </form>
      </Card.Content>
    {/if}
  </Card.Root>
</div>
