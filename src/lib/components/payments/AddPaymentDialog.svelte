<script lang="ts">
  import { resolve } from "$app/paths";
  import { untrack } from "svelte";
  import FormField from "$lib/components/FormField.svelte";
  import * as Dialog from "$lib/components/ui/dialog";
  import * as NativeSelect from "$lib/components/ui/native-select";
  import type { CategoryOption } from "$lib/category-types";
  import TransactionForm from "./TransactionForm.svelte";

  type Account = { id: string; name: string; currency: string };

  let {
    open = $bindable(false),
    accounts,
    categories,
    preferred = null,
    chooseAccount = false,
  }: {
    open?: boolean;
    /** The accounts a payment can be added to. */
    accounts: Account[];
    categories: CategoryOption[];
    /** Account to start with, before the one used last. */
    preferred?: string | null;
    chooseAccount?: boolean;
  } = $props();

  const LAST_ACCOUNT = "kept:last-payment-account";

  const uid = $props.id();
  let content = $state<HTMLElement | null>(null);
  let chosen = $state("");

  const account = $derived(accounts.find((a) => a.id === chosen));

  function lastUsed(): string | null {
    try {
      return localStorage.getItem(LAST_ACCOUNT);
    } catch (err) {
      console.warn("could not read the last used account", err);
      return null;
    }
  }

  function remember(id: string) {
    try {
      localStorage.setItem(LAST_ACCOUNT, id);
    } catch (err) {
      console.warn("could not remember the last used account", err);
    }
  }

  $effect.pre(() => {
    if (!open) return;
    const known = (id: string | null) => accounts.some((a) => a.id === id);
    untrack(() => {
      const last = lastUsed();
      chosen = known(preferred)
        ? preferred!
        : known(last)
          ? last!
          : accounts.length === 1
            ? accounts[0]!.id
            : "";
    });
  });

  function focusAmount(e: Event) {
    const amount = content?.querySelector<HTMLElement>("[data-autofocus]");
    if (!amount) return;
    e.preventDefault();
    amount.focus();
  }
</script>

<Dialog.Root bind:open>
  <Dialog.Content
    bind:ref={content}
    onOpenAutoFocus={focusAmount}
    class="max-h-[90dvh] grid-cols-[minmax(0,1fr)] overflow-y-auto"
  >
    <Dialog.Header class="pe-6">
      <Dialog.Title>Add payment</Dialog.Title>
      <Dialog.Description>
        For payments no bank statement contains{account
          ? `, in ${account.currency}`
          : ""}.
      </Dialog.Description>
    </Dialog.Header>
    <TransactionForm
      action={account
        ? `${resolve("/(app)/accounts/[id]", { id: account.id })}?/addTransaction`
        : "?/addTransaction"}
      currency={account?.currency}
      {categories}
      submitLabel="Add payment"
      successMessage="Payment added"
      onSuccess={() => {
        if (account) remember(account.id);
        open = false;
      }}
      onCancel={() => (open = false)}
    >
      {#snippet top()}
        {#if chooseAccount}
          <FormField label="Account" for="{uid}-account">
            <NativeSelect.Root
              id="{uid}-account"
              class="w-full"
              required
              bind:value={chosen}
            >
              <NativeSelect.Option value="" disabled>
                Choose an account
              </NativeSelect.Option>
              {#each accounts as a (a.id)}
                <NativeSelect.Option value={a.id}>
                  {a.name} ({a.currency})
                </NativeSelect.Option>
              {/each}
            </NativeSelect.Root>
          </FormField>
        {/if}
      {/snippet}
    </TransactionForm>
  </Dialog.Content>
</Dialog.Root>
