<script lang="ts">
  import { resolve } from "$app/paths";
  import QrCodeIcon from "@lucide/svelte/icons/qr-code";
  import { Button } from "$lib/components/ui/button";
  import * as Dialog from "$lib/components/ui/dialog";
  import type { PaymentCode } from "$lib/server/bills/payment-code";
  import PaymentCodeBody from "./PaymentCodeBody.svelte";

  let { billId }: { billId: string } = $props();

  let open = $state(false);
  let code = $state<PaymentCode | null>(null);
  let failure = $state("");

  async function load() {
    code = null;
    failure = "";
    try {
      const res = await fetch(
        resolve("/(app)/bills/[id]/payment-code", { id: billId }),
      );
      if (res.ok) code = await res.json();
      else if (res.status === 404) failure = (await res.json()).message;
      else failure = "The QR code could not be loaded. Try again.";
    } catch (err) {
      console.warn("payment code request failed", err);
      failure = "The QR code could not be loaded. Try again.";
    }
  }
</script>

<Dialog.Root
  bind:open
  onOpenChange={(next) => {
    if (next) load();
  }}
>
  <Dialog.Trigger>
    {#snippet child({ props })}
      <Button {...props} variant="outline" size="sm">
        <QrCodeIcon />
        Show QR code
      </Button>
    {/snippet}
  </Dialog.Trigger>
  <Dialog.Content class="max-h-[90dvh] overflow-y-auto sm:max-w-sm">
    <Dialog.Header class="pe-6">
      <Dialog.Title>QR code</Dialog.Title>
    </Dialog.Header>
    {#if code}
      <PaymentCodeBody {code} />
    {:else if failure}
      <p class="text-destructive text-sm" role="alert">{failure}</p>
    {:else}
      <p class="text-muted-foreground text-sm" role="status">
        Reading the PDF…
      </p>
    {/if}
  </Dialog.Content>
</Dialog.Root>
