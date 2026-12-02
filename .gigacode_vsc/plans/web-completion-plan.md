# Web Client: Plan to 100% Completion

**Дата:** 2026-12-02
**Текущая готовность:** ~60%
**Оценка:** 14-18 дней

---

## Текущее состояние

| Этап | Готовность |
|------|-----------|
| 0. Контракты и scaffold | 90% |
| 1. Shell/router/API/auth | 85% |
| 2. Категории | 60% |
| 3. Вещи | 80% |
| 4. Фотографии | 75% |
| 5. UX и accessibility | 40% |
| 6. Production integration | 0% |
| 7. E2E и release | 0% |

---

## Этап A. OpenAPI types + CSS рефакторинг (0.5-1 день)

### A1. Сгенерировать OpenAPI types

**Файл:** `src/api/generated/schema.d.ts`

1. Убедиться, что `docs/openapi.yaml` актуален
2. Запустить `npm run openapi:generate`
3. Проверить, что типы `Item`, `Category`, `Photo`, `User` совпадают с frontend-контрактами
4. Если расхождение -- исправить OpenAPI, затем перегенерировать
5. Убедиться, что `npm run openapi:check` обнаруживает расхождения

### A2. Разделить CSS на модули (CSS Layers)

**Создать файлы:**
- `src/styles/reset.css` -- normalize/reset (box-sizing, margin 0, list-style, etc.)
- `src/styles/layout.css` -- `.app-header`, `.nav-links`, `main`, viewport
- `src/styles/components.css` -- buttons, item cards, table, category nav, photo gallery, uploader, dialogs, toast, loading/error/empty states
- `src/styles/forms.css` -- `.form-group`, `.form-actions`, input/select/textarea, `.form-error`, `.form-success`, `.form-hint`
- `src/styles/utilities.css` -- `.text-truncate`, `.sr-only`, `.visually-hidden`

**Переписать `src/styles/index.css`:**
```css
@layer reset, tokens, layout, components, forms, utilities;

@import './reset.css';
@import './tokens.css';
@import './layout.css';
@import './components.css';
@import './forms.css';
@import './utilities.css';
```

### A3. Переместить store файлы

- `api/auth-store.ts` --> `app/auth-store.ts`
- `api/ui-store.ts` --> `app/ui-store.ts`
- Обновить все импорты

### A4. Убрать Service Worker

- Удалить `src/sw.ts` -- план запрещает PWA

---

## Этап B. Domain модули (0.5-1 день)

### B1. Создать `src/domain/money.ts`

Перенести `parsePrice`, `formatPrice` из `item.ts`. Добавить список валют, валидацию.

### B2. Создать `src/domain/optional.ts`

`Optional<T>` helpers: `isDefined`, `mapOptional`, `filterOptional`.

### B3. Создать `src/domain/validation.ts`

`validateEmail`, `validatePassword`, `validateUUID`, `validatePositiveInteger`, `validateDate`.

### B4. Создать `src/domain/formatters.ts`

`formatCategoryPath(tree, categoryId)`, `formatStorageLocation`, `formatRating`.

### B5. Обновить импорты

- `item-card.ts`, `item-details-view.ts` -- обновить импорты `formatPrice` на `money.ts`

---

## Этап C. Категории CRUD (2-3 дня) -- НАИБОЛЕЕ КРИТИЧНО

### C1. Расширить `src/api/categories.ts`

Добавить:
- `createCategory(parentId, name, version)`
- `renameCategory(id, name, version)`
- `moveCategory(id, newParentId, sortOrder, version)`
- `deleteCategory(id, version)`
- `archiveCategory(id, version)`

### C2. Реализовать `src/views/categories-view.ts`

**Текущее состояние:** stub с `console.log`

**Новая реализация:**

1. `mount()`: загрузить flat list, построить дерево через `buildCategoryTree()`, рендерить
2. Расширить `category-nav.ts`:
   - Кнопки: rename, move, delete, archive для каждой ноды
   - `createCategorySelect()` -- dropdown с available parents
   - Использовать `createConfirmDialog()` для подтверждения
3. Операции:
   - Create root/child -- dialog с name input
   - Rename -- inline input или dialog
   - Move -- `category-select` dropdown
   - Delete -- confirm dialog
   - Archive
4. Ошибки:
   - `category_in_use` -- explanation + archive suggestion
   - `version_conflict` -- conflict dialog
   - `not_found` -- toast
5. После мутации -- перезагрузить дерево

### C3. Подключить категории в `src/views/items-view.ts`

- Использовать `fetchCategories()` из API client вместо прямого `fetch`
- Построить дерево для category filter
- Кэшировать дерево в `ui-store.ts`

### C4. Подключить категории в `src/views/item-form-view.ts`

- Использовать `fetchCategories()` из API client
- Использовать `buildCategoryTree()` для отображения с indent

---

## Этап D. Item table component (0.5 дня)

### D1. Создать `src/components/item-table.ts`

Вынести `renderTable()` из `items-view.ts`. Props: `items`, `onEdit`, `onDelete`.

### D2. Создать `src/components/pagination.ts`

Вынести pagination из `items-view.ts`. Props: `hasMore`, `onLoadMore`, `isLoading`.

### D3. Обновить `src/views/items-view.ts`

Использовать новые компоненты вместо inline render.

---

## Этап E. Conflict dialog full implementation (1 день)

### E1. Расширить `src/components/conflict-dialog.ts`

- Side-by-side comparison: server vs draft
- Actions: "Use server", "Keep my changes", "Compare manually"

### E2. Подключить в `src/views/item-form-view.ts`

При `version_conflict`: сохранить draft, загрузить server version, показать dialog.

### E3. Подключить в `src/views/categories-view.ts`

При `version_conflict` и `category_in_use` -- соответствующие диалоги.

---

## Этап F. Dirty form guard (0.5 дня)

### F1. Создать `src/app/dirty-guard.ts`

`beforeunload` handler, `setDirtyFlag(isDirty)`.

### F2. Подключить в `src/views/item-form-view.ts`

При изменении полей -- `setDirtyFlag(true)`. При submit -- `setDirtyFlag(false)`.

### F3. Создать `src/components/unsaved-dialog.ts`

Confirm dialog "You have unsaved changes. Leave anyway?".

---

## Этап G. Photo uploader improvements (0.5 дня)

### G1. Валидация с toast

`src/components/photo-uploader.ts` -- toast "File too large" / "Only JPEG" при ошибке.

### G2. Thumbnail/original

`src/components/photo-gallery.ts` -- separate URLs, `loading="lazy"`, `width/height`.

### G3. Object URL cleanup

При `destroy()` -- `URL.revokeObjectURL()` для всех preview.

---

## Этап H. Accessibility (1.5-2 дня)

### H1. CSS `prefers-reduced-motion`

Добавить в `src/styles/index.css`:
```css
@media (prefers-reduced-motion: reduce) {
  *, *::before, *::after {
    animation-duration: 0.01ms !important;
    transition-duration: 0.01ms !important;
  }
}
```

### H2. Focus management

Расширить `src/dom/focus.ts`: `focusFirstFocusable(container)`, `moveFocus`.

### H3. ARIA

- `items-view.ts` -- table `role="grid"`, filters `aria-label`
- `item-form-view.ts` -- `aria-required`, `aria-describedby` для ошибок
- `photo-gallery.ts` -- `role="list"`, lightbox `aria-label`
- `categories-view.ts` -- `role="tree"`, `aria-expanded`
- `photo-uploader.ts` -- `aria-live="polite"`

### H4. Keyboard checklist

- Tab order, Enter/Space, Escape, Arrow keys, focus visible

### H5. WCAG AA contrast check

Проверить `src/styles/tokens.css` -- 4.5:1 for text, 3:1 for large text.

### H6. Zoom 200%

Проверить layout на 374px и меньше.

---

## Этап I. Unit tests (1.5-2 дня)

### I1. `src/api/client.test.ts`

credentials: same-origin, CSRF, 401 redirect, 419 retry, 204, network error.

### I2. `src/api/errors.test.ts`

Все error kind mappings по HTTP status.

### I3. `src/app/router.test.ts`

Route matching, param parsing, safe URL check.

### I4. `src/app/auth-store.test.ts`

Bootstrap, subscribe, clearAuth.

### I5. `src/components/unsaved-dialog.test.ts`

Confirm/dismiss behavior.

### I6. Coverage target >= 80% для нового кода

---

## Этап J. E2E tests (3-4 дня)

### J1. `e2e/auth.spec.ts`

Invite registration, login/logout, recovery, expired session.

### J2. `e2e/categories.spec.ts`

Create/rename/move/delete category.

### J3. `e2e/items.spec.ts`

Create/edit/delete item, filters, pagination.

### J4. `e2e/photos.spec.ts`

Upload, gallery, delete, reorder.

### J5. `e2e/conflicts.spec.ts`

Version conflict handling.

### J6. `e2e/accessibility.spec.ts`

axe-core checks, keyboard navigation.

---

## Этап K. Go embed + production (2-3 дня)

### K1. Создать `backend/internal/webui/dist/` placeholder

### K2. Настроить `vite.config.ts` base для production

### K3. Создать/обновить `scripts/postbuild.mjs` -- copy dist to webui

### K4. Добавить `go:embed` в Go backend

### K5. SPA fallback только для frontend routes

### K6. `/api/*` не под SPA fallback

### K7. Production CSP и security headers

---

## Этап L. CI + documentation (1-2 дня)

### L1. `.github/workflows/web-ci.yml`

typecheck, lint, test, build на каждый PR.

### L2. Обновить `web/README.md`

Установка, скрипты, OpenAPI, E2E.

### L3. Создать `src/tests/fixtures.ts`

### L4. Создать `src/tests/api-mocks.ts`

---

## Порядок выполнения

```
A -> B -> C -> D -> E -> F -> G -> H -> I -> J -> K -> L
```

## Итоговая оценка: 14-18 дней
