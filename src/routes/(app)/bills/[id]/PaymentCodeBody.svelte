<script lang="ts">
  import Amount from "$lib/components/Amount.svelte";
  import type { PaymentCode } from "$lib/server/bills/payment-code";

  let { code }: { code: PaymentCode } = $props();
</script>

{#if code.state === "changed"}
  <p class="text-sm">
    The IBAN, currency or reference of this bill no longer match the QR code in
    its PDF. Pay with the details on the bill instead.
  </p>
{:else}
  <img
    src="data:image/svg+xml;charset=utf-8,{encodeURIComponent(code.svg)}"
    alt="QR code to pay this bill"
    class="mx-auto aspect-square w-full max-w-80 rounded-md bg-white"
  />
  <p class="text-center text-sm">Scan it with your banking app.</p>
  <p class="text-muted-foreground text-center text-sm">
    {#if code.amount === null}
      The code has no amount.
      {#if code.remaining !== null}
        <Amount value={code.remaining} currency={code.currency} /> is still open:
        enter it in your banking app.
      {/if}
    {:else}
      The code asks for <Amount value={code.amount} currency={code.currency} />.
      {#if code.remaining !== null && code.remaining !== code.amount}
        <Amount value={code.remaining} currency={code.currency} /> is still open:
        change the amount in your banking app.
      {/if}
    {/if}
  </p>
{/if}
