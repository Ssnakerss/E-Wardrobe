/**
 * Money domain: price parsing, formatting, and currency list.
 */

/** Supported currencies for the wardrobe system. */
export const CURRENCIES = ['RUB', 'USD', 'EUR', 'KZT', 'CNY'] as const;

export type Currency = (typeof CURRENCIES)[number];

/**
 * Validate and normalize price string.
 * Must be a non-negative integer representing major currency units.
 * Returns the trimmed string or null if empty/invalid.
 */
export function parsePrice(value: string): string | null {
  if (!value || value.trim() === '') {
    return null;
  }

  const trimmed = value.trim();

  // Must be a non-negative integer (no decimals, no leading zeros except "0")
  if (!/^(0|[1-9][0-9]*)$/.test(trimmed)) {
    return null;
  }

  return trimmed;
}

/**
 * Format price using Intl.NumberFormat with the given currency.
 * Returns empty string if price or currency is null.
 * Falls back to "price currency" on formatting error.
 */
export function formatPrice(price: string | null, currency: string | null): string {
  if (!price || !currency) {
    return '';
  }

  try {
    return new Intl.NumberFormat('ru-RU', {
      style: 'currency',
      currency,
      minimumFractionDigits: 0,
      maximumFractionDigits: 0,
    }).format(Number(price));
  } catch {
    return `${price} ${currency}`;
  }
}
