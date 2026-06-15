#!/usr/bin/env python3
"""
Тесты для pidmem-from-ramdump.py.

Обычные тесты проверяют штатную логику; "злые" (Angry Tests) — граничные
случаи, некорректный ввод, сбои, EOF, исключения, дубли вызовов.

Нативная библиотека vmm.so и реальный образ памяти для этих тестов НЕ нужны:
граница с MemProcFS замокана. Реальная end-to-end проверка — отдельный тест,
который сам пропускается, если не заданы переменные окружения
MPF_TEST_IMAGE / MPF_TEST_PID (и опц. MPF_DIR).
"""
import importlib.util
import io
import os
import unittest

# Имя скрипта содержит дефис, поэтому грузим его через importlib, а не import.
_HERE = os.path.dirname(os.path.abspath(__file__))
_spec = importlib.util.spec_from_file_location(
    'pidmem_from_ramdump', os.path.join(_HERE, 'pidmem-from-ramdump.py'))
m = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(m)


class FakeVfs:
    """Имитация виртуального файла: отдаёт срез data по (offset, size)."""
    def __init__(self, data):
        self.data = data
        self.calls = []

    def read(self, path, size, offset):
        self.calls.append((path, size, offset))
        return self.data[offset:offset + size]


# --------------------------- build_init_argv ------------------------------

class TestBuildInitArgv(unittest.TestCase):
    def test_argv0_is_option_not_program_name(self):
        # Ключевой инвариант: нулевой аргумент — опция, а не имя программы.
        argv = m.build_init_argv('/img.raw')
        self.assertEqual(argv[0], '-printf')
        self.assertNotIn('pidmem-from-ramdump', argv)

    def test_contains_device_and_image(self):
        argv = m.build_init_argv('/path/to/img.raw')
        self.assertIn('-device', argv)
        self.assertEqual(argv[argv.index('-device') + 1], '/path/to/img.raw')

    # --- злые тесты ---
    def test_empty_image_raises(self):
        with self.assertRaises(ValueError):
            m.build_init_argv('')

    def test_image_with_spaces_preserved_as_single_arg(self):
        argv = m.build_init_argv('/has space/img.raw')
        self.assertIn('/has space/img.raw', argv)  # не разбито на два

    def test_every_arg_is_str(self):
        for a in m.build_init_argv('/x'):
            self.assertIsInstance(a, str)


# --------------------------- minidump_vfs_path ----------------------------

class TestMinidumpVfsPath(unittest.TestCase):
    def test_uses_backslashes(self):
        p = m.minidump_vfs_path(1016)
        self.assertEqual(p, r'\pid\1016\minidump\minidump.dmp')
        self.assertNotIn('/', p)

    # --- злые тесты ---
    def test_negative_pid_raises(self):
        with self.assertRaises(ValueError):
            m.minidump_vfs_path(-1)

    def test_bool_is_rejected(self):
        # bool — подкласс int, но это явно не PID.
        with self.assertRaises(TypeError):
            m.minidump_vfs_path(True)

    def test_string_pid_rejected(self):
        with self.assertRaises(TypeError):
            m.minidump_vfs_path('1016')

    def test_zero_pid_allowed(self):
        self.assertEqual(m.minidump_vfs_path(0), r'\pid\0\minidump\minidump.dmp')


# ------------------------------ resolve_pid -------------------------------

class TestResolvePid(unittest.TestCase):
    def test_numeric(self):
        self.assertEqual(m.resolve_pid('1016', None), 1016)

    def test_numeric_with_surrounding_spaces(self):
        self.assertEqual(m.resolve_pid('  1016  ', None), 1016)

    def test_name_resolved(self):
        self.assertEqual(m.resolve_pid('lsass.exe', lambda n: 1016), 1016)

    def test_name_passed_to_resolver(self):
        seen = {}
        m.resolve_pid('lsass.exe', lambda n: seen.setdefault('n', n) or 7)
        self.assertEqual(seen['n'], 'lsass.exe')

    # --- злые тесты ---
    def test_name_not_found_raises(self):
        with self.assertRaises(RuntimeError):
            m.resolve_pid('nope.exe', lambda n: 0)

    def test_name_without_resolver_raises(self):
        with self.assertRaises(RuntimeError):
            m.resolve_pid('lsass.exe', None)

    def test_empty_raises(self):
        with self.assertRaises(ValueError):
            m.resolve_pid('   ', None)

    def test_negative_numeric_raises(self):
        with self.assertRaises(ValueError):
            m.resolve_pid('-3', None)

    def test_resolver_exception_propagates(self):
        def boom(n):
            raise OSError('vmm died')
        with self.assertRaises(OSError):
            m.resolve_pid('lsass.exe', boom)


# ------------------------------ dump_minidump -----------------------------

class TestDumpMinidump(unittest.TestCase):
    def test_full_read_small_chunk(self):
        data = bytes(range(256)) * 10  # 2560 байт
        vfs = FakeVfs(data)
        out = io.BytesIO()
        n = m.dump_minidump(vfs.read, 1016, out, chunk=100)
        self.assertEqual(n, len(data))
        self.assertEqual(out.getvalue(), data)

    def test_exact_multiple_of_chunk(self):
        data = b'A' * 300
        vfs = FakeVfs(data)
        out = io.BytesIO()
        n = m.dump_minidump(vfs.read, 1, out, chunk=100)
        self.assertEqual(n, 300)
        # последний значимый чанк — ровно chunk; затем пустое чтение = EOF
        self.assertEqual(vfs.calls[-1], (m.minidump_vfs_path(1), 100, 300))

    def test_offsets_progress(self):
        vfs = FakeVfs(b'X' * 250)
        m.dump_minidump(vfs.read, 1, io.BytesIO(), chunk=100)
        offsets = [c[2] for c in vfs.calls]
        self.assertEqual(offsets, [0, 100, 200, 250])

    def test_path_uses_backslash(self):
        vfs = FakeVfs(b'data')
        m.dump_minidump(vfs.read, 1016, io.BytesIO(), chunk=4)
        self.assertTrue(vfs.calls[0][0].startswith('\\pid\\1016\\'))

    # --- злые тесты ---
    def test_empty_dump_raises_and_writes_nothing(self):
        vfs = FakeVfs(b'')
        out = io.BytesIO()
        with self.assertRaises(RuntimeError):
            m.dump_minidump(vfs.read, 1016, out, chunk=100)
        self.assertEqual(out.getvalue(), b'')

    def test_reader_exception_propagates(self):
        def boom(path, size, offset):
            raise OSError('read fault')
        with self.assertRaises(OSError):
            m.dump_minidump(boom, 1, io.BytesIO(), chunk=100)

    def test_zero_chunk_raises(self):
        with self.assertRaises(ValueError):
            m.dump_minidump(FakeVfs(b'x').read, 1, io.BytesIO(), chunk=0)

    def test_negative_chunk_raises(self):
        with self.assertRaises(ValueError):
            m.dump_minidump(FakeVfs(b'x').read, 1, io.BytesIO(), chunk=-5)

    def test_short_read_midstream_does_not_truncate(self):
        # "Ленивый" ридер отдаёт максимум 30 байт за раз, даже если просят больше.
        # Раньше ранний выход по короткому чтению обрезал бы дамп — проверяем,
        # что теперь весь объём вычитывается до настоящего EOF.
        full = b'Z' * 130

        class LazyVfs:
            def __init__(self, data):
                self.data = data

            def read(self, path, size, offset):
                return self.data[offset:offset + min(size, 30)]

        out = io.BytesIO()
        n = m.dump_minidump(LazyVfs(full).read, 1, out, chunk=100)
        self.assertEqual(n, 130)
        self.assertEqual(out.getvalue(), full)

    def test_invalid_pid_propagates_from_path(self):
        with self.assertRaises(ValueError):
            m.dump_minidump(FakeVfs(b'x').read, -1, io.BytesIO(), chunk=10)


# --------------------- live end-to-end (опц., self-skip) ------------------

@unittest.skipUnless(os.environ.get('MPF_TEST_IMAGE') and os.environ.get('MPF_TEST_PID'),
                     'нет MPF_TEST_IMAGE/MPF_TEST_PID — живой тест пропущен')
class TestLiveEndToEnd(unittest.TestCase):
    def test_extract_real_minidump(self):
        import tempfile
        image = os.environ['MPF_TEST_IMAGE']
        pid_or_name = os.environ['MPF_TEST_PID']
        mpf_dir = os.environ.get('MPF_DIR', m.DEFAULT_MPF_DIR)
        vmm = m.Vmm(mpf_dir, image)
        try:
            pid = m.resolve_pid(pid_or_name, vmm.pid_from_name)
            with tempfile.NamedTemporaryFile(suffix='.dmp', delete=False) as tf:
                out = tf.name
            with open(out, 'wb') as f:
                n = m.dump_minidump(vmm.read, pid, f)
            self.assertGreater(n, 0)
            with open(out, 'rb') as f:
                self.assertEqual(f.read(4), b'MDMP')  # валидный minidump
            os.unlink(out)
        finally:
            vmm.close()


if __name__ == '__main__':
    unittest.main()
