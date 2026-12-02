/**
 * Dirty form guard — prevents accidental navigation with unsaved changes.
 */

let hasUnsavedChanges = false;
let confirmListener: ((e: BeforeUnloadEvent) => void) | null = null;

/**
 * Set the dirty flag. When true, shows browser warning on navigation.
 */
export function setDirtyFlag(isDirty: boolean): void {
  hasUnsavedChanges = isDirty;

  if (isDirty) {
    if (!confirmListener) {
      confirmListener = (e: BeforeUnloadEvent) => {
        e.preventDefault();
        e.returnValue = '';
        return '';
      };
      window.addEventListener('beforeunload', confirmListener);
    }
  } else {
    if (confirmListener) {
      window.removeEventListener('beforeunload', confirmListener);
      confirmListener = null;
    }
  }
}

/**
 * Check if there are unsaved changes.
 */
export function hasUnsavedChangesFlag(): boolean {
  return hasUnsavedChanges;
}

/**
 * Clear the dirty flag without removing event listener.
 */
export function clearDirtyFlag(): void {
  hasUnsavedChanges = false;
}
