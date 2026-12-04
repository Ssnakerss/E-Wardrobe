/**
 * Category tree navigation component.
 * Renders an expandable/collapsible tree with action buttons per node.
 */

import { element, on, clearElement } from '../dom/element.js';
import { createLoadingState } from './loading-state.js';
import { errorStateFromApiError } from './error-state.js';
import {
  fetchCategories,
  createCategory,
  updateCategory,
  deleteCategory,
} from '../api/categories.js';
import {
  buildCategoryTree,
  getCategoryById,
  getAllDescendantIds,
  getAvailableParents,
  toggleNodeExpanded,
  type CategoryNode,
  type CategoryFlat,
} from '../domain/category-tree.js';
import type { View } from '../app/lifecycle.js';
import type { ApiError } from '../api/errors.js';
import { createToast } from './toast.js';
import { createPromptDialog } from './prompt-dialog.js';

interface CategoryNavOptions {
  onCategorySelect?: (categoryId: string) => void;
}

export function createCategoryNav(opts: CategoryNavOptions = {}): View {
  let abortController: AbortController | null = null;
  let categories: CategoryFlat[] = [];
  let tree: CategoryNode[] = [];
  let error: ApiError | null = null;
  let loading = false;

  const containerRef: { current: HTMLElement | null } = { current: null };

  async function loadCategories(): Promise<void> {
    if (abortController) {
      abortController.abort();
    }

    abortController = new AbortController();
    loading = true;
    error = null;
    render(containerRef.current);

    try {
      categories = await fetchCategories();
      tree = buildCategoryTree(categories);
    } catch (err) {
      if (err instanceof Error && err.name === 'AbortError') {
        return;
      }
      error = err as ApiError;
    } finally {
      loading = false;
      render(containerRef.current);
    }
  }

  async function handleCreate(parentId: string | null): Promise<void> {
    const name = await createPromptDialog({
      title: 'New category',
      message: 'Enter category name:',
      confirmLabel: 'Create',
      cancelLabel: 'Cancel',
    });
    if (!name || name.trim().length === 0) return;

    try {
      const newCat = await createCategory({
        name: name.trim(),
        parent_id: parentId,
        sort_order: categories.filter((c) => c.parent_id === parentId).length,
      });
      categories.push(newCat);
      tree = buildCategoryTree(categories);
      render(containerRef.current);
    } catch (err) {
      if (err instanceof Error && err.name === 'AbortError') return;
      console.error('[category-nav] handleCreate error:', err);
      error = err as ApiError;
      render(containerRef.current);
    }
  }

  async function handleRename(nodeId: string): Promise<void> {
    const node = getCategoryById(tree, nodeId);
    if (!node) return;

    const newName = await createPromptDialog({
      title: 'Rename category',
      message: 'Enter new name:',
      defaultValue: node.name,
      confirmLabel: 'Save',
      cancelLabel: 'Cancel',
    });
    if (!newName || newName.trim().length === 0 || newName.trim() === node.name) return;

    try {
      const updated = await updateCategory(nodeId, {
        base_version: node.version,
        fields: { name: newName.trim() },
      });
      const idx = categories.findIndex((c) => c.id === nodeId);
      if (idx !== -1) {
        categories[idx] = updated;
      }
      tree = buildCategoryTree(categories);
      render(containerRef.current);
    } catch (err) {
      if (err instanceof Error && err.name === 'AbortError') return;
      error = err as ApiError;
      render(containerRef.current);
    }
  }

  async function handleMove(nodeId: string, newParentId: string | null): Promise<void> {
    const node = getCategoryById(tree, nodeId);
    if (!node) return;

    const descendantIds = getAllDescendantIds(tree, nodeId);
    if (newParentId !== null && descendantIds.includes(newParentId)) {
      createToast({ type: 'error', message: 'Cannot move a category into its own subtree.' });
      return;
    }

    try {
      const updated = await updateCategory(nodeId, {
        base_version: node.version,
        fields: { parent_id: newParentId },
      });
      const idx = categories.findIndex((c) => c.id === nodeId);
      if (idx !== -1) {
        categories[idx] = updated;
      }
      tree = buildCategoryTree(categories);
      render(containerRef.current);
    } catch (err) {
      error = err as ApiError;
      render(containerRef.current);
    }
  }

  async function handleDelete(nodeId: string): Promise<void> {
    const node = getCategoryById(tree, nodeId);
    if (!node) return;

    const confirmed = confirm(`Delete "${node.name}"? This cannot be undone.`);
    if (!confirmed) return;

    try {
      await deleteCategory(nodeId, node.version);
      categories = categories.filter((c) => c.id !== nodeId);
      tree = buildCategoryTree(categories);
      render(containerRef.current);
    } catch (err) {
      if (err instanceof Error && err.name === 'AbortError') {
        return;
      }
      error = err as ApiError;
      render(containerRef.current);
    }
  }

  async function handleArchive(nodeId: string): Promise<void> {
    const node = getCategoryById(tree, nodeId);
    if (!node) return;

    const action = node.archived_at ? 'unarchive' : 'archive';
    const confirmed = confirm(`${action === 'archive' ? 'Archive' : 'Unarchive'} "${node.name}"?`);
    if (!confirmed) return;

    try {
      if (node.archived_at) {
        // Unarchive not supported by backend (only soft-delete via DELETE)
        createToast({ type: 'warning', message: 'Unarchive is not available for categories' });
        return;
      } else {
        await deleteCategory(nodeId, node.version);
        categories = categories.filter((c) => c.id !== nodeId);
        tree = buildCategoryTree(categories);
        render(containerRef.current);
      }
    } catch (err) {
      if (err instanceof Error && err.name === 'AbortError') {
        return;
      }
      error = err as ApiError;
      render(containerRef.current);
    }
  }

  function handleToggleExpand(nodeId: string): void {
    tree = toggleNodeExpanded(tree, nodeId);
    render(containerRef.current);
  }

  function renderNodeContent(node: CategoryNode): HTMLElement {
    const hasChildren = node.children.length > 0;
    const isExpanded = node.expanded ?? false;
    const isArchived = node.archived_at !== null;

    const actions: (Node | string)[] = [];

    // Toggle expand button
    if (hasChildren) {
      actions.push(
        element({
          tag: 'button',
          className: 'btn btn--toggle',
          attrs: {
            type: 'button',
            'aria-label': isExpanded ? 'Collapse' : 'Expand',
          },
          children: [isExpanded ? '▾' : '▸'],
        }),
      );
    } else {
      actions.push(element({ tag: 'span', className: 'category-spacer' }));
    }

    // Category name with archived indicator
    const nameParts: (Node | string)[] = [];
    if (isArchived) {
      nameParts.push(
        element({
          tag: 'span',
          className: 'category-name category-name--archived',
          children: ['[Archived] '],
        }),
      );
    }
    nameParts.push(node.name);

    actions.push(
      element({
        tag: 'span',
        className: 'category-name',
        children: nameParts,
      }),
    );

    // Action buttons (disabled for archived)
    const baseBtnAttrs: Record<string, string | boolean | null> = {
      type: 'button',
      'aria-label': '',
    };
    if (isArchived) {
      baseBtnAttrs.disabled = '';
    }

    actions.push(
      element({
        tag: 'button',
        className: 'btn btn--icon btn--rename',
        attrs: { ...baseBtnAttrs, 'aria-label': 'Rename' },
        children: ['✎'],
      }),
      element({
        tag: 'button',
        className: 'btn btn--icon btn--move',
        attrs: { ...baseBtnAttrs, 'aria-label': 'Move' },
        children: ['⇄'],
      }),
      element({
        tag: 'button',
        className: 'btn btn--icon',
        attrs: { ...baseBtnAttrs, 'aria-label': 'Archive' },
        children: [node.archived_at ? '↩' : '🗂'],
      }),
      element({
        tag: 'button',
        className: 'btn btn--icon btn--delete',
        attrs: { ...baseBtnAttrs, 'aria-label': 'Delete' },
        children: ['✕'],
      }),
    );

    const row = element({
      tag: 'div',
      className: 'category-row',
      children: actions,
    });

    // Attach event handlers
    const toggleBtn = row.querySelector('.btn--toggle');
    if (toggleBtn) {
      on(toggleBtn as HTMLElement, 'click', () => {
        handleToggleExpand(node.id);
      });
    }

    const renameBtn = row.querySelector('.btn--rename');
    if (renameBtn) {
      on(renameBtn as HTMLElement, 'click', () => {
        void handleRename(node.id);
      });
    }

    const moveBtn = row.querySelector('.btn--move');
    if (moveBtn) {
      on(moveBtn as HTMLElement, 'click', () => {
        void handleMovePrompt(node);
      });
    }

    const deleteBtn = row.querySelector('.btn--delete');
    if (deleteBtn) {
      on(deleteBtn as HTMLElement, 'click', () => {
        void handleDelete(node.id);
      });
    }

    const archiveBtn = row.querySelector('[aria-label="Archive"]');
    if (archiveBtn) {
      on(archiveBtn as HTMLElement, 'click', () => {
        void handleArchive(node.id);
      });
    }

    // Click on name to select
    const nameSpan = row.querySelector('.category-name');
    if (nameSpan && opts.onCategorySelect) {
      const onSelect = opts.onCategorySelect;
      on(nameSpan as HTMLElement, 'click', () => {
        onSelect(node.id);
      });
    }

    return row;
  }

  function renderTree(nodes: CategoryNode[], depth: number): HTMLElement {
    const ul = element({
      tag: 'ul',
      className: 'category-tree',
      attrs: { role: 'tree' },
      children: nodes.map((node) => renderNode(node, depth)),
    });

    // Attach keyboard navigation to the tree
    ul.addEventListener('keydown', (e: KeyboardEvent) => {
      const focused = document.activeElement;
      if (!focused || !ul.contains(focused)) return;

      const currentNode = focused.closest('.category-node') as HTMLElement | null;
      if (!currentNode) return;

      const allNodes = Array.from(ul.querySelectorAll('.category-node'));
      const currentIndex = allNodes.indexOf(currentNode);
      if (currentIndex === -1) return;

      let targetIndex = -1;

      switch (e.key) {
        case 'ArrowDown': {
          e.preventDefault();
          // Find next visible node (skip collapsed subtrees)
          for (let i = currentIndex + 1; i < allNodes.length; i++) {
            const nextNode = allNodes[i];
            if (!nextNode) continue;
            const parent = nextNode.parentElement?.closest('.category-node');
            if (!parent || !parent.classList.contains('category-node--collapsed')) {
              targetIndex = i;
              break;
            }
          }
          break;
        }
        case 'ArrowUp': {
          e.preventDefault();
          for (let i = currentIndex - 1; i >= 0; i--) {
            targetIndex = i;
            break;
          }
          break;
        }
        case 'ArrowRight': {
          e.preventDefault();
          const nodeId = currentNode.getAttribute('data-category-id');
          if (nodeId) {
            handleToggleExpand(nodeId);
          }
          return;
        }
        case 'ArrowLeft': {
          e.preventDefault();
          const nodeId = currentNode.getAttribute('data-category-id');
          if (nodeId) {
            handleToggleExpand(nodeId);
          }
          return;
        }
        case 'Home': {
          e.preventDefault();
          targetIndex = 0;
          break;
        }
        case 'End': {
          e.preventDefault();
          targetIndex = allNodes.length - 1;
          break;
        }
        default:
          return;
      }

      if (targetIndex >= 0 && targetIndex < allNodes.length) {
        const targetNode = allNodes[targetIndex];
        if (targetNode) {
          const nameSpan = targetNode.querySelector('.category-name');
          if (nameSpan) {
            (nameSpan as HTMLElement).focus();
          }
        }
      }
    });

    return ul;
  }

  function renderNode(node: CategoryNode, depth: number): HTMLElement {
    const isExpanded = node.expanded ?? false;
    const li = element({
      tag: 'li',
      className: `category-node category-node--depth-${depth}${isExpanded ? '' : ' category-node--collapsed'}`,
      attrs: {
        'data-category-id': node.id,
        tabindex: '0',
        role: 'treeitem',
        'aria-expanded': node.children.length > 0 ? String(isExpanded) : null,
      },
      children: [renderNodeContent(node)],
    });

    if (node.children.length > 0 && node.expanded) {
      li.appendChild(renderTree(node.children, depth + 1));
    }

    return li;
  }

  async function handleMovePrompt(node: CategoryNode): Promise<void> {
    const availableParents = getAvailableParents(tree, node.id);
    if (availableParents.length === 0) {
      createToast({ type: 'error', message: 'No valid parent categories available.' });
      return;
    }

    const options = availableParents
      .map((p: CategoryFlat) => `${p.parent_id === null ? '(root)' : p.name}: ${p.name}`)
      .join('\n');

    const choice = await createPromptDialog({
      title: `Move "${node.name}"`,
      message: `Available parents:\n${options}\n\nEnter the category name or "(root)" for root.`,
      confirmLabel: 'Move',
      cancelLabel: 'Cancel',
    });

    if (!choice) return;

    const trimmed = choice.trim();
    let newParentId: string | null = null;

    if (trimmed === '(root)') {
      newParentId = null;
    } else {
      const found = availableParents.find((p: CategoryFlat) => p.name === trimmed);
      if (found) {
        newParentId = found.id;
      } else {
        createToast({ type: 'error', message: 'Category not found. Try again.' });
        return;
      }
    }

    void handleMove(node.id, newParentId);
  }

  function render(mainEl: HTMLElement | null): void {
    if (!mainEl) return;
    clearElement(mainEl);

    if (loading && tree.length === 0) {
      mainEl.appendChild(createLoadingState('Loading categories...'));
      return;
    }

    if (error) {
      const isCategoryInUse =
        error.message?.includes('still has items') || error.code === 'category_in_use';
      const message = isCategoryInUse
        ? `${error.message}. Consider archiving items first or moving them to another category.`
        : error.message;

      mainEl.appendChild(
        errorStateFromApiError({ ...error, message }, 'Retry', () => {
          void loadCategories();
        }),
      );
      return;
    }

    if (tree.length === 0) {
      const emptyState = element({
        tag: 'div',
        className: 'empty-state',
        children: [
          element({
            tag: 'h2',
            className: 'empty-state__title',
            children: ['No categories'],
          }),
          element({
            tag: 'p',
            children: ['Create your first category to organize items.'],
          }),
          element({
            tag: 'button',
            className: 'btn btn--primary',
            attrs: { type: 'button' },
            children: ['Create category'],
          }),
        ],
      });
      mainEl.appendChild(emptyState);

      // Attach create button handler for empty state
      const emptyCreateBtn = emptyState.querySelector('button.btn--primary');
      if (emptyCreateBtn) {
        on(emptyCreateBtn as HTMLElement, 'click', () => {
          void handleCreate(null);
        });
      }
      return;
    }

    const wrapper = element({
      tag: 'div',
      className: 'category-nav',
      children: [
        element({
          tag: 'h1',
          className: 'view-title',
          children: ['Categories'],
        }),
        element({
          tag: 'button',
          className: 'btn btn--primary',
          attrs: { type: 'button' },
          children: ['+ New category'],
        }),
        renderTree(tree, 0),
      ],
    });

    mainEl.appendChild(wrapper);

    // Attach create button handler
    const createBtn = wrapper.querySelector('button.btn--primary');
    if (createBtn) {
      on(createBtn as HTMLElement, 'click', () => {
        void handleCreate(null);
      });
    }
  }

  return {
    mount(container: HTMLElement): void {
      containerRef.current = container;
      void loadCategories();
    },
    destroy(): void {
      if (abortController) {
        abortController.abort();
        abortController = null;
      }
    },
  };
}
