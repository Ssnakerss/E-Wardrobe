/**
 * API mocks for E2E tests.
 * Provides helper functions to set up mock API responses using Playwright routes.
 */

import { Page } from '@playwright/test';
import type { Item, ItemFields, ItemStatus, Season } from '../api/items.js';
import type { CategoryFlat } from '../domain/category-tree.js';

/**
 * Mock the auth/me endpoint to return a specific user.
 */
export async function mockAuthMe(
  page: Page,
  user: { id: string; email: string; status: 'active' | 'disabled' },
): Promise<void> {
  await page.route('**/api/v1/auth/me', (route) => {
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify(user),
    });
  });
}

/**
 * Mock the auth/login endpoint.
 */
export async function mockAuthLogin(page: Page, success = true): Promise<void> {
  await page.route('**/api/v1/auth/login', (route) => {
    if (success) {
      route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          user: { id: 'user-1', email: 'test@example.com', status: 'active' },
        }),
      });
    } else {
      route.fulfill({
        status: 401,
        contentType: 'application/json',
        body: JSON.stringify({
          error: { code: 'invalid_credentials', message: 'Invalid email or password' },
        }),
      });
    }
  });
}

/**
 * Mock the auth/register endpoint.
 */
export async function mockAuthRegister(page: Page, success = true): Promise<void> {
  await page.route('**/api/v1/auth/register', (route) => {
    if (success) {
      route.fulfill({
        status: 201,
        contentType: 'application/json',
        body: JSON.stringify({
          user: { id: 'user-1', email: 'test@example.com', status: 'active' },
        }),
      });
    } else {
      route.fulfill({
        status: 422,
        contentType: 'application/json',
        body: JSON.stringify({ error: { code: 'validation', message: 'Email already exists' } }),
      });
    }
  });
}

/**
 * Mock the auth/logout endpoint.
 */
export async function mockAuthLogout(page: Page): Promise<void> {
  await page.route('**/api/v1/auth/logout', (route) => {
    route.fulfill({ status: 204 });
  });
}

/**
 * Mock the items list endpoint.
 */
export async function mockItemsList(page: Page, items: Item[], hasMore = false): Promise<void> {
  await page.route('**/api/v1/items*', (route) => {
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        items,
        has_more: hasMore,
      }),
    });
  });
}

/**
 * Mock a single item get endpoint.
 */
export async function mockItemGet(page: Page, item: Item): Promise<void> {
  await page.route(`**/api/v1/items/${item.id}`, (route) => {
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify(item),
    });
  });
}

/**
 * Mock the categories list endpoint.
 */
export async function mockCategoriesList(page: Page, categories: CategoryFlat[]): Promise<void> {
  await page.route('**/api/v1/categories*', (route) => {
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify(categories),
    });
  });
}

/**
 * Mock an item patch endpoint with version conflict.
 */
export async function mockItemPatchConflict(page: Page, currentVersion: number): Promise<void> {
  await page.route('**/api/v1/items/**', (route) => {
    if (route.request().method() === 'PATCH') {
      route.fulfill({
        status: 409,
        contentType: 'application/json',
        body: JSON.stringify({
          error: {
            code: 'version_conflict',
            message: 'Version conflict',
            current_version: currentVersion,
          },
        }),
      });
    } else {
      route.continue();
    }
  });
}

/**
 * Mock photo upload endpoint.
 */
export async function mockPhotoUpload(page: Page, photoId: string): Promise<void> {
  await page.route('**/api/v1/items/*/photos*', (route) => {
    if (route.request().method() === 'POST') {
      route.fulfill({
        status: 201,
        contentType: 'application/json',
        body: JSON.stringify({
          id: photoId,
          url: `/api/v1/photos/${photoId}?variant=thumbnail`,
          original_url: `/api/v1/photos/${photoId}?variant=original`,
        }),
      });
    } else {
      route.continue();
    }
  });
}

/**
 * Unset all routes for a page.
 */
export async function clearRoutes(_page: Page): Promise<void> {
  // Playwright automatically clears routes when page navigates
  // This is a no-op placeholder for explicit cleanup
}

/**
 * Create a minimal valid Item for testing.
 */
export function buildTestItem(overrides?: Partial<ItemFields>): Item {
  return {
    id: 'item-test-001',
    name: 'Test Item',
    category_id: 'cat-test-001',
    category_name: null,
    condition_rating: 3,
    preference_rating: 2,
    purchase_price: '1500',
    purchase_year: 2024,
    storage_location: null,
    season: null as unknown as Season | null,
    status: 'stored' as ItemStatus,
    brand: null,
    description: null,
    price_currency: null,
    purchase_place: null,
    last_worn_on: null,
    color: null,
    size: null,
    version: 1,
    archived_at: null,
    created_at: '2024-01-01T00:00:00Z',
    updated_at: '2024-01-01T00:00:00Z',
    photos: [],
    ...overrides,
  };
}

/**
 * Create a minimal valid CategoryFlat for testing.
 */
export function buildTestCategory(
  overrides?: Partial<Omit<CategoryFlat, 'id' | 'name' | 'parent_id' | 'sort_order'>>,
): CategoryFlat {
  return {
    id: 'cat-test-001',
    name: 'Test Category',
    parent_id: null,
    sort_order: 0,
    version: 1,
    archived_at: null,
    created_at: '2024-01-01T00:00:00Z',
    updated_at: '2024-01-01T00:00:00Z',
    ...overrides,
  };
}
