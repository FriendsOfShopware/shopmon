// Minimal stand-in for vee-validate + zod: no Solid 2 form library is stable
// yet (@tanstack/solid-form 2.x is alpha, modular-forms/felte target Solid 1).
import { createSignal } from "solid-js";
import type { z } from "zod";

export function createForm<S extends z.ZodObject>(schema: () => S, initial: z.input<S>) {
  type Values = z.input<S>;
  type Key = keyof Values & string;

  // Function-form createSignal would make these writable memos, so seed via a thunk.
  const [values, setValues] = createSignal<Values>(() => ({ ...initial }) as Values);
  const [errors, setErrors] = createSignal<Partial<Record<Key, string>>>(() => ({}));
  const [submitting, setSubmitting] = createSignal(false);
  const [submitted, setSubmitted] = createSignal(false);

  function validate(next: Values) {
    const result = schema().safeParse(next);
    const found: Partial<Record<Key, string>> = {};
    if (!result.success) {
      for (const issue of result.error.issues) {
        const key = issue.path[0] as Key;
        found[key] ??= issue.message;
      }
    }
    setErrors(() => found);
    return result;
  }

  return {
    values,
    errors,
    submitting,
    // Spread onto an <input>: value, input handler and aria-invalid.
    field(name: Key) {
      return {
        name,
        get value() {
          return String(values()[name] ?? "");
        },
        get "aria-invalid"() {
          return errors()[name] ? ("true" as const) : undefined;
        },
        onInput(e: InputEvent & { currentTarget: HTMLInputElement }) {
          const next = { ...values(), [name]: e.currentTarget.value };
          setValues(() => next);
          if (submitted()) validate(next);
        },
      };
    },
    handleSubmit(fn: (values: z.output<S>) => Promise<void> | void) {
      return async (e: SubmitEvent) => {
        e.preventDefault();
        setSubmitted(true);
        const result = validate(values());
        if (!result.success) return;
        setSubmitting(true);
        try {
          await fn(result.data);
        } finally {
          setSubmitting(false);
        }
      };
    },
  };
}
