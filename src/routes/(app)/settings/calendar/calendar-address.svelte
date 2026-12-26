<script lang="ts">
  import { onMount } from "svelte";
  import CalendarPlusIcon from "@lucide/svelte/icons/calendar-plus";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import CopyButton from "$lib/components/app/copy-button.svelte";
  import Disclosure from "$lib/components/app/disclosure.svelte";
  import { webcalAddress } from "$lib/calendar-address";

  let {
    address,
    localOnly,
    ondismiss,
  }: {
    address: string;
    localOnly: boolean;
    ondismiss: () => void;
  } = $props();

  const uid = $props.id();
  const webcal = $derived(webcalAddress(address));
  const insecure = $derived(address.startsWith("http://"));

  let heading = $state<HTMLHeadingElement | null>(null);
  onMount(() => heading?.focus());
</script>

<section
  aria-labelledby="{uid}-title"
  class="grid gap-3 rounded-lg border border-amber-500/50 bg-amber-50 p-4 text-sm dark:bg-amber-400/10"
>
  <div class="grid gap-1">
    <h2
      bind:this={heading}
      id="{uid}-title"
      tabindex="-1"
      class="focus-visible:ring-ring/50 rounded-sm font-medium outline-none focus-visible:ring-[3px]"
    >
      Your calendar address
    </h2>
    <p id="{uid}-warning">
      You will not see this address again. Anyone who has it can read your due
      dates.
    </p>
  </div>
  <Input
    readonly
    value={address}
    aria-label="Calendar address"
    aria-describedby="{uid}-warning"
    class="bg-background font-mono text-xs md:text-xs"
    onfocus={(event) => event.currentTarget.select()}
  />
  <div class="flex flex-wrap gap-2">
    <CopyButton
      value={address}
      label="Copy address"
      copiedMessage="Address copied"
    />
    {#if webcal}
      <Button href={webcal} variant="outline" size="sm">
        <CalendarPlusIcon /> Open in calendar app
      </Button>
    {/if}
    <Button type="button" variant="ghost" size="sm" onclick={ondismiss}>
      Done
    </Button>
  </div>
  {#if localOnly}
    <p>Only devices in the same network can load this address.</p>
  {/if}
  {#if insecure}
    <p>Some calendar apps only accept addresses that start with https.</p>
  {/if}
  <Disclosure title="How to add it">
    <dl class="grid gap-3 pb-1">
      <div>
        <dt class="font-medium">iPhone and iPad</dt>
        <dd>
          In the Calendar app, tap Calendars, Add Calendar, Add Subscription
          Calendar. Paste the address, tap Find, then Done.
        </dd>
      </div>
      <div>
        <dt class="font-medium">Google Calendar</dt>
        <dd>
          On calendar.google.com, tap + next to "Other calendars", then From
          URL. Paste the address and tap Add calendar. It then also shows in the
          Android app. Kept must be reachable from the internet, and updates can
          take up to a day.
        </dd>
      </div>
      <div>
        <dt class="font-medium">Computer</dt>
        <dd>
          Apple Calendar: File, New Calendar Subscription. Outlook: add a
          calendar from the web. Thunderbird: New Calendar, On the Network.
        </dd>
      </div>
    </dl>
  </Disclosure>
</section>
