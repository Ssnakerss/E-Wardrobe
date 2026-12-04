/**
 * Category API endpoints.
 */

import { apiGet, apiPost, apiPatch, apiFetch } from './client.js';
import { config } from '../app/config.js';
import type { CategoryFlat } from '../domain/category-tree.js';

export interface CategoryResponse {
  categories: CategoryFlat[];
}

export interface CreateCategoryRequest {
  name: string;
  parent_id?: string | null;
  sort_order?: number;
}

export interface UpdateCategoryRequest {
  base_version: number;
  fields?: {
    name?: string;
    parent_id?: string | null;
    sort_order?: number;
  };
}

/**
 * Fetch all categories.
 */
export async function fetchCategories(): Promise<CategoryFlat[]> {
  const response = await apiGet<CategoryResponse>('/api/v1/categories');
  return response.categories;
}

/**
 * Create a new category.
 */
export async function createCategory(data: CreateCategoryRequest): Promise<CategoryFlat> {
  return apiPost<CategoryFlat>('/api/v1/categories', data);
}

/**
 * Update a category with version-based optimistic locking.
 */
export async function updateCategory(
  id: string,
  data: UpdateCategoryRequest,
): Promise<CategoryFlat> {
  return apiPatch<CategoryFlat>(`/api/v1/categories/${id}`, data);
}

/**
 * Soft-delete (archive) a category with version-based optimistic locking.
 * Backend: DELETE /categories/{id}?base_version=N
 * Both deleteCategory and archiveCategory map to the same endpoint —
 * the backend only supports soft-delete, not hard-delete.
 */
export async function deleteCategory(id: string, baseVersion: number): Promise<void> {
  const url = new URL(`/api/v1/categories/${id}`, config.apiBase);
  url.searchParams.append('base_version', String(baseVersion));
  await apiFetch('DELETE', url.toString());
}

/**
 * Archive a category (soft delete via DELETE with base_version query param).
 * Backend: DELETE /categories/{id}?base_version=N
 * Note: Both deleteCategory and archiveCategory map to the same endpoint.
 * Use archiveCategory when you want to semantically distinguish from permanent deletion.
 */
export async function archiveCategory(id: string, baseVersion: number): Promise<void> {
  const url = new URL(`/api/v1/categories/${id}`, config.apiBase);
  url.searchParams.append('base_version', String(baseVersion));
  await apiFetch('DELETE', url.toString());
}
