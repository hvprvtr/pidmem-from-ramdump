#!/usr/bin/env python3
"""
pidmem-from-ramdump.py — одной командой извлечь minidump процесса по PID из
образа памяти, используя C-API MemProcFS (vmm.so) напрямую через ctypes.

Без FUSE-монтирования и без сборки python-биндинга vmmpyc: MemProcFS отдаёт
minidump процесса как виртуальный файл \\pid\\<pid>\\minidump\\minidump.dmp,
и мы читаем его через VMMDLL_VfsReadU.

Использование:
    python3 pidmem-from-ramdump.py --mpf-dir /path/to/MemProcFS/files \
        <образ_памяти> <pid|имя.exe> <выходной.dmp>

Каталог MemProcFS (где лежат vmm.so/leechcore.so) ОБЯЗАТЕЛЕН: задаётся
флагом --mpf-dir или переменной окружения MPF_DIR. Пути по умолчанию нет.
"""
import argparse
import ctypes
import os
import sys

CHUNK = 16 * 1024 * 1024  # 16 МБ за чтение


# --------------------------------------------------------------------------
# Чистая логика (без нативной библиотеки) — легко тестируется.
# --------------------------------------------------------------------------

def build_init_argv(image_path):
    """Аргументы для VMMDLL_Initialize.

    ВАЖНО: VMMDLL_Initialize парсит ВЕСЬ массив как опции, включая argv[0]
    (сам бинарь memprocfs кладёт в szArgs[0] строку "-printf", а НЕ имя
    программы). Если в argv[0] положить имя — парсер падает и вернёт NULL.
    """
    if not image_path:
        raise ValueError('пустой путь к образу')
    return ['-printf', '-device', image_path, '-waitinitialize']


def minidump_vfs_path(pid):
    """Путь к виртуальному файлу minidump.

    VFS-API MemProcFS использует ОБРАТНЫЙ слеш как разделитель — путь с '/'
    возвращает 0xC0000098 (FILE_INVALID).
    """
    if not isinstance(pid, int) or isinstance(pid, bool):
        raise TypeError('pid должен быть int')
    if pid < 0:
        raise ValueError('pid не может быть отрицательным')
    return '\\pid\\%d\\minidump\\minidump.dmp' % pid


def resolve_pid(pid_or_name, name_resolver):
    """Вернуть числовой PID. Если задано число — оно; иначе резолв по имени.

    name_resolver: callable(name)->int, возвращает 0 если процесс не найден.
    """
    s = str(pid_or_name).strip()
    if not s:
        raise ValueError('пустой PID/имя')
    try:
        pid = int(s)
    except ValueError:
        pid = None
    if pid is not None:
        if pid < 0:
            raise ValueError('pid не может быть отрицательным: %d' % pid)
        return pid
    if name_resolver is None:
        raise RuntimeError('резолв по имени недоступен')
    found = name_resolver(s)
    if not found:
        raise RuntimeError('процесс "%s" не найден в образе' % s)
    return found


def dump_minidump(read_fn, pid, out_file, chunk=CHUNK):
    """Прочитать minidump процесса чанками через read_fn и записать в out_file.

    read_fn: callable(vfs_path:str, size:int, offset:int) -> bytes
             (пустые bytes означают EOF).
    out_file: открытый бинарный файл-объект (есть .write).
    Возвращает число записанных байт. Бросает RuntimeError, если дамп пуст.
    """
    if chunk <= 0:
        raise ValueError('chunk должен быть > 0')
    path = minidump_vfs_path(pid)
    total = 0
    while True:
        data = read_fn(path, chunk, total)
        if not data:          # пустое чтение = EOF
            break
        out_file.write(data)
        total += len(data)
    if total == 0:
        raise RuntimeError(
            'minidump пуст — у PID %d нет minidump.dmp (нет такого процесса, '
            'либо сборка MemProcFS без minidump-плагина)' % pid)
    return total


# --------------------------------------------------------------------------
# Нативная часть — тонкая обёртка над vmm.so.
# --------------------------------------------------------------------------

class Vmm:
    def __init__(self, mpf_dir, image_path):
        if not os.path.isfile(os.path.join(mpf_dir, 'vmm.so')):
            raise FileNotFoundError(
                'vmm.so не найден в %s — укажи --mpf-dir' % mpf_dir)
        # leechcore.so грузим первой и глобально, чтобы vmm.so нашёл символы.
        ctypes.CDLL(os.path.join(mpf_dir, 'leechcore.so'), mode=ctypes.RTLD_GLOBAL)
        vmm = ctypes.CDLL(os.path.join(mpf_dir, 'vmm.so'), mode=ctypes.RTLD_GLOBAL)
        vmm.VMMDLL_Initialize.restype = ctypes.c_void_p
        vmm.VMMDLL_Initialize.argtypes = [ctypes.c_uint32, ctypes.POINTER(ctypes.c_char_p)]
        vmm.VMMDLL_Close.argtypes = [ctypes.c_void_p]
        vmm.VMMDLL_InitializePlugins.restype = ctypes.c_bool
        vmm.VMMDLL_InitializePlugins.argtypes = [ctypes.c_void_p]
        vmm.VMMDLL_VfsReadU.restype = ctypes.c_uint32  # NTSTATUS
        vmm.VMMDLL_VfsReadU.argtypes = [
            ctypes.c_void_p, ctypes.c_char_p, ctypes.c_char_p,
            ctypes.c_uint32, ctypes.POINTER(ctypes.c_uint32), ctypes.c_uint64]
        self._has_pidname = hasattr(vmm, 'VMMDLL_PidGetFromName')
        if self._has_pidname:
            vmm.VMMDLL_PidGetFromName.restype = ctypes.c_bool
            vmm.VMMDLL_PidGetFromName.argtypes = [
                ctypes.c_void_p, ctypes.c_char_p, ctypes.POINTER(ctypes.c_uint32)]
        self.vmm = vmm

        argv_list = [a.encode() for a in build_init_argv(image_path)]
        argv = (ctypes.c_char_p * len(argv_list))(*argv_list)
        h = vmm.VMMDLL_Initialize(len(argv_list), argv)
        if not h:
            raise RuntimeError('VMMDLL_Initialize failed (неверный образ/путь?)')
        self.h = ctypes.c_void_p(h)
        if not vmm.VMMDLL_InitializePlugins(self.h):
            raise RuntimeError('VMMDLL_InitializePlugins failed')

    def pid_from_name(self, name):
        if not self._has_pidname:
            raise RuntimeError('резолв по имени недоступен в этой сборке vmm.so')
        pid = ctypes.c_uint32(0)
        if not self.vmm.VMMDLL_PidGetFromName(self.h, name.encode(), ctypes.byref(pid)):
            return 0
        return pid.value

    def read(self, vfs_path, size, offset):
        buf = ctypes.create_string_buffer(size)
        cb = ctypes.c_uint32(0)
        self.vmm.VMMDLL_VfsReadU(self.h, vfs_path.encode(), buf, size,
                                 ctypes.byref(cb), offset)
        return buf.raw[:cb.value]

    def close(self):
        if getattr(self, 'h', None):
            self.vmm.VMMDLL_Close(self.h)
            self.h = None


def main(argv=None):
    ap = argparse.ArgumentParser()
    ap.add_argument('image', help='образ памяти (raw/crashdump/...)')
    ap.add_argument('pid', help='PID (число) или имя процесса, напр. lsass.exe')
    ap.add_argument('out', help='выходной minidump')
    ap.add_argument('--mpf-dir', default=os.environ.get('MPF_DIR'),
                    help='каталог MemProcFS с vmm.so/leechcore.so '
                         '(обязателен; можно задать через $MPF_DIR)')
    args = ap.parse_args(argv)

    if not args.mpf_dir:
        ap.error('не указан каталог MemProcFS — задайте --mpf-dir DIR '
                 'или переменную окружения MPF_DIR')

    try:
        vmm = Vmm(args.mpf_dir, args.image)
    except FileNotFoundError as e:
        sys.exit(str(e))
    try:
        pid = resolve_pid(args.pid, vmm.pid_from_name)
        with open(args.out, 'wb') as f:
            n = dump_minidump(vmm.read, pid, f)
        print('OK: PID %d -> %s (%d байт)' % (pid, args.out, n))
    finally:
        vmm.close()


if __name__ == '__main__':
    main()
