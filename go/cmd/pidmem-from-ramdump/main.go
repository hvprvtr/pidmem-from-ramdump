// pidmem-from-ramdump — одной командой извлечь minidump процесса по PID из
// образа памяти через C-API MemProcFS (vmm.so), загружаемый в рантайме по dlopen.
//
// Аналог pidmem-from-ramdump.py. Нативные vmm.so/leechcore.so не нужны для
// сборки (грузятся в рантайме); чистая логика в пакете mpfdump тестируется без них.
//
// Сборка:  go build -o pidmem-from-ramdump ./cmd/pidmem-from-ramdump
// Запуск:  ./pidmem-from-ramdump -mpf-dir DIR <образ> <pid|имя.exe> <выход.dmp>
//          (каталог MemProcFS обязателен: флаг -mpf-dir или переменная $MPF_DIR)
package main

/*
#cgo LDFLAGS: -ldl
#include <dlfcn.h>
#include <stdlib.h>

// Вызовы через указатели, полученные dlsym (сигнатуры VMMDLL_*).
static void* w_init(void* f, unsigned int argc, char** argv) {
    return ((void*(*)(unsigned int, char**))f)(argc, argv);
}
static int w_initplugins(void* f, void* h) {
    return ((int(*)(void*))f)(h);
}
static void w_close(void* f, void* h) {
    ((void(*)(void*))f)(h);
}
static int w_pidname(void* f, void* h, char* name, unsigned int* pid) {
    return ((int(*)(void*, char*, unsigned int*))f)(h, name, pid);
}
static unsigned int w_vfsread(void* f, void* h, char* path, unsigned char* buf,
                              unsigned int cb, unsigned int* pcb, unsigned long long off) {
    return ((unsigned int(*)(void*, char*, unsigned char*, unsigned int, unsigned int*, unsigned long long))f)(h, path, buf, cb, pcb, off);
}
*/
import "C"

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"pidmem-from-ramdump/mpfdump"
)

const chunk = 16 * 1024 * 1024

// mpfDirFromEnv — каталог MemProcFS из $MPF_DIR (пусто, если не задан).
// Зашитого пути по умолчанию нет: каталог обязателен к указанию.
func mpfDirFromEnv() string {
	return os.Getenv("MPF_DIR")
}

// vmm — тонкая обёртка над vmm.so, реализует mpfdump.VfsReader.
type vmm struct {
	lib        unsafe.Pointer
	h          unsafe.Pointer
	symVfsRead unsafe.Pointer
	symPidName unsafe.Pointer
	symClose   unsafe.Pointer
}

func dlsym(lib unsafe.Pointer, name string) (unsafe.Pointer, error) {
	cn := C.CString(name)
	defer C.free(unsafe.Pointer(cn))
	p := C.dlsym(lib, cn)
	if p == nil {
		return nil, fmt.Errorf("символ %s не найден в vmm.so", name)
	}
	return p, nil
}

func openVmm(mpfDir, image string) (*vmm, error) {
	if _, err := os.Stat(filepath.Join(mpfDir, "vmm.so")); err != nil {
		return nil, fmt.Errorf("vmm.so не найден в %s — укажи -mpf-dir", mpfDir)
	}
	// leechcore.so — первой и глобально, чтобы vmm.so нашёл символы.
	lc := C.CString(filepath.Join(mpfDir, "leechcore.so"))
	defer C.free(unsafe.Pointer(lc))
	if C.dlopen(lc, C.RTLD_NOW|C.RTLD_GLOBAL) == nil {
		return nil, fmt.Errorf("dlopen leechcore.so failed")
	}
	vp := C.CString(filepath.Join(mpfDir, "vmm.so"))
	defer C.free(unsafe.Pointer(vp))
	lib := C.dlopen(vp, C.RTLD_NOW|C.RTLD_GLOBAL)
	if lib == nil {
		return nil, fmt.Errorf("dlopen vmm.so failed")
	}

	symInit, err := dlsym(lib, "VMMDLL_Initialize")
	if err != nil {
		return nil, err
	}
	symPlugins, err := dlsym(lib, "VMMDLL_InitializePlugins")
	if err != nil {
		return nil, err
	}
	v := &vmm{lib: lib}
	if v.symVfsRead, err = dlsym(lib, "VMMDLL_VfsReadU"); err != nil {
		return nil, err
	}
	if v.symClose, err = dlsym(lib, "VMMDLL_Close"); err != nil {
		return nil, err
	}
	v.symPidName, _ = dlsym(lib, "VMMDLL_PidGetFromName") // опционально

	args, err := mpfdump.BuildInitArgs(image)
	if err != nil {
		return nil, err
	}
	cargs := make([]*C.char, len(args))
	for i, a := range args {
		cargs[i] = C.CString(a)
	}
	defer func() {
		for _, p := range cargs {
			C.free(unsafe.Pointer(p))
		}
	}()
	h := C.w_init(symInit, C.uint(len(args)), (**C.char)(unsafe.Pointer(&cargs[0])))
	if h == nil {
		return nil, fmt.Errorf("VMMDLL_Initialize failed (неверный образ/путь?)")
	}
	v.h = h
	if C.w_initplugins(symPlugins, h) == 0 {
		C.w_close(v.symClose, h)
		return nil, fmt.Errorf("VMMDLL_InitializePlugins failed")
	}
	return v, nil
}

func (v *vmm) pidFromName(name string) (uint32, error) {
	if v.symPidName == nil {
		return 0, fmt.Errorf("резолв по имени недоступен в этой сборке vmm.so")
	}
	cn := C.CString(name)
	defer C.free(unsafe.Pointer(cn))
	var pid C.uint
	if C.w_pidname(v.symPidName, v.h, cn, &pid) == 0 {
		return 0, nil
	}
	return uint32(pid), nil
}

// VfsRead реализует mpfdump.VfsReader.
func (v *vmm) VfsRead(path string, size uint32, offset uint64) ([]byte, error) {
	cp := C.CString(path)
	defer C.free(unsafe.Pointer(cp))
	buf := C.malloc(C.size_t(size))
	if buf == nil {
		return nil, fmt.Errorf("malloc %d failed", size)
	}
	defer C.free(buf)
	var pcb C.uint
	C.w_vfsread(v.symVfsRead, v.h, cp, (*C.uchar)(buf), C.uint(size), &pcb, C.ulonglong(offset))
	return C.GoBytes(buf, C.int(pcb)), nil
}

func (v *vmm) close() {
	if v.h != nil {
		C.w_close(v.symClose, v.h)
		v.h = nil
	}
}

func main() {
	mpfDir := flag.String("mpf-dir", mpfDirFromEnv(),
		"каталог MemProcFS с vmm.so/leechcore.so (обязателен; можно задать через $MPF_DIR)")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Использование: %s -mpf-dir DIR <образ> <pid|имя.exe> <выход.dmp>\n", os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 3 {
		flag.Usage()
		os.Exit(2)
	}
	if *mpfDir == "" {
		fmt.Fprintln(os.Stderr, "ошибка: не указан каталог MemProcFS — задайте -mpf-dir DIR или переменную окружения MPF_DIR")
		os.Exit(2)
	}
	image, pidArg, out := flag.Arg(0), flag.Arg(1), flag.Arg(2)

	v, err := openVmm(*mpfDir, image)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ошибка:", err)
		os.Exit(1)
	}
	defer v.close()

	pid, err := mpfdump.ResolvePID(pidArg, v.pidFromName)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ошибка:", err)
		os.Exit(1)
	}
	f, err := os.Create(out)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ошибка:", err)
		os.Exit(1)
	}
	defer f.Close()
	n, err := mpfdump.DumpMinidump(v, pid, f, chunk)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ошибка:", err)
		os.Exit(1)
	}
	fmt.Printf("OK: PID %d -> %s (%d байт)\n", pid, out, n)
}
