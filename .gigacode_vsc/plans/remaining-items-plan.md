# Web Client: Plan for Remaining Items

**Дата:** 2026-12-02
**Текущая готовность:** ~85%
**Оценка:** 3-4 дня

---

## Состояние после Stage A-L

### ✅ Реализовано
- CSS modules с @layer (A2)
- Store перемещён в app/ (A3)
- Service Worker удалён (A4)
- Domain модули: money, optional, validation, formatters (B1-B4)
- Категории CRUD: create, rename, move, delete, archive (C1-C2)
- Item table component (D1)
- Conflict dialog: side-by-side comparison (E1)
- Dirty form guard + unsaved dialog (F1-F3)
- Photo uploader: toast validation, Object URL cleanup (G1, G3)
- Accessibility: ARIA, focus management, prefers-reduced-motion (H1-H3)
- Unit тесты: 109 тестов, 0 ошибок (I1-I5)
- E2E тесты: 6 файлов (скелеты) (J1-J6)
- CI workflow (L1)
- README обновлён (L2)
- Fixtures + api-mocks (L3-L4)
- Go embed настроен (K1-K6)

---

## Нереализованные пункты

### 1. A1. OpenAPI types — ❌ НЕ НАЧАТО

**Проблема:** `src/api/generated/schema.d.ts` не существует.
Фронтенд использует inline типы из `api/items.ts`, `api/categories.ts`, а не сгенерированные из OpenAPI.

**Что нужно:**
1. Проверить `docs/openapi.yaml` на актуальность
2. Убедиться, что `npm run openapi:generate` работает
3. Сгенерировать `src/api/generated/schema.d.ts`
4. Проверить `npm run openapi:check`
5. **Решение:** Если типы совпадают — закоммитить. Если расхождения — решить: либо обновить OpenAPI, либо использовать inline типы (уже сделано).

**Файлы:** `docs/openapi.yaml`, `web/src/api/generated/schema.d.ts`

---

### 2. D2. Pagination component — ⚠️ СКЕЛЕТОТ

**Проблема:** `web/src/components/pagination.ts` не существует.
Пагинация реализована inline в `items-view.ts` (строки 274-295):

```typescript
if (this.nextCursor) {
  const pagination = element({
    tag: 'div',
    className: 'pagination',
    children: [
      element({
        tag: 'button',
        attrs: { type: 'button', className: 'btn btn--sm', 'data-action': 'load-more' },
        children: ['Load more'],
      }),
    ],
  });
  // ... click handler inline
}
```

**Что нужно:**
1. Создать `web/src/components/pagination.ts`
2. Props: `hasMore: boolean`, `isLoading: boolean`, `onLoadMore: () => void`
3. Экспорт: `createPagination(opts)` → `HTMLElement`
4. ARIA: `role="navigation"`, `aria-label="Pagination"`
5. Заменить inline код в `items-view.ts` на компонент
6. Написать тест: `pagination.test.ts`

**Файлы:**
- Создать: `web/src/components/pagination.ts`
- Создать: `web/src/components/pagination.test.ts`
- Изменить: `web/src/views/items-view.ts`

---

### 3. G2. Photo gallery: width/height для thumbnail — ⚠️ ЧАСТИЧНО

**Проблема:** В `photo-gallery.ts` строка 77-83:
```typescript
element({
  tag: 'img',
  attrs: {
    src: getPhotoThumbnailUrl(photo),
    alt: `Photo ${photo.sort_order + 1}`,
    loading: 'lazy',
    className: 'photo-gallery__thumb',
  },
}),
```
Нет `width`/`height` атрибутов → layout shift при загрузке.

**Что нужно:**
1. Добавить width/height к thumbnail img
2. Добавить width/height к lightbox img
3. Значения можно захардкодить (200x200 для thumbnail, 800x600 для lightbox)
   или извлекать из CSS (better: CSS aspect-ratio)

**Решение:** Использовать CSS `aspect-ratio` вместо HTML атрибутов — чище и адаптивнее.

**Файлы:**
- Изменить: `web/src/components/photo-gallery.ts` (добавить aspect-ratio CSS)
- Изменить: `web/src/styles/components.css` (добавить .photo-gallery__thumb { aspect-ratio })

---

### 4. H4. Keyboard: Arrow keys для category tree — ❌ НЕ НАЧАТО

**Проблема:** `category-nav.ts` не обрабатывает Arrow keys для навигации по дереву категорий.

**Что нужно:**
1. Добавить keydown handler на `.category-tree`
2. ArrowDown / ArrowUp — навигация между nodes
3. ArrowRight — expand node
4. ArrowLeft — collapse node
5. Home / End — first/last node
6. Обновить `category-tree.ts` если нужно

**Файлы:**
- Изменить: `web/src/components/category-nav.ts`
- Возможно: `web/src/components/category-nav.ts` (добавить data-атрибуты для навигации)

---

### 5. H5. WCAG AA contrast check — ❌ НЕ НАЧАТО

**Проблема:** Цвета в `tokens.css` не проверены на контраст 4.5:1.

**Текущие цвета:**
- `--color-text: #1a202c` на `--color-bg: #f0f2f5` → контраст ~13:1 ✅
- `--color-text-secondary: #64748b` на `--color-bg: #f0f2f5` → контраст ~4.6:1 ✅ (barely)
- `--color-text-muted: #94a3b8` на `--color-bg: #f0f2f5` → контраст ~2.8:1 ❌ FAIL
- `--color-primary: #6366f1` на `--color-bg: #f0f2f5` → контраст ~3.8:1 ❌ FAIL (нужно 4.5:1)

**Что нужно:**
1. Запустить контраст-чекер (или вручную проверить)
2. Исправить `--color-text-muted` на более тёмный (например `#6b7280`)
3. Исправить `--color-primary` для текста на светлом фоне (или использовать только на тёмном)
4. Добавить `--color-primary-on-light` для кнопок/ссылок

**Файлы:**
- Изменить: `web/src/styles/tokens.css`

---

### 6. H6. Zoom 200% (375px viewport) — ❌ НЕ НАЧАТО

**Проблема:** Layout не проверен на 200% zoom (375px ширина).

**Что нужно:**
1. Проверить `items-view.ts` — table/cards при 375px
2. Проверить `item-form-view.ts` — form fields при 375px
3. Проверить `categories-view.ts` — tree при 375px
4. Добавить `@media (max-width: 480px)` если нужно
5. Убедиться, что горизонтальный скролл не нужен

**Файлы:**
- Изменить: `web/src/styles/components.css` (responsive breakpoints)
- Возможно: `web/src/styles/layout.css`

---

### 7. I6. Coverage >= 80% — ❌ НЕ ЗАПУСКАЛСЯ

**Проблема:** `npm run test:coverage` не запускался.

**Что нужно:**
1. Запустить `npm run test:coverage`
2. Посмотреть report
3. Добавить тесты для непокрытых модулей:
   - `domain/photo.ts` — частично покрыт
   - `domain/category-tree.ts` — покрыт (19 тестов)
   - `api/client.ts` — покрыт
   - `components/*` — частично
   - `views/*` — не покрыты (E2E покрывают)
4. Добиться >= 80% для domain + api модулей

**Файлы:**
- Запустить: `npm run test:coverage`
- Возможно создать: новые `*.test.ts` файлы

---

### 8. J. E2E тесты — ⚠️ СКЕЛЕТОТ

**Проблема:** 6 E2E файлов созданы, но это **скелетные тесты**:
- Нет реальных моков backend API
- Не тестируют пользовательский flow
- Playwright browser не установлен

**Что нужно:**
1. Установить Playwright browsers: `npx playwright install chromium`
2. Запустить `npm run test:e2e` —大部分 упадут (нет backend)
3. Либо: создать mock backend для E2E
4. Либо: оставить как structural tests (проверка наличия элементов)

**Решение:** E2E тесты требуют running backend server. Это out-of-scope для frontend-only changes.
Оставить скелеты для future work.

**Файлы:**
- Изменить: `web/e2e/*.spec.ts` (улучшить описания, добавить TODO)
- Документировать: `web/README.md` — E2E требуют backend

---

### 9. K7. Production CSP и security headers — ❌ НЕ НАЧАТО

**Проблема:** CSP в `index.html` есть, но Go backend не устанавливает security headers.

**Что нужно:**
1. Проверить `backend/internal/webui/embed.go` — добавить security headers
2. CSP header для production
3. X-Frame-Options, X-Content-Type-Options, X-XSS-Protection
4. Strict-Transport-Security (если HTTPS)

**Файлы:**
- Изменить: `backend/internal/webui/embed.go` (добавить headers в StaticHandler)

---

### 10. Format check — ❌ НЕ ЗАПУСКАЛСЯ

**Проблема:** `npm run format:check` (Prettier) не запускался.

**Что нужно:**
1. Запустить `npm run format:check`
2. Если падает — запустить `npm run format` (если есть) или `npx prettier --write .`
3. Закоммитить форматирование

**Файлы:**
- Все web файлы (возможно)

---

## План выполнения

### День 1: OpenAPI + Pagination + Coverage

| # | Задача | Файлы | Оценка |
|---|--------|-------|--------|
| 1 | A1: OpenAPI types check/generate | `docs/openapi.yaml`, `web/src/api/generated/schema.d.ts` | 0.5д |
| 2 | D2: Pagination component | `web/src/components/pagination.ts`, `pagination.test.ts`, `items-view.ts` | 0.5д |
| 3 | I6: Coverage analysis + add tests | `npm run test:coverage`, новые `*.test.ts` | 0.5д |

### День 2: Accessibility fixes

| # | Задача | Файлы | Оценка |
|---|--------|-------|--------|
| 4 | H5: WCAG AA contrast fix | `web/src/styles/tokens.css` | 0.25д |
| 5 | H4: Arrow keys for category tree | `web/src/components/category-nav.ts` | 0.5д |
| 6 | H6: Zoom 200% responsive | `web/src/styles/components.css`, `layout.css` | 0.5д |
| 7 | G2: Photo gallery aspect-ratio | `photo-gallery.ts`, `components.css` | 0.25д |

### День 3: Security + Format

| # | Задача | Файлы | Оценка |
|---|--------|-------|--------|
| 8 | K7: Security headers in Go | `backend/internal/webui/embed.go` | 0.5д |
| 9 | Format check + fix | `npm run format:check`, `prettier --write` | 0.25д |
| 10 | Final: typecheck, lint, test, build, commit | — | 0.25д |

**Итого: ~4.5 дня**

---

## Приоритеты

### Must have (Day 1-2)
1. **D2: Pagination component** — вынести из items-view
2. **H5: WCAG AA contrast** — `--color-text-muted` FAIL
3. **I6: Coverage** — минимум для domain модулей
4. **Format check** — CI не пройдёт без этого

### Should have (Day 2)
5. **H4: Arrow keys for category tree** — accessibility
6. **H6: Zoom 200%** — responsive
7. **G2: Photo gallery aspect-ratio** — layout shift

### Nice to have (Day 3)
8. **A1: OpenAPI types** — если есть смысл
9. **K7: Security headers** — production ready
10. **J: E2E тесты** — require backend
