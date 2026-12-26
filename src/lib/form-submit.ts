import { applyAction, type SubmitFunction } from "$app/forms";
import { toast } from "svelte-sonner";

import type { FormErrors } from "$lib/form-errors";

type Errors = NonNullable<FormErrors>;

/**
 * Move error keys the form does not render into `form`, so a failure is never
 * silent. Without `knownFields` the errors are returned unchanged.
 */
export function foldErrors(
  errors: Errors,
  knownFields: readonly string[] | undefined,
): Errors {
  if (!knownFields) return errors;
  const out: Errors = {};
  const form = [...(errors.form ?? [])];
  for (const [key, messages] of Object.entries(errors)) {
    if (key === "form") continue;
    if (knownFields.includes(key)) out[key] = messages;
    else form.push(...messages.filter((m) => !form.includes(m)));
  }
  if (form.length > 0) out.form = form;
  return out;
}

interface Options {
  setPending: (pending: boolean) => void;
  setErrors: (errors: Errors) => void;
  /** Fields the form renders; other error keys are folded into `form`. */
  knownFields?: readonly string[];
  onSuccess?: () => void;
  /** Called with the data an action returned on success, e.g. warnings to show. */
  onSuccessData?: (data: Record<string, unknown> | undefined) => void;
  /** Runs once a successful result is applied, which moves the focus to the page body. */
  onApplied?: () => void;
  /** Toast shown after a successful submit. */
  successMessage?: string;
}

const GENERIC = "Something went wrong. Please try again.";

/** The first message a failed action returned, or `fallback`. */
export function failureMessage(
  result: { type: string; data?: Record<string, unknown> },
  fallback = GENERIC,
): string {
  if (result.type === "failure") {
    const errors = result.data?.errors as Errors | undefined;
    const first = errors ? Object.values(errors).flat()[0] : undefined;
    if (first) return first;
  }
  return fallback;
}

/**
 * `use:enhance` callback wiring pending state, field errors and toasts.
 * Inputs are never reset; dialogs re-mount their content when reopened.
 * The result is applied to the page as it is (`navigate: false`): by default
 * SvelteKit navigates to the action's address, which drops the query string,
 * so a form on page 2 of a filtered list would jump back to page 1.
 */
export function submitHandler(opts: Options): SubmitFunction {
  return () => {
    opts.setPending(true);
    opts.setErrors({});
    return async ({ result, update }) => {
      opts.setPending(false);
      if (result.type === "success") {
        if (opts.successMessage) toast.success(opts.successMessage);
        opts.onSuccess?.();
        opts.onSuccessData?.(result.data);
        await update({ reset: false, navigate: false });
        opts.onApplied?.();
      } else if (result.type === "failure") {
        const errors = foldErrors(
          (result.data?.errors ?? {}) as Errors,
          opts.knownFields,
        );
        opts.setErrors(
          Object.keys(errors).length ? errors : { form: [GENERIC] },
        );
      } else if (result.type === "redirect") {
        if (opts.successMessage) toast.success(opts.successMessage);
        opts.onSuccess?.();
        await applyAction(result);
      } else {
        console.error("form submission failed", result.error);
        opts.setErrors({ form: [GENERIC] });
        toast.error(GENERIC);
      }
    };
  };
}
