package payment

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
)

func TestValidatePaymentExecutablePlatformStrictWhitelist(t *testing.T) {
	dir := t.TempDir()

	// 1. 任何解释型脚本（#!/bin/sh、#!/usr/bin/env python3、纯文本、截断头）在 Linux / Darwin / Windows 均必须被拒（ENOEXEC）。
	scriptFiles := map[string][]byte{
		"sh_script":     []byte("#!/bin/sh\necho pwned\n"),
		"python_script": []byte("#!/usr/bin/env python3\nprint('pwned')\n"),
		"plain_text":    []byte("not a binary executable payload"),
		"tiny_file":     []byte("ab"),
	}
	platforms := [][2]string{
		{"linux", "amd64"},
		{"linux", "arm64"},
		{"darwin", "amd64"},
		{"darwin", "arm64"},
		{"windows", "amd64"},
	}
	for name, content := range scriptFiles {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, content, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, p := range platforms {
			err := validatePaymentExecutableForPlatform(path, p[0], p[1])
			if !errors.Is(err, syscall.ENOEXEC) {
				t.Fatalf("%s on %s/%s: expected ENOEXEC, got %v", name, p[0], p[1], err)
			}
		}
	}

	// 2. 构造最小合法 ELF64 amd64 头部：在 linux/amd64 放行，在 linux/arm64、darwin、windows 拒绝。
	elf64AMD64 := make([]byte, 64)
	copy(elf64AMD64[0:4], []byte{0x7f, 'E', 'L', 'F'})
	elf64AMD64[4] = 2                                    // ELFCLASS64
	elf64AMD64[5] = 1                                    // ELFDATA2LSB
	elf64AMD64[6] = 1                                    // EV_CURRENT
	binary.LittleEndian.PutUint16(elf64AMD64[16:18], 2)  // ET_EXEC
	binary.LittleEndian.PutUint16(elf64AMD64[18:20], 62) // EM_X86_64
	binary.LittleEndian.PutUint32(elf64AMD64[20:24], 1)  // EV_CURRENT
	elfPath := filepath.Join(dir, "elf64-amd64")
	if err := os.WriteFile(elfPath, elf64AMD64, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := validatePaymentExecutableForPlatform(elfPath, "linux", "amd64"); err != nil {
		t.Fatalf("valid ELF64 amd64 on linux/amd64 rejected: %v", err)
	}
	for _, rejected := range [][2]string{{"linux", "arm64"}, {"darwin", "arm64"}, {"darwin", "amd64"}, {"windows", "amd64"}} {
		if err := validatePaymentExecutableForPlatform(elfPath, rejected[0], rejected[1]); !errors.Is(err, syscall.ENOEXEC) {
			t.Fatalf("ELF64 amd64 on %s/%s must return ENOEXEC, got %v", rejected[0], rejected[1], err)
		}
	}

	// 3. ELF32 在 Linux 必须被拒（仅放行 ELF64）。
	elf32 := append([]byte(nil), elf64AMD64...)
	elf32[4] = 1 // ELFCLASS32
	elf32Path := filepath.Join(dir, "elf32")
	if err := os.WriteFile(elf32Path, elf32, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := validatePaymentExecutableForPlatform(elf32Path, "linux", "amd64"); !errors.Is(err, syscall.ENOEXEC) {
		t.Fatalf("ELF32 on linux/amd64 must return ENOEXEC, got %v", err)
	}

	// 4. 当前宿主平台测试二进制必须放行。
	if selfExe, err := os.Executable(); err == nil {
		if err := validatePaymentExecutablePlatform(selfExe); err != nil {
			t.Fatalf("host test binary on %s/%s should pass validation: %v", runtime.GOOS, runtime.GOARCH, err)
		}
	}
}
