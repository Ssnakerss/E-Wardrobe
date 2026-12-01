# План: недостающий backend-функционал

**Дата:** 2026-12-01  
**Источник:** анализ `docs/` (mvp.md, architecture.md, backend-implementation-plan.md, sync.md, openapi.yaml)  
**Текущее состояние:** P0 (auth + categories) закрыт, sqlc Identity/Categories/Sync — реальные. Items/Photos sqlc — стабы, endpoints отдают 500.

---

## Приоритеты

| # | Задача | Приоритет | Зависимости |
|---|---|---|---|
| 1 | sqlc: сгенерировать запросы Items/Photos | P0 | — |
| 2 | Фикс PullSnapshotter: userID из placeholder → из контекста | P0 | 1 |
| 3 | Фикс ContentHash: placeholder → crypto/sha256 | P1 | — |
| 4 | Фикс EXIF orientation: placeholder → реальная реализация | P2 | — |
| 5 | Переместить миграции в корневой migrations/ | P1 | — |
| 6 | Rate limiting для auth endpoints | P1 | — |
| 7 | CLI wardrobe invite create/revoke | P1 | — |
| 8 | Reconciliation orphan files | P2 | — |

---

## Задача 1. sqlc: сгенерировать запросы Items/Photos

**Проблема:** `backend/internal/platform/database/sqlc/models.go` содержит `// placeholders for sqlc generated code`. Файлы `queries_items.go` и `queries_photos.go` не существуют. Репозитории `items` и `photos` вызывают методы `q.CreateItem`, `q.UpdateItem`, `q.ListItems` и т.д., которых нет в сгенерированном коде → 500 на всех items/photos endpoints.

**Что проверить:** `sql/queries/items.sql` и `sql/queries/photos.sql` — SQL-файлы запросов существуют? Если да — запустить `sqlc generate`.

**Шаги:**
1. Проверить наличие SQL-файлов в `backend/sql/queries/items.sql` и `photos.sql`
2. Если SQL-файлы есть — запустить `sqlc generate`
3. Если SQL-файлов нет — написать SQL-запросы для всех репозиторных методов:
   - `items`: CreateItem, GetItem, UpdateItem, SoftDeleteItem, ArchiveItem, UnarchiveItem, ListItems, CountItems, ListStorageLocationSuggestions
   - `photos`: CreatePhoto, GetPhoto, GetPhotoByItem, UpdatePhoto, SoftDeletePhoto, UpdatePhotoSortOrder
4. Закоммитить сгенерированный код
5. Прогнать `go build ./...` и `go test ./...`

**Критерий готовности:** `go build ./...` без ошибок, `go test ./...` зелёные, items/photos endpoints не отдают 500.

---

## Задача 2. Фикс PullSnapshotter: userID из placeholder → из контекста

**Проблема:** `backend/internal/sync/pull.go:79,100,151` — `UserID: id` где `id` — это `entityID`, а не `userID`. Запрос `GetCategory(ctx, GetCategoryParams{ID: id, UserID: id})` ищет категорию с UUID entity как userID → всегда `ErrNotFound`.

**Шаги:**
1. `PullSnapshotter` должен получать `userID` в конструктор или в метод `GetChangeSnapshots`
2. Заменить `UserID: id` на `UserID: userID` во всех трёх snapshot-функциях
3. Добавить тест: pull сущности другого пользователя не возвращает данные

**Критерий готовности:** `Pull` возвращает корректные snapshot'ы для всех сущностей.

---

## Задача 3. Фикс ContentHash: placeholder → crypto/sha256

**Проблема:** `backend/internal/photos/image.go:240-243` — `ContentHash` использует `fmt.Sprintf("%x", data[:min(32, len(data))])` вместо `crypto/sha256`. Это ломает дедупликацию и ключи файлов.

**Шаги:**
1. Заменить на `sha256.Sum256(data)`
2. Обновить тесты, если есть

**Критерий готовности:** `ContentHash` возвращает корректный SHA-256 хеш.

---

## Задача 4. Фикс EXIF orientation

**Проблема:** `backend/internal/photos/image.go:216-222` — `applyOrientation` — плейсхолдер. Фото с телефона перевёрнуты.

**Шаги:**
1. Парсить EXIF orientation tag
2. Применять rotate/flip перед обработкой изображения
3. Удалить EXIF с геолокацией перед сохранением (mvp.md §8)

**Критерий готовности:** Фото с телефона отображаются в правильной ориентации.

---

## Задача 5. Переместить миграции в корневой migrations/

**Проблема:** Миграции лежат в `backend/internal/platform/migration/migrations` вместо корня `migrations/` (architecture.md §3). `sqlc.yaml` указывает `schema: ./internal/platform/migration/migrations`.

**Шаги:**
1. Переместить `00001_identity.sql`, `00002_wardrobe.sql`, `00003_sync.sql` в корень `migrations/`
2. Обновить `sqlc.yaml`: `schema: ../../migrations`
3. Обновить `migration/migration.go`: путь к миграциям
4. Обновить `backend/Makefile` (если есть)

**Критерий готовности:** Миграции в `migrations/`, `go build ./...` работает.

---

## Задача 6. Rate limiting

**Проблема:** `docs/backend-implementation-plan.md` требует rate limiting для login, register, invitation validate, recovery validate/complete. В текущем коде нет.

**Шаги:**
1. Создать `internal/auth/ratelimit.go` с in-memory limiter
2. Добавить middleware для rate limiting
3. Настроить пороги для каждого endpoint
4. Добавить поддержку trusted proxies

**Критерий готовности:** 429 возвращается при превышении лимитов.

---

## Задача 7. CLI wardrobe invite create/revoke

**Проблема:** `cmd/wardrobe/main.go` — плейсхолдеры для `invite` и `recovery` (mvp.md §4).

**Шаги:**
1. Реализовать `invite create --email user@example.com --expires 168h`
2. Реализовать `invite revoke <token>`
3. Использовать `auth.CreateInvitation` и `auth.RevokeInvitation`

**Критерий готовности:** CLI создаёт приглашения и выводит токен.

---

## Задача 8. Reconciliation orphan files

**Проблема:** `docs/backend-implementation-plan.md` требует periodic reconciliation-задачу для удаления осиротевших файлов.

**Шаги:**
1. Создать `internal/platform/storage/reconcile.go`
2. Сканировать photo-storage и сравнивать с БД
3. Удалять файлы, у которых нет metadata в БД

**Критерий готовности:** Одротевшие файлы удаляются при запуске reconciliation.

---

## Порядок выполнения

```
1 (sqlc items/photos)
  ↓
2 (PullSnapshotter fix)
  ↓
3 (ContentHash fix)
  ↓
4 (EXIF orientation)
  ↓
5 (migrations path)
  ↓
6 (rate limiting)
  ↓
7 (CLI invite)
  ↓
8 (reconciliation)
```

**Минимальный рабочий прогон:** 1 → 2 → 3 — после этого веб-клиент может полностью управлять гардеробом (вещи, фото, категории, синхронизация).
