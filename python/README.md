# pidmem-from-ramdump.py

Одной командой извлечь **minidump процесса по PID** (или имени) из образа
памяти, используя C-API MemProcFS (`vmm.so`) напрямую через `ctypes`.

Заменяет ручную возню: смонтировать образ через MemProcFS (FUSE), зайти в
каталог монтирования, найти подпапку нужного PID, скопировать
`minidump/minidump.dmp`, размонтировать. Всё это — в одну команду, **без
монтирования** и **без сборки python-биндинга `vmmpyc`**.

## Как работает

MemProcFS отдаёт minidump процесса как виртуальный файл
`\pid\<pid>\minidump\minidump.dmp`. Скрипт через `ctypes` грузит `vmm.so`,
инициализирует VMM на образе, резолвит PID (число или имя процесса) и читает
этот виртуальный файл напрямую в выходной файл.

## Зависимости

- **Python 3.8+** и только стандартная библиотека (см. `requirements.txt` —
  pip-пакетов нет).
- **Рантайм:** нативные `vmm.so` и `leechcore.so` из MemProcFS (загружаются
  через `ctypes`). Их нужно собрать/получить отдельно:
  <https://github.com/ufrisk/MemProcFS>.

```bash
pip install -r requirements.txt   # ничего не ставит — зависимостей нет
```

## Использование

```bash
python3 pidmem-from-ramdump.py --mpf-dir DIR <образ_памяти> <pid|имя.exe> <выход.dmp>
```

- `<образ_памяти>` — raw / crashdump / иной формат, поддерживаемый LeechCore.
- `<pid|имя.exe>` — числовой PID **или** имя процесса (резолв через
  `VMMDLL_PidGetFromName`).
- `<выход.dmp>` — куда записать minidump.
- `--mpf-dir` — каталог с `vmm.so`/`leechcore.so`. **Обязателен**: задаётся
  флагом или переменной окружения `$MPF_DIR`. Пути по умолчанию нет.

Пример:

```bash
python3 pidmem-from-ramdump.py \
    --mpf-dir /opt/memprocfs \
    winpmem-win11.raw lsass.exe out.dmp
# OK: PID 1016 -> out.dmp (84860928 байт)

# или через переменную окружения:
export MPF_DIR=/opt/memprocfs
python3 pidmem-from-ramdump.py winpmem-win11.raw lsass.exe out.dmp
```

Результат — обычный minidump (`MDMP`). Если код модулей в образе занулён
(типично для дампов из физической RAM), его можно дочинить утилитами фикса
минидампов из репозитория <https://github.com/hvprvtr/lsass-from-ram-fix>,
прежде чем скармливать pypykatz.

## Три неочевидных момента (важно при доработке)

1. **`argv[0]` для `VMMDLL_Initialize` — это опция, а не имя программы.**
   Библиотека парсит весь массив аргументов, включая нулевой (сам бинарь
   memprocfs кладёт туда `-printf`). Если положить имя программы —
   инициализация молча вернёт `NULL`.
2. **Нужен `VMMDLL_InitializePlugins`.** Минидамп отдаёт плагин; без
   инициализации плагинов каталога `minidump` просто нет.
3. **Путь VFS — с обратными слешами** (`\pid\..\minidump\minidump.dmp`).
   Вариант с `/` возвращает `0xC0000098 (FILE_INVALID)`.

## Тесты

```bash
# юнит- и злые тесты — нативная vmm.so и реальный дамп НЕ нужны (граница замокана):
python3 -m unittest test_pidmem_from_ramdump -v

# опциональный живой end-to-end тест (сам пропускается без переменных):
MPF_TEST_IMAGE=/path/to/image.raw MPF_TEST_PID=lsass.exe \
    MPF_DIR=/path/to/MemProcFS/files \
    python3 -m unittest test_pidmem_from_ramdump.TestLiveEndToEnd -v
```

Покрытие включает «злые» тесты (по методологии Бугаенко): `argv[0]` как опция,
путь только с обратными слешами, пустой/отрицательный/нечисловой PID, резолвер
вернул 0 или бросил исключение, пустой дамп (ничего не пишем), ошибки
ридера/писателя, нулевой/отрицательный chunk, «ленивый» короткий ридер
(дамп не должен обрезаться).

## Go-аналог

Эквивалент на Go — в `../go/` (та же логика, `vmm.so` через `dlopen` в
рантайме). На одном образе обе версии дают байт-в-байт идентичный minidump.
