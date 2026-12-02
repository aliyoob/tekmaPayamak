/**
 * PATCH bodies carry only what the admin changed (core.yaml conventions):
 * absent = unchanged, null = clear (back to the system default), value = set.
 * `dirty` is react-hook-form's `formState.dirtyFields`.
 */
export function buildPatch<T extends Record<string, unknown>>(
  values: T,
  dirty: Partial<Record<keyof T, unknown>>,
  options: {
    /** Fields whose empty value is sent as explicit null (the field is `nullable` in the spec). */
    nullable?: readonly (keyof T)[];
    /** Converts a form value to the API value (e.g. trims, normalizes digits). */
    transform?: Partial<{ [K in keyof T]: (v: T[K]) => unknown }>;
  } = {},
): Record<string, unknown> {
  const patch: Record<string, unknown> = {};
  for (const key of Object.keys(dirty) as (keyof T)[]) {
    if (!dirty[key]) continue;
    const raw = values[key];
    const v = options.transform?.[key] ? options.transform[key]!(raw) : raw;
    const empty = v === '' || v === null || v === undefined || (Array.isArray(v) && v.length === 0 && options.nullable?.includes(key));
    if (empty) {
      if (options.nullable?.includes(key)) patch[key as string] = null;
      continue;
    }
    patch[key as string] = v;
  }
  return patch;
}

export const trimOrEmpty = (v: unknown) => (typeof v === 'string' ? v.trim() : v);
