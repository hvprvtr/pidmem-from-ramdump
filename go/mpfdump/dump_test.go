package mpfdump

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// fakeVfs имитирует виртуальный файл: отдаёт срез data по (offset, size).
type fakeVfs struct {
	data  []byte
	calls []call
}

type call struct {
	path   string
	size   uint32
	offset uint64
}

func (f *fakeVfs) VfsRead(path string, size uint32, offset uint64) ([]byte, error) {
	f.calls = append(f.calls, call{path, size, offset})
	if offset >= uint64(len(f.data)) {
		return nil, nil
	}
	end := offset + uint64(size)
	if end > uint64(len(f.data)) {
		end = uint64(len(f.data))
	}
	return f.data[offset:end], nil
}

// ------------------------------ BuildInitArgs ------------------------------

func TestBuildInitArgs_Argv0IsOption(t *testing.T) {
	args, err := BuildInitArgs("/img.raw")
	if err != nil {
		t.Fatal(err)
	}
	if args[0] != "-printf" {
		t.Fatalf("argv[0] должен быть опцией -printf, а не именем программы; получили %q", args[0])
	}
	for _, a := range args {
		if strings.Contains(a, "pidmem-from-ramdump") {
			t.Fatalf("имя программы просочилось в argv: %v", args)
		}
	}
}

func TestBuildInitArgs_ContainsDeviceAndImage(t *testing.T) {
	args, _ := BuildInitArgs("/path/to/img.raw")
	idx := -1
	for i, a := range args {
		if a == "-device" {
			idx = i
		}
	}
	if idx < 0 || args[idx+1] != "/path/to/img.raw" {
		t.Fatalf("ожидали -device /path/to/img.raw, получили %v", args)
	}
}

// злой: пустой образ
func TestBuildInitArgs_EmptyImage(t *testing.T) {
	if _, err := BuildInitArgs(""); err == nil {
		t.Fatal("ожидали ошибку для пустого образа")
	}
}

// злой: пробелы в пути не должны расщеплять аргумент
func TestBuildInitArgs_SpacesPreserved(t *testing.T) {
	args, _ := BuildInitArgs("/has space/img.raw")
	found := false
	for _, a := range args {
		if a == "/has space/img.raw" {
			found = true
		}
	}
	if !found {
		t.Fatalf("путь с пробелом расщеплён: %v", args)
	}
}

// ----------------------------- MinidumpVfsPath -----------------------------

func TestMinidumpVfsPath_Backslashes(t *testing.T) {
	p := MinidumpVfsPath(1016)
	if p != `\pid\1016\minidump\minidump.dmp` {
		t.Fatalf("неверный путь: %q", p)
	}
	if strings.Contains(p, "/") {
		t.Fatalf("в пути не должно быть '/': %q", p)
	}
}

func TestMinidumpVfsPath_Zero(t *testing.T) {
	if MinidumpVfsPath(0) != `\pid\0\minidump\minidump.dmp` {
		t.Fatal("неверный путь для pid=0")
	}
}

// ------------------------------- ResolvePID --------------------------------

func TestResolvePID_Numeric(t *testing.T) {
	pid, err := ResolvePID("1016", nil)
	if err != nil || pid != 1016 {
		t.Fatalf("ожидали 1016, got %d err=%v", pid, err)
	}
}

func TestResolvePID_NumericWithSpaces(t *testing.T) {
	pid, err := ResolvePID("  1016  ", nil)
	if err != nil || pid != 1016 {
		t.Fatalf("ожидали 1016, got %d err=%v", pid, err)
	}
}

func TestResolvePID_Name(t *testing.T) {
	var seen string
	pid, err := ResolvePID("lsass.exe", func(n string) (uint32, error) {
		seen = n
		return 1016, nil
	})
	if err != nil || pid != 1016 {
		t.Fatalf("ожидали 1016, got %d err=%v", pid, err)
	}
	if seen != "lsass.exe" {
		t.Fatalf("резолверу передали %q", seen)
	}
}

// злой: имя не найдено (резолвер вернул 0)
func TestResolvePID_NameNotFound(t *testing.T) {
	if _, err := ResolvePID("nope.exe", func(string) (uint32, error) { return 0, nil }); err == nil {
		t.Fatal("ожидали ошибку 'не найден'")
	}
}

// злой: имя без резолвера
func TestResolvePID_NameNoResolver(t *testing.T) {
	if _, err := ResolvePID("lsass.exe", nil); err == nil {
		t.Fatal("ожидали ошибку про недоступный резолв")
	}
}

// злой: пустой ввод
func TestResolvePID_Empty(t *testing.T) {
	if _, err := ResolvePID("   ", nil); err == nil {
		t.Fatal("ожидали ошибку для пустого ввода")
	}
}

// злой: отрицательный PID
func TestResolvePID_Negative(t *testing.T) {
	if _, err := ResolvePID("-3", nil); err == nil {
		t.Fatal("ожидали ошибку для отрицательного pid")
	}
}

// злой: резолвер вернул ошибку — она должна пробрасываться
func TestResolvePID_ResolverError(t *testing.T) {
	want := errors.New("vmm died")
	if _, err := ResolvePID("lsass.exe", func(string) (uint32, error) { return 0, want }); !errors.Is(err, want) {
		t.Fatalf("ожидали проброс ошибки резолвера, got %v", err)
	}
}

// ------------------------------ DumpMinidump -------------------------------

func TestDumpMinidump_Full(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789"), 256) // 2560 байт
	f := &fakeVfs{data: data}
	var out bytes.Buffer
	n, err := DumpMinidump(f, 1016, &out, 100)
	if err != nil {
		t.Fatal(err)
	}
	if n != int64(len(data)) || !bytes.Equal(out.Bytes(), data) {
		t.Fatalf("несовпадение: n=%d len=%d equal=%v", n, len(data), bytes.Equal(out.Bytes(), data))
	}
}

func TestDumpMinidump_ExactMultiple(t *testing.T) {
	f := &fakeVfs{data: bytes.Repeat([]byte("A"), 300)}
	var out bytes.Buffer
	n, err := DumpMinidump(f, 1, &out, 100)
	if err != nil || n != 300 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	last := f.calls[len(f.calls)-1]
	if last.offset != 300 { // последнее чтение на EOF
		t.Fatalf("последнее чтение не на EOF: offset=%d", last.offset)
	}
}

func TestDumpMinidump_OffsetsProgress(t *testing.T) {
	f := &fakeVfs{data: bytes.Repeat([]byte("X"), 250)}
	DumpMinidump(f, 1, &bytes.Buffer{}, 100)
	var offs []uint64
	for _, c := range f.calls {
		offs = append(offs, c.offset)
	}
	want := []uint64{0, 100, 200, 250}
	if len(offs) != len(want) {
		t.Fatalf("offsets=%v want=%v", offs, want)
	}
	for i := range want {
		if offs[i] != want[i] {
			t.Fatalf("offsets=%v want=%v", offs, want)
		}
	}
}

func TestDumpMinidump_PathBackslash(t *testing.T) {
	f := &fakeVfs{data: []byte("data")}
	DumpMinidump(f, 1016, &bytes.Buffer{}, 4)
	if !strings.HasPrefix(f.calls[0].path, `\pid\1016\`) {
		t.Fatalf("путь без обратных слешей: %q", f.calls[0].path)
	}
}

// злой: пустой дамп
func TestDumpMinidump_Empty(t *testing.T) {
	f := &fakeVfs{data: nil}
	var out bytes.Buffer
	if _, err := DumpMinidump(f, 1016, &out, 100); err == nil {
		t.Fatal("ожидали ошибку для пустого дампа")
	}
	if out.Len() != 0 {
		t.Fatal("в пустом дампе ничего не должно записаться")
	}
}

// злой: ридер вернул ошибку
func TestDumpMinidump_ReaderError(t *testing.T) {
	want := errors.New("read fault")
	r := readerFunc(func(string, uint32, uint64) ([]byte, error) { return nil, want })
	if _, err := DumpMinidump(r, 1, &bytes.Buffer{}, 100); !errors.Is(err, want) {
		t.Fatalf("ожидали проброс ошибки ридера, got %v", err)
	}
}

// злой: writer вернул ошибку
func TestDumpMinidump_WriterError(t *testing.T) {
	f := &fakeVfs{data: bytes.Repeat([]byte("Z"), 50)}
	if _, err := DumpMinidump(f, 1, failWriter{}, 10); err == nil {
		t.Fatal("ожидали ошибку записи")
	}
}

// злой: некорректный chunk
func TestDumpMinidump_BadChunk(t *testing.T) {
	for _, c := range []int{0, -5} {
		if _, err := DumpMinidump(&fakeVfs{data: []byte("x")}, 1, &bytes.Buffer{}, c); err == nil {
			t.Fatalf("ожидали ошибку для chunk=%d", c)
		}
	}
}

// злой: «ленивый» ридер отдаёт меньше запрошенного — не должно обрезать дамп
func TestDumpMinidump_ShortReadNoTruncate(t *testing.T) {
	full := bytes.Repeat([]byte("Z"), 130)
	r := readerFunc(func(path string, size uint32, offset uint64) ([]byte, error) {
		if size > 30 {
			size = 30
		}
		if offset >= uint64(len(full)) {
			return nil, nil
		}
		end := offset + uint64(size)
		if end > uint64(len(full)) {
			end = uint64(len(full))
		}
		return full[offset:end], nil
	})
	var out bytes.Buffer
	n, err := DumpMinidump(r, 1, &out, 100)
	if err != nil || n != 130 || !bytes.Equal(out.Bytes(), full) {
		t.Fatalf("обрезано: n=%d err=%v equal=%v", n, err, bytes.Equal(out.Bytes(), full))
	}
}

// --- вспомогательное ---

type readerFunc func(string, uint32, uint64) ([]byte, error)

func (f readerFunc) VfsRead(p string, s uint32, o uint64) ([]byte, error) { return f(p, s, o) }

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }
