# Выпуск DashaMail Go SDK 0.1.0

Единственный автор и правообладатель — DashaMail. Публикуемый репозиторий располагается по адресу `https://github.com/DashaMail/dashamail-rest-go`, а его корень содержит файлы каталога `dashamail-rest-go` вместе со скрытыми файлами. Каталог `verification` относится к комплекту проверки и в репозиторий не переносится.

Модуль объявлен как `github.com/DashaMail/dashamail-rest-go`; все примеры и импорты соответствуют этому пути. Используется стандартная библиотека Go, внешних зависимостей нет.

## Проверки перед тегом

```sh
go mod tidy
git diff --exit-code -- go.mod
gofmt -l .
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...
go build ./...
python3 scripts/generate.py --check
python3 scripts/audit.py
```

Перед тегом должны пройти:

1. Матрица `.github/workflows/ci.yml`: Go 1.21.x и stable на Linux, macOS и Windows.
2. Все автономные тесты, race detector и контрактная проверка 177 операций.
3. Сборка всех примеров и проверка внешнего модуля, подключающего SDK по пути `github.com/DashaMail/dashamail-rest-go`.
4. `go list -m all` должен выводить только `github.com/DashaMail/dashamail-rest-go`.
5. Опциональные живые проверки из README запускаются только с собственным ключом минимальных прав. По умолчанию тесты не отправляют письма и не меняют данные аккаунта.

На macOS со старым линковщиком Go 1.21 при ошибке `missing LC_UUID` используется внешний линковщик:

```sh
go test -count=1 -ldflags=-linkmode=external ./...
```

## Публикация

1. Создайте публичный репозиторий `github.com/DashaMail/dashamail-rest-go` в организации DashaMail и отправьте в его корень содержимое каталога `dashamail-rest-go`.
2. Дождитесь успешной матрицы CI и создайте тег:

```sh
git tag -a v0.1.0 -m "DashaMail Go SDK 0.1.0"
git push origin v0.1.0
```

3. Проверьте установку в чистом внешнем модуле без локального `replace`:

```sh
go get github.com/DashaMail/dashamail-rest-go@v0.1.0
go test ./...
```

4. После индексации убедитесь, что документация доступна на pkg.go.dev.

Создание удалённого репозитория, тега и публикация выполняются владельцем организации DashaMail.

## Обновление спецификации

Получите JSON по адресу из `spec/SOURCE.md`, сверьте изменения с документацией и замените `spec/openapi.json`. Если изменился контракт, обновите ожидаемое число операций в скриптах. Затем выполните:

```sh
python3 scripts/generate.py
python3 scripts/audit.py
go test ./...
```

Проверьте типы, выведенные из примеров, нестандартные поля, ответы 204, JSON-строки и операции с файлами. Генератор требует Python 3.10+ и `gofmt`.
