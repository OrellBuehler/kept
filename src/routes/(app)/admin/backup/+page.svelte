<script lang="ts">
  import PageHeader from "$lib/components/app/page-header.svelte";
  import { enhance } from "$app/forms";
  import DownloadIcon from "@lucide/svelte/icons/download";
  import * as Card from "$lib/components/ui/card/index.js";
  import Disclosure from "$lib/components/app/disclosure.svelte";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Spinner } from "$lib/components/ui/spinner/index.js";
  import FormAlert from "$lib/components/app/form-alert.svelte";
  import AdminConfirmFields from "$lib/components/app/admin-confirm-fields.svelte";
  import { formError } from "$lib/form-errors";
  import LocalTime from "$lib/components/app/local-time.svelte";
  import type { PageProps } from "./$types";

  let { data, form }: PageProps = $props();

  let downloading = $state(false);

  const formatSize = (bytes: number) =>
    bytes < 1024 * 1024
      ? `${Math.max(1, Math.round(bytes / 1024))} KB`
      : `${(bytes / 1024 / 1024).toFixed(1)} MB`;
</script>

<svelte:head>
  <title>Backup · Kept</title>
</svelte:head>

<PageHeader
  title="Backup"
  description="Keep a copy of your data somewhere safe."
  class="mb-6"
/>

<div class="grid grid-cols-[minmax(0,1fr)] gap-4">
  {#if data.database === "postgres"}
    <Card.Root>
      <Card.Header>
        <Card.Title>Back up with PostgreSQL</Card.Title>
        <Card.Description>
          Kept runs on PostgreSQL and does not back the database up itself. Use
          your provider's snapshots or
          <code class="font-mono text-xs">pg_dump</code>, on a schedule you
          control, and back up your file storage too: bill documents are not in
          the database.
        </Card.Description>
      </Card.Header>
      <Card.Content>
        <Disclosure title="Details">
          <div class="text-muted-foreground grid gap-2 text-sm break-words">
            <p>
              Restore with
              <code class="font-mono text-xs">pg_restore</code> or
              <code class="font-mono text-xs">psql</code>.
            </p>
            <p>
              Files are in the directory set in
              <code class="font-mono text-xs">KEPT_STORAGE_DIR</code>, or your
              S3 bucket. A database backup without its files restores bills
              without their documents.
            </p>
            <p>
              <code class="font-mono text-xs">KEPT_BACKUP_DIR</code> and
              <code class="font-mono text-xs">KEPT_BACKUP_KEEP</code> are ignored.
            </p>
          </div>
        </Disclosure>
      </Card.Content>
    </Card.Root>
  {:else}
    <Card.Root>
      <Card.Header>
        <Card.Title>Download a backup</Card.Title>
        <Card.Description>
          The whole database, with all your financial data, so keep it safe.
          Uploaded bill files are not in it: back up your file storage too.
        </Card.Description>
      </Card.Header>
      <Card.Content>
        <form
          method="POST"
          action="?/download"
          class="flex max-w-sm flex-col gap-3"
          use:enhance={() => {
            downloading = true;
            return async ({ result, update }) => {
              if (result.type === "success" && result.data?.downloadUrl) {
                window.location.assign(String(result.data.downloadUrl));
                downloading = false;
                await update({ reset: true, navigate: false });
                return;
              }
              await update({ navigate: false });
              downloading = false;
            };
          }}
        >
          <FormAlert message={formError(form?.errors)} />
          <AdminConfirmFields
            idPrefix="backup"
            mode={data.confirmMode}
            errors={form?.errors}
            description="Confirm it is you before downloading the database."
          />
          <Button type="submit" class="self-start" disabled={downloading}>
            {#if downloading}<Spinner />{:else}<DownloadIcon />{/if}
            Download backup
          </Button>
        </form>
      </Card.Content>
    </Card.Root>

    <Card.Root>
      <Card.Content class="grid grid-cols-[minmax(0,1fr)] gap-4">
        <Disclosure
          title="Daily backups on the server"
          hint={data.scheduled
            ? `On, the newest ${data.scheduled.keep} are kept`
            : "Off"}
        >
          {#if data.scheduled}
            <p class="text-muted-foreground mb-2 text-sm break-words">
              Written once a day to
              <code class="font-mono text-xs">{data.scheduled.dir}</code>.
            </p>
            {#if data.scheduled.backups.length === 0}
              <p class="text-muted-foreground text-sm">
                No backups yet. The first one is written shortly after start.
              </p>
            {:else}
              <ul class="divide-y">
                {#each data.scheduled.backups as backup (backup.name)}
                  <li class="py-2">
                    <p class="font-mono text-xs break-all">{backup.name}</p>
                    <p class="text-muted-foreground text-xs tabular-nums">
                      <LocalTime ms={backup.createdAt} /> ·
                      {formatSize(backup.size)}
                    </p>
                  </li>
                {/each}
              </ul>
            {/if}
          {:else}
            <p class="text-muted-foreground text-sm break-words">
              Set <code class="font-mono text-xs">KEPT_BACKUP_DIR</code> (and
              optionally
              <code class="font-mono text-xs">KEPT_BACKUP_KEEP</code>, default
              7) and restart Kept.
            </p>
          {/if}
        </Disclosure>
        <Disclosure title="Restoring a backup">
          <p class="text-muted-foreground text-sm">
            Restoring replaces the database file while Kept is stopped, so it is
            done on the server. See the README section "Backup and restore".
          </p>
        </Disclosure>
      </Card.Content>
    </Card.Root>
  {/if}
</div>
