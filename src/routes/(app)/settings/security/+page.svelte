<script lang="ts">
  import { onMount, tick } from "svelte";
  import { enhance } from "$app/forms";
  import { refreshAll } from "$app/navigation";
  import {
    startAuthentication,
    startRegistration,
  } from "@simplewebauthn/browser";
  import { toast } from "svelte-sonner";
  import EllipsisIcon from "@lucide/svelte/icons/ellipsis";
  import KeyRoundIcon from "@lucide/svelte/icons/key-round";
  import PencilIcon from "@lucide/svelte/icons/pencil";
  import Trash2Icon from "@lucide/svelte/icons/trash-2";
  import * as Card from "$lib/components/ui/card/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu/index.js";
  import * as Field from "$lib/components/ui/field/index.js";
  import * as InputOTP from "$lib/components/ui/input-otp/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Badge } from "$lib/components/ui/badge/index.js";
  import { Spinner } from "$lib/components/ui/spinner/index.js";
  import FormAlert from "$lib/components/app/form-alert.svelte";
  import CopyButton from "$lib/components/app/copy-button.svelte";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import ConfirmActionDialog from "$lib/components/ConfirmActionDialog.svelte";
  import {
    fieldErrors,
    formError,
    hasError,
    type FormErrors,
  } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import type { PageProps } from "./$types";

  let { data, form }: PageProps = $props();

  let pending = $state<string | null>(null);
  let lastAction = $state<string | null>(null);
  let confirmCode = $state("");
  let shownCodes = $state<string[] | null>(null);
  let passkeyName = $state("");
  let passkeyBusy = $state(false);
  let passkeyError = $state<string | undefined>();
  let passkeysSupported = $state(true);
  onMount(() => (passkeysSupported = !!window.PublicKeyCredential));

  type Passkey = (typeof data.passkeys)[number];
  let totpOpen = $state(false);
  let passkeyOpen = $state(false);
  let renameTarget = $state<Passkey | null>(null);
  let renameOpen = $state(false);
  let renamePending = $state(false);
  let renameErrors = $state<NonNullable<FormErrors>>({});
  let removeTarget = $state<Passkey | null>(null);
  let removeOpen = $state(false);

  async function focus(id: string) {
    await tick();
    document.getElementById(id)?.focus();
  }

  async function openTotp() {
    totpOpen = true;
    await focus(data.status.totpEnabled ? "regen-password" : "start-password");
  }

  async function showCodes(codes: string[]) {
    shownCodes = codes;
    await tick();
    document
      .getElementById("recovery-codes")
      ?.scrollIntoView({ block: "center" });
  }

  async function openPasskey() {
    stepUpWithCode = false;
    passkeyOpen = true;
    await focus(data.reauthed ? "passkey-name" : "stepup-password");
  }

  function startRename(passkey: Passkey) {
    renameErrors = {};
    renameTarget = passkey;
    renameOpen = true;
  }

  function startRemove(passkey: Passkey) {
    if (!data.reauthed) {
      toast.info("Confirm it is you first, then remove the passkey.");
      void openPasskey();
      return;
    }
    removeTarget = passkey;
    removeOpen = true;
  }

  function confirmBeforeNewCodes() {
    toast.info("Confirm it is you first, then make new codes.");
    void openPasskey();
  }

  const errorsFor = (action: string) =>
    lastAction === action && form && "errors" in form ? form.errors : undefined;

  function submit(action: string, done?: string) {
    return () => {
      pending = action;
      lastAction = action;
      return async ({
        result,
        update,
      }: {
        result: { type: string; data?: Record<string, unknown> };
        update: (o?: { reset?: boolean; navigate?: boolean }) => Promise<void>;
      }) => {
        await update({ reset: result.type === "success", navigate: false });
        pending = null;
        if (result.type === "success") {
          const codes = result.data?.recoveryCodes;
          if (Array.isArray(codes)) void showCodes(codes as string[]);
          confirmCode = "";
          if (action !== "stepUp") totpOpen = false;
          if (done) toast.success(done);
        } else if (result.type === "error") {
          toast.error("Something went wrong. Please try again.");
        } else if (action === "renewRecoveryCodes") {
          // Most likely the five minutes are over: load that and ask again.
          await refreshAll();
          if (!data.reauthed) confirmBeforeNewCodes();
        }
      };
    };
  }

  // The "turn off" button posts the same form, so its errors are kept under it too.
  const totpErrors = $derived(errorsFor("regenerateRecoveryCodes"));

  const passkeyOnly = $derived(
    !data.status.totpEnabled && data.status.passkeyCount > 0,
  );
  let stepUpPassword = $state("");
  let stepUpWithCode = $state(false);

  async function confirmWithPasskey() {
    passkeyError = undefined;
    passkeyBusy = true;
    try {
      const headers = { "content-type": "application/json" };
      const optRes = await fetch("/api/auth/passkey/stepup/options", {
        method: "POST",
        headers,
        body: "{}",
      });
      if (!optRes.ok) throw new Error("Could not start confirmation.");
      const { options, challengeId } = await optRes.json();
      const credential = await startAuthentication({ optionsJSON: options });
      const res = await fetch("/api/auth/passkey/stepup/verify", {
        method: "POST",
        headers,
        body: JSON.stringify({
          challengeId,
          password: stepUpPassword,
          credential,
        }),
      });
      if (!res.ok) {
        const body = await res.json().catch(() => null);
        throw new Error(body?.message ?? "Confirmation failed.");
      }
      stepUpPassword = "";
      toast.success("Confirmed. You can change passkeys for 5 minutes.");
      await refreshAll();
    } catch (err) {
      passkeyError =
        err instanceof Error && err.name === "NotAllowedError"
          ? "Confirmation was cancelled."
          : err instanceof Error
            ? err.message
            : "Confirmation failed.";
    } finally {
      passkeyBusy = false;
    }
  }

  async function addPasskey() {
    passkeyError = undefined;
    passkeyBusy = true;
    try {
      const name = passkeyName.trim() || "Passkey";
      const headers = { "content-type": "application/json" };
      const optRes = await fetch("/api/auth/passkey/register/options", {
        method: "POST",
        headers,
        body: "{}",
      });
      if (!optRes.ok) throw new Error("Could not start passkey registration.");
      const { options, challengeId } = await optRes.json();
      const credential = await startRegistration({ optionsJSON: options });
      const res = await fetch("/api/auth/passkey/register/verify", {
        method: "POST",
        headers,
        body: JSON.stringify({ challengeId, name, credential }),
      });
      if (!res.ok) {
        const body = await res.json().catch(() => null);
        throw new Error(body?.message ?? "The passkey could not be verified.");
      }
      const { recoveryCodes } = await res.json();
      if (recoveryCodes) void showCodes(recoveryCodes);
      passkeyName = "";
      passkeyOpen = false;
      toast.success("Passkey added.");
      await refreshAll();
    } catch (err) {
      passkeyError =
        err instanceof Error && err.name === "NotAllowedError"
          ? "Passkey registration was cancelled."
          : err instanceof Error
            ? err.message
            : "Passkey registration failed.";
    } finally {
      passkeyBusy = false;
    }
  }
</script>

<svelte:head>
  <title>Security · Kept</title>
</svelte:head>

<PageHeader
  title="Security"
  description="Add a second check when you sign in."
  class="mb-6"
/>

<div class="grid gap-4">
  {#if shownCodes}
    <Card.Root id="recovery-codes" class="border-primary/40">
      <Card.Header>
        <Card.Title>Save your recovery codes</Card.Title>
        <Card.Description>
          They get you in if you lose your phone or your passkeys. Each works
          once, and they are shown only now. Older codes no longer work.
        </Card.Description>
      </Card.Header>
      <Card.Content class="flex flex-col gap-4">
        <ul class="grid gap-2 font-mono text-sm sm:grid-cols-2">
          {#each shownCodes as code (code)}<li>{code}</li>{/each}
        </ul>
        <div class="flex flex-wrap gap-2">
          <CopyButton value={shownCodes.join("\n")} label="Copy codes" />
          <Button variant="outline" onclick={() => (shownCodes = null)}>
            I have saved them
          </Button>
        </div>
      </Card.Content>
    </Card.Root>
  {/if}

  <Card.Root>
    <Card.Header>
      <Card.Title class="flex flex-wrap items-center gap-2">
        Authenticator app
        <Badge variant={data.status.totpEnabled ? "default" : "secondary"}>
          {data.status.totpEnabled ? "On" : "Off"}
        </Badge>
      </Card.Title>
      <Card.Description>
        {#if data.status.totpEnabled}
          {data.status.recoveryCodesRemaining}
          {data.status.recoveryCodesRemaining === 1
            ? "recovery code"
            : "recovery codes"} left.
          {#if data.status.recoveryCodesRemaining <= 2}
            <span class="text-destructive">Make new ones soon.</span>
          {/if}
        {:else}
          A code from your phone, asked after your password.
        {/if}
      </Card.Description>
      {#if !totpOpen && !data.enrolment}
        <Card.Action class="self-center">
          <Button variant="outline" onclick={openTotp}>
            {data.status.totpEnabled ? "Manage" : "Set up"}
          </Button>
        </Card.Action>
      {/if}
    </Card.Header>
    {#if data.enrolment}
      <Card.Content class="flex flex-col gap-4">
        <div class="flex flex-col items-center gap-3">
          <img
            src={data.enrolment.qr}
            alt="QR code for the authenticator app"
            width="224"
            height="224"
            class="rounded-md bg-white"
          />
          <p class="text-muted-foreground text-sm">
            Scan it, or type this key into the app:
          </p>
          <code class="bg-muted rounded px-2 py-1 text-sm break-all">
            {data.enrolment.secret}
          </code>
        </div>
        <form
          method="POST"
          action="?/confirmTotp"
          class="flex flex-col gap-3"
          use:enhance={submit("confirmTotp", "Authenticator app is on.")}
        >
          <FormAlert message={formError(errorsFor("confirmTotp"))} />
          <Field.Field>
            <Field.Label for="confirm-password">Password</Field.Label>
            <Input
              id="confirm-password"
              name="password"
              type="password"
              autocomplete="current-password"
              required
              aria-invalid={hasError(errorsFor("confirmTotp"), "password")}
            />
            <Field.Error
              errors={fieldErrors(errorsFor("confirmTotp"), "password")}
            />
          </Field.Field>
          <Field.Field>
            <Field.Label for="confirm-code">Code from the app</Field.Label>
            <InputOTP.Root
              id="confirm-code"
              maxlength={6}
              name="code"
              bind:value={confirmCode}
              inputmode="numeric"
              autocomplete="one-time-code"
            >
              {#snippet children({ cells })}
                <InputOTP.Group>
                  {#each cells as cell, i (i)}
                    <InputOTP.Slot {cell} />
                  {/each}
                </InputOTP.Group>
              {/snippet}
            </InputOTP.Root>
            <Field.Error
              errors={fieldErrors(errorsFor("confirmTotp"), "code")}
            />
          </Field.Field>
          <div class="flex flex-wrap gap-2">
            <Button
              type="submit"
              disabled={pending !== null || confirmCode.length < 6}
            >
              {#if pending === "confirmTotp"}<Spinner />{/if}
              Turn on
            </Button>
            <Button
              type="submit"
              variant="ghost"
              formaction="?/cancelTotp"
              formnovalidate
              disabled={pending !== null}
            >
              Cancel
            </Button>
          </div>
        </form>
      </Card.Content>
    {:else if totpOpen && data.status.totpEnabled}
      <Card.Content>
        <form
          method="POST"
          action="?/regenerateRecoveryCodes"
          class="flex flex-col gap-3"
          use:enhance={submit("regenerateRecoveryCodes")}
        >
          <FormAlert message={formError(totpErrors)} />
          <Field.Group>
            <Field.Field>
              <Field.Label for="regen-password">Password</Field.Label>
              <Input
                id="regen-password"
                name="password"
                type="password"
                autocomplete="current-password"
                required
                aria-invalid={hasError(totpErrors, "password")}
              />
              <Field.Error errors={fieldErrors(totpErrors, "password")} />
            </Field.Field>
            <Field.Field>
              <Field.Label for="regen-code">Code from the app</Field.Label>
              <Input
                id="regen-code"
                name="code"
                inputmode="numeric"
                autocomplete="one-time-code"
                required
                aria-invalid={hasError(totpErrors, "code")}
              />
              <Field.Error errors={fieldErrors(totpErrors, "code")} />
            </Field.Field>
          </Field.Group>
          <div class="flex flex-wrap gap-2">
            <Button type="submit" variant="outline" disabled={pending !== null}>
              {#if pending === "regenerateRecoveryCodes"}<Spinner />{/if}
              New recovery codes
            </Button>
            <Button
              type="submit"
              variant="destructive"
              formaction="?/disableTotp"
              disabled={pending !== null}
            >
              Turn off
            </Button>
            <Button
              type="button"
              variant="ghost"
              onclick={() => (totpOpen = false)}
            >
              Cancel
            </Button>
          </div>
        </form>
      </Card.Content>
    {:else if totpOpen}
      <Card.Content>
        <form
          method="POST"
          action="?/startTotp"
          class="flex flex-col gap-3"
          use:enhance={submit("startTotp")}
        >
          <FormAlert message={formError(errorsFor("startTotp"))} />
          <Field.Field>
            <Field.Label for="start-password">Password</Field.Label>
            <Input
              id="start-password"
              name="password"
              type="password"
              autocomplete="current-password"
              required
              aria-invalid={hasError(errorsFor("startTotp"), "password")}
            />
            <Field.Error
              errors={fieldErrors(errorsFor("startTotp"), "password")}
            />
          </Field.Field>
          <div class="flex flex-wrap gap-2">
            <Button type="submit" disabled={pending !== null}>
              {#if pending === "startTotp"}<Spinner />{/if}
              Continue
            </Button>
            <Button
              type="button"
              variant="ghost"
              onclick={() => (totpOpen = false)}
            >
              Cancel
            </Button>
          </div>
        </form>
      </Card.Content>
    {/if}
  </Card.Root>

  <Card.Root>
    <Card.Header>
      <Card.Title>Passkeys</Card.Title>
      <Card.Description>
        Sign in with your fingerprint, face or a security key.
      </Card.Description>
      {#if !passkeyOpen && passkeysSupported}
        <Card.Action class="self-center">
          <Button variant="outline" onclick={openPasskey}>Add passkey</Button>
        </Card.Action>
      {/if}
    </Card.Header>
    {#if data.passkeys.length > 0 || passkeyOpen || !passkeysSupported}
      <Card.Content class="flex flex-col gap-4">
        {#if data.passkeys.length > 0}
          <ul class="divide-y rounded-md border">
            {#each data.passkeys as passkey (passkey.id)}
              <li class="flex min-h-11 items-center gap-3 py-1 ps-3 pe-1">
                <KeyRoundIcon
                  class="text-muted-foreground size-4 shrink-0"
                  aria-hidden="true"
                />
                <span class="min-w-0 flex-1 truncate text-sm">
                  {passkey.name}
                </span>
                <DropdownMenu.Root>
                  <DropdownMenu.Trigger>
                    {#snippet child({ props })}
                      <Button
                        {...props}
                        variant="ghost"
                        size="icon"
                        aria-label="Actions for {passkey.name}"
                      >
                        <EllipsisIcon />
                      </Button>
                    {/snippet}
                  </DropdownMenu.Trigger>
                  <DropdownMenu.Content align="end">
                    <DropdownMenu.Item onSelect={() => startRename(passkey)}>
                      <PencilIcon /> Rename
                    </DropdownMenu.Item>
                    <DropdownMenu.Item
                      variant="destructive"
                      onSelect={() => startRemove(passkey)}
                    >
                      <Trash2Icon /> Remove
                    </DropdownMenu.Item>
                  </DropdownMenu.Content>
                </DropdownMenu.Root>
              </li>
            {/each}
          </ul>
        {/if}

        {#if passkeyOnly}
          <form
            method="POST"
            action="?/renewRecoveryCodes"
            class="flex flex-wrap items-center justify-between gap-2"
            use:enhance={submit("renewRecoveryCodes")}
          >
            <p class="text-muted-foreground text-sm">
              {#if data.status.recoveryCodesRemaining === 0}
                <span class="text-destructive">
                  You have no recovery codes. Without your passkeys you cannot
                  sign in.
                </span>
              {:else}
                {data.status.recoveryCodesRemaining}
                {data.status.recoveryCodesRemaining === 1
                  ? "recovery code"
                  : "recovery codes"} left.
                {#if data.status.recoveryCodesRemaining <= 2}
                  <span class="text-destructive">Make new ones soon.</span>
                {/if}
              {/if}
            </p>
            {#if data.reauthed}
              <Button
                type="submit"
                variant="outline"
                disabled={pending !== null}
              >
                {#if pending === "renewRecoveryCodes"}<Spinner />{/if}
                New recovery codes
              </Button>
            {:else}
              <Button
                type="button"
                variant="outline"
                onclick={confirmBeforeNewCodes}
              >
                New recovery codes
              </Button>
            {/if}
            <FormAlert message={formError(errorsFor("renewRecoveryCodes"))} />
          </form>
        {/if}

        {#if !passkeysSupported}
          <p class="text-muted-foreground text-sm">
            This browser does not support passkeys, or the page is not served
            over HTTPS.
          </p>
        {/if}

        {#if passkeyOpen && !data.reauthed}
          <form
            method="POST"
            action="?/stepUp"
            class="flex flex-col gap-3"
            use:enhance={submit(
              "stepUp",
              "Confirmed. You can change passkeys for 5 minutes.",
            )}
          >
            <p class="text-muted-foreground text-sm">
              First confirm it is you.
            </p>
            <FormAlert message={formError(errorsFor("stepUp"))} />
            <Field.Group>
              <Field.Field>
                <Field.Label for="stepup-password">Password</Field.Label>
                <Input
                  id="stepup-password"
                  name="password"
                  type="password"
                  autocomplete="current-password"
                  required
                  bind:value={stepUpPassword}
                  aria-invalid={hasError(errorsFor("stepUp"), "password")}
                />
                <Field.Error
                  errors={fieldErrors(errorsFor("stepUp"), "password")}
                />
              </Field.Field>
              {#if data.status.totpEnabled || stepUpWithCode}
                <Field.Field>
                  <Field.Label for="stepup-code">
                    {stepUpWithCode ? "Recovery code" : "Code from the app"}
                  </Field.Label>
                  <Input
                    id="stepup-code"
                    name="code"
                    inputmode={stepUpWithCode ? "text" : "numeric"}
                    autocomplete={stepUpWithCode ? "off" : "one-time-code"}
                    autocapitalize="none"
                    spellcheck={false}
                    required
                    aria-invalid={hasError(errorsFor("stepUp"), "code")}
                  />
                  <Field.Error
                    errors={fieldErrors(errorsFor("stepUp"), "code")}
                  />
                </Field.Field>
              {/if}
            </Field.Group>
            <FormAlert message={passkeyError} />
            <div class="flex flex-wrap gap-2">
              {#if passkeyOnly && !stepUpWithCode}
                <Button
                  type="button"
                  disabled={passkeyBusy || stepUpPassword.length === 0}
                  onclick={confirmWithPasskey}
                >
                  {#if passkeyBusy}<Spinner />{/if}
                  Confirm with passkey
                </Button>
                {#if data.status.recoveryCodesRemaining > 0}
                  <Button
                    type="button"
                    variant="outline"
                    onclick={() => {
                      passkeyError = undefined;
                      stepUpWithCode = true;
                      void focus("stepup-code");
                    }}
                  >
                    Use a recovery code
                  </Button>
                {/if}
              {:else}
                <Button type="submit" disabled={pending !== null}>
                  {#if pending === "stepUp"}<Spinner />{/if}
                  Confirm
                </Button>
              {/if}
              <Button
                type="button"
                variant="ghost"
                onclick={() => (passkeyOpen = false)}
              >
                Cancel
              </Button>
            </div>
          </form>
        {:else if passkeyOpen && passkeysSupported}
          <form
            class="flex flex-col gap-3"
            onsubmit={(e) => {
              e.preventDefault();
              void addPasskey();
            }}
          >
            <FormAlert message={passkeyError} />
            <Field.Field>
              <Field.Label for="passkey-name">Name</Field.Label>
              <Input
                id="passkey-name"
                bind:value={passkeyName}
                placeholder="e.g. Laptop"
                maxlength={64}
              />
            </Field.Field>
            <div class="flex flex-wrap gap-2">
              <Button type="submit" disabled={passkeyBusy}>
                {#if passkeyBusy}<Spinner />{/if}
                Add passkey
              </Button>
              <Button
                type="button"
                variant="ghost"
                onclick={() => (passkeyOpen = false)}
              >
                Cancel
              </Button>
            </div>
          </form>
        {/if}
      </Card.Content>
    {/if}
  </Card.Root>
</div>

<Dialog.Root bind:open={renameOpen}>
  <Dialog.Content class="sm:max-w-md">
    <Dialog.Header>
      <Dialog.Title>Rename passkey</Dialog.Title>
    </Dialog.Header>
    <form
      method="POST"
      action="?/renamePasskey"
      class="grid gap-4"
      use:enhance={submitHandler({
        setPending: (v) => (renamePending = v),
        setErrors: (e) => (renameErrors = e),
        knownFields: ["name"],
        successMessage: "Passkey renamed.",
        onSuccess: () => (renameOpen = false),
      })}
    >
      <FormAlert message={formError(renameErrors)} />
      <input type="hidden" name="id" value={renameTarget?.id ?? ""} />
      <Field.Field>
        <Field.Label for="passkey-rename">Name</Field.Label>
        <Input
          id="passkey-rename"
          name="name"
          required
          maxlength={64}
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
          {#if renamePending}<Spinner />Saving…{:else}Save changes{/if}
        </Button>
      </Dialog.Footer>
    </form>
  </Dialog.Content>
</Dialog.Root>

<ConfirmActionDialog
  bind:open={removeOpen}
  title={`Remove "${removeTarget?.name ?? ""}"?`}
  description="You can no longer sign in with this passkey. Your other devices are signed out."
  action="?/deletePasskey"
  fields={{ id: removeTarget?.id ?? "" }}
  confirmLabel="Remove passkey"
  successMessage="Passkey removed."
/>
