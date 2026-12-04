/**
 * Categories view — delegates to category-nav component.
 */

import { createCategoryNav } from '../components/category-nav.js';
import type { View } from '../app/lifecycle.js';
import { navigate } from '../app/router.js';

export class CategoriesView implements View {
  private navView: ReturnType<typeof createCategoryNav> | null = null;

  mount(container: HTMLElement): void {
    this.navView = createCategoryNav({
      onCategorySelect: (categoryId: string) => {
        navigate(`/items?category_id=${encodeURIComponent(categoryId)}`);
      },
    });

    this.navView.mount(container);
  }

  destroy(): void {
    this.navView?.destroy();
    this.navView = null;
  }
}
