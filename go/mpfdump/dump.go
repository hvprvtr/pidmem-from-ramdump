// Package mpfdump содержит чистую (не зависящую от нативной vmm.so) логику
// извлечения minidump процесса из образа памяти через MemProcFS.
//
// Нативная граница вынесена в интерфейс VfsReader и резолвер PID, что
// позволяет тестировать всю логику без vmm.so и без реального дампа.
package mpfdump

import (
	"fmt"
	"io"
	"strconv"
	"strings"
)

// BuildInitArgs возвращает аргументы для VMMDLL_Initialize.
//
// ВАЖНО: VMMDLL_Initialize парсит ВЕСЬ массив как опции, включая argv[0]
// (сам бинарь memprocfs кладёт в szArgs[0] строку "-printf", а НЕ имя
// программы). Если в argv[0] положить имя — парсер падает и вернёт NULL.
func BuildInitArgs(imagePath string) ([]string, error) {
	if imagePath == "" {
		return nil, fmt.Errorf("пустой путь к образу")
	}
	return []string{"-printf", "-device", imagePath, "-waitinitialize"}, nil
}

// MinidumpVfsPath строит путь к виртуальному файлу minidump.
//
// VFS-API MemProcFS использует ОБРАТНЫЙ слеш как разделитель — путь с '/'
// возвращает 0xC0000098 (FILE_INVALID).
func MinidumpVfsPath(pid uint32) string {
	return fmt.Sprintf(`\pid\%d\minidump\minidump.dmp`, pid)
}

// PidResolver резолвит имя процесса в PID; 0 означает "не найден".
type PidResolver func(name string) (uint32, error)

// ResolvePID возвращает числовой PID. Если задано число — оно; иначе резолв
// по имени через resolver.
func ResolvePID(pidOrName string, resolver PidResolver) (uint32, error) {
	s := strings.TrimSpace(pidOrName)
	if s == "" {
		return 0, fmt.Errorf("пустой PID/имя")
	}
	if n, err := strconv.Atoi(s); err == nil {
		if n < 0 {
			return 0, fmt.Errorf("pid не может быть отрицательным: %d", n)
		}
		return uint32(n), nil
	}
	if resolver == nil {
		return 0, fmt.Errorf("резолв по имени недоступен")
	}
	pid, err := resolver(s)
	if err != nil {
		return 0, err
	}
	if pid == 0 {
		return 0, fmt.Errorf("процесс %q не найден в образе", s)
	}
	return pid, nil
}

// VfsReader читает фрагмент виртуального файла MemProcFS.
// Пустой срез (len == 0) означает EOF.
type VfsReader interface {
	VfsRead(path string, size uint32, offset uint64) ([]byte, error)
}

// DumpMinidump читает minidump процесса pid чанками через r и пишет в w.
// Возвращает число записанных байт. Ошибка, если дамп пуст.
func DumpMinidump(r VfsReader, pid uint32, w io.Writer, chunk int) (int64, error) {
	if chunk <= 0 {
		return 0, fmt.Errorf("chunk должен быть > 0")
	}
	path := MinidumpVfsPath(pid)
	var total int64
	for {
		data, err := r.VfsRead(path, uint32(chunk), uint64(total))
		if err != nil {
			return total, err
		}
		if len(data) == 0 { // пустое чтение = EOF
			break
		}
		if _, err := w.Write(data); err != nil {
			return total, err
		}
		total += int64(len(data))
	}
	if total == 0 {
		return 0, fmt.Errorf("minidump пуст — у PID %d нет minidump.dmp "+
			"(нет такого процесса, либо сборка MemProcFS без minidump-плагина)", pid)
	}
	return total, nil
}
