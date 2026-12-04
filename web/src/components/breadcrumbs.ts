/**
 * Breadcrumbs component — shows hierarchical navigation path.
 */

import { element } from '../dom/element.js';
import { navigate } from '../app/router.js';

export interface BreadcrumbItem {
  label: string;
  href: string;
}

interface BreadcrumbsProps {
  items: BreadcrumbItem[];
}

export function createBreadcrumbs(props: BreadcrumbsProps): HTMLElement {
  const nav = element({
    tag: 'nav',
    className: 'breadcrumbs',
    attrs: {
      'aria-label': 'Breadcrumb',
    },
  });

  const ol = element({
    tag: 'ol',
    className: 'breadcrumbs__list',
    attrs: {
      role: 'list',
    },
  });

  for (let i = 0; i < props.items.length; i++) {
    const item = props.items[i];
    if (!item) continue;
    const isLast = i === props.items.length - 1;

      const li = element({
        tag: 'li',
        className: 'breadcrumbs__item',
        attrs: {
          'aria-current': isLast ? 'page' : null,
        },
      });

      if (isLast) {
        // Last item is plain text (current page)
        li.appendChild(
          element({
            tag: 'span',
            className: 'breadcrumbs__current',
            children: [item.label],
          }),
        );
      } else {
        // Other items are links
        const a = element({
          tag: 'a',
          className: 'breadcrumbs__link',
          attrs: {
            href: item.href,
          },
          children: [item.label],
        });

        // Intercept click for SPA navigation
        a.addEventListener('click', (e: Event) => {
          e.preventDefault();
          navigate(item.href);
        });

        li.appendChild(a);
      }

    ol.appendChild(li);
  }

  nav.appendChild(ol);
  return nav;
}
