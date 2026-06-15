# Сборка

> 🇬🇧 Вариант на английском доступен здесь: [BUILD-EN.md](BUILD-EN.md).

В проекте две реализации. Сами утилиты тривиальны — основной вес в
рантайм-зависимости **MemProcFS** (`vmm.so` + `leechcore.so`), которую обе
версии загружают динамически и которая **в сборке не участвует**.

> Только **amd64**: `vmm.so`/`leechcore.so` собраны под x86_64.

Установку системных пакетов и нативных библиотек см. в [INSTALL.md](INSTALL.md).

---

## Python-вариант

Сборка **не требуется** — это скрипт на чистой стандартной библиотеке
(`ctypes`, `argparse`, `os`, `sys`). Сторонних pip-пакетов нет
(см. `python/requirements.txt`). Достаточно Python 3.8+:

```bash
python3 python/pidmem-from-ramdump.py --mpf-dir DIR <образ> <pid|имя.exe> <выход.dmp>
```

---

## Go-вариант

Бинарь собирается через cgo (нужен системный C-компилятор: `build-essential`).
Нативные `vmm.so`/`leechcore.so` для сборки **не нужны** — они грузятся в
рантайме через `dlopen`; на этапе линковки требуется лишь `-ldl` (входит в
glibc).

```bash
cd go
go build -trimpath -ldflags "-s -w" -o pidmem-from-ramdump ./cmd/pidmem-from-ramdump
```

- `-trimpath` — убирает абсолютные пути из бинаря.
- `-ldflags "-s -w"` — выкидывает таблицы символов и DWARF, уменьшая размер.

Запуск:

```bash
./pidmem-from-ramdump -mpf-dir DIR <образ> <pid|имя.exe> <выход.dmp>
```

### Сборка один раз — запуск где угодно

Можно собрать бинарь на любом хосте с Go и просто скопировать на целевой: в
рантайме ему нужны только `libc` и те же `vmm.so`/`leechcore.so` (системный
пакет `libusb-1.0-0`). Ставить Go на целевой хост не обязательно.

Модуль: `pidmem-from-ramdump`, требуется **Go 1.22+** (см. `go/go.mod`).

---

## Нативные библиотеки MemProcFS (опционально, из исходников)

Если нет готового каталога `files/`, библиотеки можно собрать из исходников.
Склонировать LeechCore + MemProcFS **5.17**, применить патч, снимающий
блокировку дампа lsass (официальные релизы снова её вернули), и собрать:

```bash
sudo apt install -y build-essential libusb-1.0-0-dev pkg-config
cd <MemProcFS_source_root>          # каталог с подпапкой vmm/
patch -p1 < /path/to/remove-lsass-backdoor-5.17.patch
cd vmm && make                      # артефакты появятся в ../files/
```

Минимально достаточно: `vmm.so`, `leechcore.so`, `info.db`, `Symbols/`.

---

## Тесты

```bash
cd python && python3 -m unittest        # юнит- и «злые» тесты (по Бугаенко)
cd go && go test ./...
```

Нативная `vmm.so` и реальный образ **не нужны** — нативная граница замокана.

Опциональный живой end-to-end тест (сам пропускается без переменных):

```bash
MPF_TEST_IMAGE=/path/to/image.raw MPF_TEST_PID=lsass.exe \
    MPF_DIR=/opt/memprocfs \
    python3 -m unittest test_pidmem_from_ramdump.TestLiveEndToEnd -v
```

«Злые» тесты покрывают граничные случаи: `argv[0]` как опция, путь только с
обратными слешами, пустой/отрицательный/нечисловой PID, резолвер вернул 0 или
бросил исключение, пустой дамп (ничего не пишем), ошибки ридера/писателя,
нулевой/отрицательный chunk, «ленивый» короткий ридер (дамп не должен
обрезаться).
