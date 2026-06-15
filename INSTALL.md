# Установка на чистый Ubuntu 24.04 (amd64)

> 🇬🇧 Вариант на английском доступен здесь: [INSTALL-EN.md](INSTALL-EN.md).

Инструкция для обоих вариантов утилиты (`python/` и `go/`). Сами утилиты
тривиальны — основной вес в рантайм-зависимости **MemProcFS** (`vmm.so` +
`leechcore.so`), которую обе версии загружают динамически.

Сборку из исходников (Go-бинарь, нативные библиотеки) см. в [BUILD.md](BUILD.md);
общее описание — в [README.md](README.md).

Зависимости нативных библиотек (по `ldd`):

| Библиотека | Зависит от |
|------------|-----------|
| `leechcore.so` | `libusb-1.0`, `libudev1`, `libcap2`, `libc` |
| `vmm.so`       | `leechcore.so`, `libm`, `libusb-1.0`, `libudev1`, `libcap2`, `libc` |
| go-бинарь      | только `libc` (libdl уже в glibc); `vmm.so` подхватывается в рантайме |

> Только **amd64** — `vmm.so`/`leechcore.so` собраны под x86_64.
> Они должны быть из **пропатченной** сборки 5.17 (официальные релизы снова
> блокируют дамп lsass).

---

## 1. Системные пакеты

```bash
sudo apt update

# Рантайм нативных библиотек MemProcFS — нужно для ОБЕИХ утилит
# (libudev1 и libcap2 уже есть в базовой Ubuntu):
sudo apt install -y libusb-1.0-0 git

# Только для Go-варианта (сборка cgo):
sudo apt install -y golang-go build-essential
```

Python 3.12 в Ubuntu 24.04 уже установлен — для Python-утилиты ставить ничего
не нужно (pip-зависимостей нет, см. `python/requirements.txt`).

---

## 2. Нативные библиотеки MemProcFS

### Вариант A — скопировать готовый `files/` (быстро, рекомендуется)

С рабочего хоста перенеси каталог `files/` пропатченной сборки в, например,
`/opt/memprocfs`:

```bash
sudo mkdir -p /opt/memprocfs
rsync -a user@old-host:/opt/memprocfs/memprocfs-5.17/build/MemProcFS/files/ /opt/memprocfs/
```

Минимально достаточно: `vmm.so`, `leechcore.so`, `info.db`, `Symbols/`
(плагины и python-обёртка не нужны — модуль minidump встроен в `vmm.so`).
Утилиты грузят `leechcore.so` первой и глобально, поэтому baked-in rpath
в `vmm.so` роли не играет.

### Вариант B — собрать из исходников с патчем

См. [BUILD.md](BUILD.md), раздел «Нативные библиотеки MemProcFS».

---

## 3. Каталог MemProcFS

```bash
export MPF_DIR=/opt/memprocfs        # чтобы не повторять --mpf-dir/-mpf-dir
```

---

## 4. Python-вариант

Сборка не нужна:

```bash
python3 python/pidmem-from-ramdump.py --mpf-dir /opt/memprocfs \
    /path/to/image.raw lsass.exe out.dmp
# каталог MemProcFS обязателен: флаг --mpf-dir или переменная MPF_DIR
```

---

## 5. Go-вариант

```bash
cd go
go build -trimpath -ldflags "-s -w" -o pidmem-from-ramdump ./cmd/pidmem-from-ramdump
./pidmem-from-ramdump -mpf-dir /opt/memprocfs /path/to/image.raw lsass.exe out.dmp
# -mpf-dir обязателен (или MPF_DIR)
```

Если не хочешь ставить Go на целевой хост — собери бинарь один раз где угодно
и просто скопируй: в рантайме ему нужны только `libc` и те же
`vmm.so`/`leechcore.so` (пакет `libusb-1.0-0`).

---

## 6. Проверка

```bash
./go/pidmem-from-ramdump                   # покажет usage
python3 python/pidmem-from-ramdump.py ...  # OK: PID <n> -> out.dmp (<N> байт)
xxd -l4 out.dmp                            # должно быть 'MDMP'
```

Тесты на новом хосте (нативная `vmm.so` и образ не нужны — граница замокана):

```bash
cd python && python3 -m unittest
cd go && go test ./...
# опциональный живой end-to-end (сам пропускается без переменных):
MPF_TEST_IMAGE=/path/to/image.raw MPF_TEST_PID=lsass.exe \
    MPF_DIR=/opt/memprocfs python3 -m unittest test_pidmem_from_ramdump.TestLiveEndToEnd
```

---

## Тонкости

- `MPF_DIR` удобнее, чем каждый раз указывать `--mpf-dir`/`-mpf-dir`.
- Предупреждение `libpdbcrust.so / Partial offline fallback symbols` —
  штатное, на извлечение minidump не влияет.
- Если код модулей в полученном дампе занулён (типично для дампов из
  физической RAM), дочинить его можно отдельными утилитами фикса минидампов из
  репозитория <https://github.com/hvprvtr/lsass-from-ram-fix> перед запуском
  pypykatz.
