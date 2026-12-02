/**
 * Formatters for domain values: categories, ratings, storage.
 */

import type { CategoryNode } from './category-tree.js';

/**
 * Build a human-readable category path from the tree.
 * e.g. "Clothes > Winter > Jackets"
 */
export function formatCategoryPath(tree: CategoryNode[], categoryId: string): string {
  const path: string[] = [];
  const found = findPath(tree, categoryId, path);
  if (!found) {
    return '—';
  }
  return path.join(' > ');
}

/**
 * Recursively find the path from root to the target node.
 */
function findPath(
  nodes: CategoryNode[],
  targetId: string,
  currentPath: string[],
): boolean {
  for (const node of nodes) {
    const newPath = [...currentPath, node.name];
    if (node.id === targetId) {
      currentPath.splice(0, currentPath.length, ...newPath);
      return true;
    }
    if (node.children.length > 0 && findPath(node.children, targetId, newPath)) {
      return true;
    }
  }
  return false;
}

/**
 * Format storage location: capitalize first letter.
 */
export function formatStorageLocation(location: string | null): string {
  if (!location) return '—';
  return location.charAt(0).toUpperCase() + location.slice(1);
}

/**
 * Format a rating (1-5) as a string.
 */
export function formatRating(rating: number | null | undefined): string {
  if (!isDefined(rating)) return '—';
  if (rating < 1 || rating > 5) return String(rating);
  return `${rating}/5`;
}

/**
 * Check if a value is defined (not null or undefined).
 */
function isDefined<T>(value: T | null | undefined): value is T {
  return value !== null && value !== undefined;
}
