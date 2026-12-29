<script lang="ts">
  import { untrack } from "svelte";
  import { beforeNavigate, goto } from "$app/navigation";
  import { resolve } from "$app/paths";
  import { page } from "$app/state";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import ConfirmActionDialog from "$lib/components/ConfirmActionDialog.svelte";
  import * as Empty from "$lib/components/ui/empty";
  import { Button } from "$lib/components/ui/button";
  import { earlierAgeAhead } from "$lib/pension";
  import {
    pensionProjection,
    pensionScenarioInput,
    type PensionCertificateView,
  } from "$lib/pension-types";
  import { usePreferences } from "$lib/preferences.svelte";
  import ArmchairIcon from "@lucide/svelte/icons/armchair";
  import Assumptions from "./Assumptions.svelte";
  import CertificateDialog from "./CertificateDialog.svelte";
  import Certificates from "./Certificates.svelte";
  import LumpSumTaxCard from "./LumpSumTaxCard.svelte";
  import PensionAnswer from "./PensionAnswer.svelte";
  import ProfileCard from "./ProfileCard.svelte";
  import ProfileDialog from "./ProfileDialog.svelte";
  import WhatIf from "./WhatIf.svelte";
  import {
    choiceOf,
    DEFAULT_PICK,
    earlyNote,
    isChanged,
    isSameChoice,
    parseBuyIn,
    queryOf,
    type Picked,
  } from "./view";
  import type { PageProps } from "./$types";

  let { data }: PageProps = $props();

  const prefs = usePreferences();

  let certificateOpen = $state(false);
  let editing = $state<PensionCertificateView | null>(null);
  let profileOpen = $state(false);
  let deleteOpen = $state(false);
  let deleting = $state<PensionCertificateView | null>(null);
  let picked = $state<Picked>({});

  const choice = $derived(choiceOf(picked, data.ages, data.scenario));
  const buyIn = $derived(parseBuyIn(choice.buyIn, data.scenario.maxBuyIn));
  const wanted = $derived({
    age: choice.age,
    lumpBps: choice.lumpBps,
    buyIn: buyIn.value,
  });
  // Computed here for every change; nothing of the choice is stored.
  const projection = $derived(
    data.input &&
      pensionProjection(
        pensionScenarioInput(data.input, {
          ...wanted,
          buyInAccountId: data.scenario.buyInAccountId,
        }),
      ),
  );

  /** The tax is calculated on the server, which gets the choice in the address. */
  const paidOnce = $derived(
    !!projection && projection.lumpSum + projection.pillar3aCapital > 0,
  );

  let timer: ReturnType<typeof setTimeout> | undefined;
  $effect(() => {
    if (!projection || isSameChoice(wanted, data.scenario)) return;
    const query = queryOf(wanted);
    // Asked before: the server reads the address in another way than this page.
    if (query === untrack(() => page.url.search)) return;
    timer = setTimeout(() => {
      // eslint-disable-next-line svelte/no-navigation-without-resolve
      void goto(`${resolve("/(app)/pension")}${query}`, {
        replace: true,
        reset: false,
      });
    }, 250);
    return () => clearTimeout(timer);
  });
  // The user went on: they are not called back to this page.
  beforeNavigate(() => clearTimeout(timer));

  function pick(change: Picked) {
    picked = { ...picked, ...change };
  }

  const current = $derived(
    data.certificates.filter((c) => data.current.includes(c.id)),
  );
  const reached = $derived(
    data.profile.birthMonth !== null && data.ages.length === 0,
  );
  const whatIf = $derived(!reached && current.length > 0 && !!projection);
  const warnings = $derived(projection?.warnings ?? []);
  const empty = $derived(
    data.certificates.length === 0 &&
      data.profile.birthMonth === null &&
      data.profile.ahvSource === null,
  );

  function openCertificate(certificate: PensionCertificateView | null) {
    editing = certificate;
    certificateOpen = true;
  }

  function askDelete(certificate: PensionCertificateView) {
    deleting = certificate;
    deleteOpen = true;
  }
</script>

<svelte:head>
  <title>Pension · Kept</title>
</svelte:head>

<PageHeader
  title="Pension"
  description="What you can expect a month in retirement. An estimate."
  class="mb-6"
/>

{#if empty}
  <Empty.Root class="border border-dashed">
    <Empty.Header>
      <Empty.Media variant="icon"><ArmchairIcon /></Empty.Media>
      <Empty.Title>
        Take the pension certificate your fund sends every year
      </Empty.Title>
      <Empty.Description>
        It is called Vorsorgeausweis or certificat de prévoyance. A few of its
        numbers show what you can expect a month.
      </Empty.Description>
    </Empty.Header>
    <Empty.Content>
      <Button onclick={() => openCertificate(null)}>
        Add your pension certificate
      </Button>
    </Empty.Content>
  </Empty.Root>
{:else}
  <div class="grid grid-cols-[minmax(0,1fr)] gap-4">
    <PensionAnswer
      {projection}
      missing={data.missing}
      {reached}
      spending={data.spending}
      warnings={whatIf ? [] : warnings}
      problem={current.some((c) => c.problem !== null)}
      onAddCertificate={() => openCertificate(null)}
      onEditProfile={() => (profileOpen = true)}
    />

    {#if whatIf}
      <WhatIf
        {choice}
        ages={data.ages}
        showLump={current.some((c) => c.yearlyPension !== null)}
        maxBuyIn={data.scenario.maxBuyIn}
        buyInError={buyIn.error}
        buyInCapped={buyIn.capped}
        note={earlyNote(
          data.ages,
          current,
          data.profile.birthMonth !== null &&
            earlierAgeAhead(data.profile.birthMonth, data.today),
        )}
        {warnings}
        changed={isChanged(choice)}
        onPick={pick}
        onReset={() => pick(DEFAULT_PICK)}
      />
    {/if}

    {#if paidOnce && !reached}
      <LumpSumTaxCard
        tax={data.projection?.lumpSumTax ?? null}
        canton={data.profile.canton}
        stale={!isSameChoice(wanted, data.scenario)}
        onEditProfile={() => (profileOpen = true)}
      />
    {/if}

    {#if data.certificates.length > 0}
      <Certificates
        certificates={data.certificates}
        current={data.current}
        onAdd={() => openCertificate(null)}
        onEdit={openCertificate}
        onDelete={askDelete}
      />
    {/if}

    <ProfileCard
      profile={data.profile}
      cantons={data.cantons}
      ahv={data.ahv}
      spending={data.spending}
      onEdit={() => (profileOpen = true)}
    />

    {#if projection && !reached}
      <Assumptions
        certificates={current}
        uncounted={data.uncounted}
        conversionBps={projection.conversionBps}
        pillar3aYearly={data.pillar3a.yearly}
        ahv={(data.ahv?.monthly ?? 0) > 0}
      />
    {/if}
  </div>
{/if}

<CertificateDialog
  bind:open={certificateOpen}
  certificate={editing}
  accounts={data.accounts}
  defaultAccountId={current[0]?.accountId}
/>

<ProfileDialog
  bind:open={profileOpen}
  profile={data.profile}
  cantons={data.cantons}
  spending={data.spending}
/>

<ConfirmActionDialog
  bind:open={deleteOpen}
  title="Delete the certificate of {deleting
    ? `${deleting.accountName}, ${prefs.date(deleting.asOf)}`
    : 'this fund'}?"
  description="The balance it recorded stays on the account."
  action="?/deleteCertificate"
  fields={{ id: deleting?.id ?? "" }}
  successMessage="Certificate deleted"
/>
