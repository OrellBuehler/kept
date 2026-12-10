<script lang="ts">
  import {
    HIDDEN_FIELDS,
    HIDDEN_FIELD_LABELS,
    type ConflictKind,
    type HiddenField,
  } from "$lib/api-tokens";
  import { fieldErrors, type FormErrors } from "$lib/form-errors";
  import * as Field from "$lib/components/ui/field/index.js";
  import { Checkbox } from "$lib/components/ui/checkbox/index.js";
  import { Label } from "$lib/components/ui/label/index.js";

  /**
   * "What this connection must not see": one checkbox per group of fields.
   * Shared by the token form, the consent page and the edit dialog. `scopes`
   * are the permissions in play; a permission that cannot work without a group
   * is named under it. With `lockConflicts` (an existing credential, whose
   * permissions cannot change here) such a group cannot be ticked.
   */
  let {
    idPrefix,
    hiddenFields = $bindable(),
    scopes,
    scopeConflicts,
    errors = {},
    lockConflicts = false,
  }: {
    idPrefix: string;
    hiddenFields: HiddenField[];
    scopes: readonly string[];
    scopeConflicts: Partial<
      Record<string, { what: string } & Partial<Record<ConflictKind, string>>>
    >;
    errors?: FormErrors;
    lockConflicts?: boolean;
  } = $props();

  function toggle(field: HiddenField, on: boolean): void {
    hiddenFields = on
      ? HIDDEN_FIELDS.filter((f) => f === field || hiddenFields.includes(f))
      : hiddenFields.filter((f) => f !== field);
  }

  /** The permissions among `scopes` that cannot work while this group is hidden. */
  function clashes(field: HiddenField): { scope: string; reason: string }[] {
    return scopes.flatMap((scope) => {
      const reason = scopeConflicts[scope]?.[field];
      return reason ? [{ scope, reason }] : [];
    });
  }
</script>

<Field.Set class="rounded-md border p-3">
  <Field.Legend variant="label">What this connection must not see</Field.Legend>
  <p class="text-muted-foreground text-xs">
    Whatever you tick is left out of everything an AI assistant or app receives
    from Kept. It is told that something was withheld, never given a made-up
    value, and cannot search or sort by it. Leave everything unticked to share
    it all.
  </p>
  {#each hiddenFields as field (field)}
    <input type="hidden" name="hidden" value={field} />
  {/each}
  <div class="grid gap-3">
    {#each HIDDEN_FIELDS as field (field)}
      {@const clash = clashes(field)}
      {@const locked =
        lockConflicts && clash.length > 0 && !hiddenFields.includes(field)}
      <div class="flex items-start gap-3">
        <Checkbox
          id="{idPrefix}-hide-{field}"
          class="mt-0.5"
          disabled={locked}
          checked={hiddenFields.includes(field)}
          onCheckedChange={(v) => toggle(field, v === true)}
        />
        <Label for="{idPrefix}-hide-{field}" class="grid gap-0.5 leading-snug">
          <span>{HIDDEN_FIELD_LABELS[field].title}</span>
          <span class="text-muted-foreground font-normal">
            {HIDDEN_FIELD_LABELS[field].explanation}
          </span>
          {#each clash as c (c.scope)}
            <span class="text-xs font-normal">
              {#if lockConflicts}
                Not possible while it can use
              {:else}
                Turns off
              {/if}
              <span class="font-mono">{c.scope}</span>: {c.reason}.
            </span>
          {/each}
        </Label>
      </div>
    {/each}
  </div>
  <Field.Error errors={fieldErrors(errors, "hiddenFields")} />
</Field.Set>
