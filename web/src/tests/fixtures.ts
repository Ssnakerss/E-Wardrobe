/**
 * Test fixtures for E2E tests.
 * Provides factory functions for creating test data.
 */

/** Generate a random UUID v4. */
export function uuid(): string {
  return 'xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx'.replace(/[xy]/g, (c) => {
    const r = (Math.random() * 16) | 0;
    const v = c === 'x' ? r : (r & 0x3) | 0x8;
    return v.toString(16);
  });
}

/** Generate a random string of given length. */
export function randomString(length = 8): string {
  const chars = 'abcdefghijklmnopqrstuvwxyz0123456789';
  return Array.from({ length }, () => chars[Math.floor(Math.random() * chars.length)]).join('');
}

/** Generate a test user. */
export function createUser(overrides?: Partial<{ email: string; password: string; name: string }>) {
  const id = uuid();
  return {
    email: overrides?.email ?? `test-${randomString()}@example.com`,
    password: overrides?.password ?? 'TestPassword123!',
    name: overrides?.name ?? `Test User ${randomString(4)}`,
    id,
  };
}

/** Generate a test category. */
export function createCategory(overrides?: Partial<{ name: string; parent_id: string | null }>) {
  return {
    name: overrides?.name ?? `Category ${randomString(6)}`,
    parent_id: overrides?.parent_id ?? null,
  };
}

/** Generate a test item. */
export function createItem(
  overrides?: Partial<{
    name: string;
    category_id: string;
    condition_rating: number;
    preference_rating: number;
    purchase_price: string;
    purchase_year: number;
    storage_location: string | null;
  }>,
) {
  return {
    name: overrides?.name ?? `Item ${randomString(8)}`,
    category_id: overrides?.category_id ?? uuid(),
    condition_rating: overrides?.condition_rating ?? 3,
    preference_rating: overrides?.preference_rating ?? 2,
    purchase_price: overrides?.purchase_price ?? '1500',
    purchase_year: overrides?.purchase_year ?? 2024,
    storage_location: overrides?.storage_location ?? null,
    season: 'all',
    status: 'active',
    tags: [],
  };
}

/** Generate a test photo filename. */
export function createPhotoFilename(): string {
  return `${uuid()}.jpg`;
}
