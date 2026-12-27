package payment

import (
	"bytes"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"mfncanvas/internal/shared/protocol"
)

func ResolveRPCBackendPath(packageDir, entry string) (string, error) {
	if strings.TrimSpace(packageDir) == "" {
		return "", fmt.Errorf("payment plugin executable for %s/%s is missing: %w", runtime.GOOS, runtime.GOARCH, os.ErrNotExist)
	}
	var missingErr, formatErr error
	for _, candidate := range protocol.PaymentRPCBackendCandidates(entry, runtime.GOOS, runtime.GOARCH) {
		target := filepath.Join(packageDir, filepath.FromSlash(candidate))
		info, err := os.Stat(target)
		if err != nil {
			if missingErr == nil {
				missingErr = err
			}
			continue
		}
		if info.IsDir() {
			if missingErr == nil {
				missingErr = os.ErrNotExist
			}
			continue
		}
		if err := validatePaymentExecutablePlatform(target); err != nil {
			if formatErr == nil {
				formatErr = err
			}
			continue
		}
		return target, nil
	}
	if formatErr != nil {
		return "", fmt.Errorf("payment plugin executable for %s/%s is incompatible: %w", runtime.GOOS, runtime.GOARCH, formatErr)
	}
	if missingErr == nil {
		missingErr = os.ErrNotExist
	}
	return "", fmt.Errorf("payment plugin executable for %s/%s is missing: %w", runtime.GOOS, runtime.GOARCH, missingErr)
}

func classifyPaymentPluginStartError(cause error) *ProviderError {
	switch {
	case errors.Is(cause, os.ErrNotExist), errors.Is(cause, syscall.ENOENT):
		return &ProviderError{Code: "plugin_executable_missing", Message: "支付插件可执行文件或其运行时加载器不可用", Cause: cause}
	case errors.Is(cause, os.ErrPermission), errors.Is(cause, syscall.EACCES):
		return &ProviderError{Code: "plugin_permission_denied", Message: "支付插件没有执行权限", Cause: cause}
	case errors.Is(cause, syscall.ENOEXEC):
		return &ProviderError{Code: "plugin_exec_format_error", Message: "支付插件可执行文件与当前操作系统或 CPU 架构不兼容", Cause: cause}
	default:
		return &ProviderError{Code: "plugin_start_failed", Message: "支付插件启动失败", Temporary: true, Cause: cause}
	}
}

// validatePaymentExecutablePlatform 对支付插件可执行体执行严格平台二进制格式白名单校验：
// Linux 仅放行匹配的 ELF64，macOS 仅放行匹配的 Mach-O（含 Universal），Windows 仅放行匹配的 PE；
// 彻底拒绝 #!/bin/sh 等脚本或未知魔数文件，防止任意解释型脚本执行。
func validatePaymentExecutablePlatform(command string) error {
	return validatePaymentExecutableForPlatform(command, runtime.GOOS, runtime.GOARCH)
}

func validatePaymentExecutableForPlatform(command, goos, goarch string) error {
	file, err := os.Open(command)
	if err != nil {
		return err
	}
	defer file.Close()

	var magic [4]byte
	if _, err := io.ReadFull(file, magic[:]); err != nil {
		return fmt.Errorf("payment plugin executable header is incomplete: %w", syscall.ENOEXEC)
	}

	switch goos {
	case "linux":
		if bytes.Equal(magic[:2], []byte{'M', 'Z'}) {
			return fmt.Errorf("payment plugin executable is Windows PE on linux/%s: %w", goarch, syscall.ENOEXEC)
		}
		if isMachOMagic(magic) {
			return fmt.Errorf("payment plugin executable is Mach-O on linux/%s: %w", goarch, syscall.ENOEXEC)
		}
		if !bytes.Equal(magic[:], []byte{0x7f, 'E', 'L', 'F'}) {
			return fmt.Errorf("payment plugin executable must be ELF64 binary on linux/%s: %w", goarch, syscall.ENOEXEC)
		}
		binary, err := elf.NewFile(file)
		if err != nil {
			return fmt.Errorf("payment plugin ELF header is invalid: %w", syscall.ENOEXEC)
		}
		defer binary.Close()
		expected, ok := expectedPaymentELFMachine(goarch)
		if binary.Class != elf.ELFCLASS64 || (ok && binary.Machine != expected) {
			return fmt.Errorf("payment plugin ELF architecture mismatch: host=linux/%s: %w", goarch, syscall.ENOEXEC)
		}
		return nil
	case "darwin":
		if bytes.Equal(magic[:], []byte{0x7f, 'E', 'L', 'F'}) {
			return fmt.Errorf("payment plugin executable is ELF on darwin/%s: %w", goarch, syscall.ENOEXEC)
		}
		if bytes.Equal(magic[:2], []byte{'M', 'Z'}) {
			return fmt.Errorf("payment plugin executable is Windows PE on darwin/%s: %w", goarch, syscall.ENOEXEC)
		}
		if !isMachOMagic(magic) {
			return fmt.Errorf("payment plugin executable must be Mach-O binary on darwin/%s: %w", goarch, syscall.ENOEXEC)
		}
		return validateMachOArchitectureForArch(command, goarch)
	case "windows":
		if bytes.Equal(magic[:], []byte{0x7f, 'E', 'L', 'F'}) {
			return fmt.Errorf("payment plugin executable is ELF on windows/%s: %w", goarch, syscall.ENOEXEC)
		}
		if isMachOMagic(magic) {
			return fmt.Errorf("payment plugin executable is Mach-O on windows/%s: %w", goarch, syscall.ENOEXEC)
		}
		if !bytes.Equal(magic[:2], []byte{'M', 'Z'}) {
			return fmt.Errorf("payment plugin executable must be PE binary on windows/%s: %w", goarch, syscall.ENOEXEC)
		}
		return validateWindowsPEArchitectureForArch(command, goarch)
	default:
		return fmt.Errorf("payment plugin executable platform %s/%s is unsupported: %w", goos, goarch, syscall.ENOEXEC)
	}
}

func validateMachOArchitectureForArch(command, goarch string) error {
	expected, ok := expectedMachOCPU(goarch)
	file, err := macho.Open(command)
	if err == nil {
		defer file.Close()
		if ok && file.Cpu != expected {
			return fmt.Errorf("payment plugin Mach-O architecture mismatch: host=darwin/%s: %w", goarch, syscall.ENOEXEC)
		}
		return nil
	}
	fat, fatErr := macho.OpenFat(command)
	if fatErr != nil {
		return fmt.Errorf("payment plugin Mach-O header is invalid: %w", syscall.ENOEXEC)
	}
	defer fat.Close()
	if !ok {
		return nil
	}
	for _, arch := range fat.Arches {
		if arch.Cpu == expected {
			return nil
		}
	}
	return fmt.Errorf("payment plugin Mach-O architecture mismatch: host=darwin/%s: %w", goarch, syscall.ENOEXEC)
}

func validateWindowsPEArchitectureForArch(command, goarch string) error {
	file, err := pe.Open(command)
	if err != nil {
		return fmt.Errorf("payment plugin PE header is invalid: %w", syscall.ENOEXEC)
	}
	defer file.Close()
	expected, ok := expectedPEMachine(goarch)
	if ok && file.Machine != expected {
		return fmt.Errorf("payment plugin PE architecture mismatch: host=windows/%s: %w", goarch, syscall.ENOEXEC)
	}
	return nil
}

func isMachOMagic(magic [4]byte) bool {
	return magic == [4]byte{0xfe, 0xed, 0xfa, 0xce} ||
		magic == [4]byte{0xce, 0xfa, 0xed, 0xfe} ||
		magic == [4]byte{0xfe, 0xed, 0xfa, 0xcf} ||
		magic == [4]byte{0xcf, 0xfa, 0xed, 0xfe} ||
		magic == [4]byte{0xca, 0xfe, 0xba, 0xbe} ||
		magic == [4]byte{0xbe, 0xba, 0xfe, 0xca}
}

func expectedPaymentELFMachine(arch string) (elf.Machine, bool) {
	switch arch {
	case "amd64":
		return elf.EM_X86_64, true
	case "arm64":
		return elf.EM_AARCH64, true
	default:
		return elf.EM_NONE, false
	}
}

func expectedMachOCPU(arch string) (macho.Cpu, bool) {
	switch arch {
	case "amd64":
		return macho.CpuAmd64, true
	case "arm64":
		return macho.CpuArm64, true
	default:
		return 0, false
	}
}

func expectedPEMachine(arch string) (uint16, bool) {
	switch arch {
	case "amd64":
		return pe.IMAGE_FILE_MACHINE_AMD64, true
	case "386":
		return pe.IMAGE_FILE_MACHINE_I386, true
	case "arm64":
		return pe.IMAGE_FILE_MACHINE_ARM64, true
	default:
		return 0, false
	}
}

func paymentPluginCommandEnv() []string {
	if runtime.GOOS == "windows" {
		systemRoot := strings.TrimSpace(os.Getenv("SystemRoot"))
		if systemRoot == "" {
			systemRoot = strings.TrimSpace(os.Getenv("SYSTEMROOT"))
		}
		env := []string{"HOME=" + filepath.Join("C:\\", "nonexistent")}
		if systemRoot != "" {
			env = append(env, "SystemRoot="+systemRoot, "SYSTEMROOT="+systemRoot)
		}
		return env
	}
	return []string{"PATH=/usr/bin:/bin", "HOME=/nonexistent"}
}
