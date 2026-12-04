/**
 * Skeleton card component — placeholder shown during loading.
 */

import { element } from '../dom/element.js';

interface SkeletonCardProps {
  count?: number;
}

export function createSkeletonCard(props: SkeletonCardProps = {}): HTMLElement {
  const { count = 1 } = props;
  const fragment = document.createDocumentFragment();

  for (let i = 0; i < count; i++) {
    const card = element({
      tag: 'article',
      className: 'item-card skeleton--card',
    });

    // Skeleton image
    card.appendChild(
      element({
        tag: 'div',
        className: 'item-card__image',
        children: [
          element({
            tag: 'div',
            className: 'skeleton skeleton--image',
          }),
        ],
      }),
    );

    // Skeleton content
    const content = element({
      tag: 'div',
      className: 'item-card__content',
    });

    content.appendChild(
      element({
        tag: 'div',
        className: 'skeleton skeleton--title',
      }),
    );

    content.appendChild(
      element({
        tag: 'div',
        className: 'skeleton skeleton--text',
      }),
    );

    content.appendChild(
      element({
        tag: 'div',
        className: 'skeleton skeleton--text',
      }),
    );

    card.appendChild(content);
    fragment.appendChild(card);
  }

  return fragment as unknown as HTMLElement;
}
