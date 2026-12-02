/**
 * Optional<T> helpers for nullable domain values.
 */

/** Check if a value is defined (not null or undefined). */
export function isDefined<T>(value: T | null | undefined): value is T {
  return value !== null && value !== undefined;
}

/** Map a value if defined, otherwise return null. */
export function mapOptional<T, R>(value: T | null | undefined, fn: (v: T) => R): R | null {
  if (isDefined(value)) {
    return fn(value);
  }
  return null;
}

/** Filter a value by a predicate, returning null if false. */
export function filterOptional<T>(
  value: T | null | undefined,
  predicate: (v: T) => boolean,
): T | null {
  if (isDefined(value) && predicate(value)) {
    return value;
  }
  return null;
}
