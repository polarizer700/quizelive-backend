# quizelive-backend

Go-модуль QuizeLive. Сейчас в нём фундамент и `admin-api`. `game-server` пока только точка входа: игровой хаб будет на следующем этапе, контракт кадров лежит в `proto/game/v1/game.proto`.

Слои, как в promosite-service: `cmd` → `transport` → `app` → `domain`, реализации в `infrastructure`. Зависимости направлены внутрь, границы проверяет `depguard`.

## Локальный запуск

```bash
cp .env.example .env
make docker-up
make tools
go run ./cmd/admin-api migrate
go run ./cmd/admin-api create-admin --email admin@quizelive.local --password 'change-me-now'
go run ./cmd/admin-api start
```

Postgres поднимается из `docker-compose-local.yml` на порту 5432. HTTP слушает `:8080`. Проверка: `GET /healthz`.

Access JWT живёт 15 минут и возвращается в теле. Refresh кладётся в cookie `quizelive_refresh` (`HttpOnly`, `SameSite=Strict`) и ротируется. Повтор уже отозванного refresh отзывает всю цепочку токенов пользователя.

Роли:

- `admin` управляет пользователями и всеми квизами
- `editor` управляет своими квизами
- `host` видит опубликованные квизы и получает host-токен для бесплатных и купленных игр

Вопрос — агрегат: варианты и допустимые текстовые ответы сохраняются вместе с ним. Host-токен выдаётся только для `published` квиза. Для платной игры нужен `price_kopecks = 0`, статус автора/админа или подтверждённая покупка.

`JWT_ED25519_SEED` в `.env.example` годится только для локальной разработки.

## Покупка игры через Robokassa

Секреты задаются только в `.env` локально и в `/etc/quizelive.env` на сервере:

```dotenv
KASSA_MERCHANT_LOGIN=quizlive
KASSA_PASSWORD_1=
KASSA_PASSWORD_2=
KASSA_TEST_MODE=true
KASSA_HASH_ALGORITHM=sha256
PUBLIC_LANDING_URL=http://127.0.0.1:3000
```

В технических настройках магазина указываются POST `ResultURL`, `SuccessURL` и `FailURL`:

```text
https://admin.quizlive.ru/api/v1/billing/robokassa/result
https://admin.quizlive.ru/api/v1/billing/robokassa/success
https://admin.quizlive.ru/api/v1/billing/robokassa/fail
```

Для теста используется тестовая пара паролей и `KASSA_TEST_MODE=true`. Для боевого режима на сервере меняются на боевые `KASSA_PASSWORD_1`, `KASSA_PASSWORD_2`, ставится `KASSA_TEST_MODE=false`, а `PUBLIC_LANDING_URL` должно быть `https://quizlive.ru`. `KASSA_MERCHANT_LOGIN` и алгоритм подписи должны совпадать с техническими настройками магазина. После изменения `/etc/quizelive.env` нужно перезапустить `quizelive-admin`.

Подтверждением платежа является только подписанный `ResultURL`. `SuccessURL` возвращает пользователя в студию, но сам доступ не открывает. Повторная обработка уведомления идемпотентна. Пока реализована разовая покупка игры; автопродление Pro требует отдельного контура.
