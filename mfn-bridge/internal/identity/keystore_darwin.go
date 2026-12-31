//go:build darwin

package identity

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func platformKeystoreName() string { return "macos-keychain" }

// quoteSecurityArg 为 `/usr/bin/security -i` 交互管道转义单个参数，防止引号或反斜杠注入。
func quoteSecurityArg(s string) string {
	escaped := strings.ReplaceAll(s, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}

func saveSecret(account, fallbackPath string, data []byte) (string, error) {
	// 测试或无头沙箱使用临时 MFN_BRIDGE_HOME 时优先走 0600 隔离文件，避免污染宿主机系统钥匙串或触发弹窗。
	if strings.TrimSpace(os.Getenv("MFN_BRIDGE_HOME")) != "" {
		if err := writeFallbackSecret(fallbackPath, data); err != nil {
			return "", err
		}
		return "file-0600-fallback", nil
	}
	// 通过 `/usr/bin/security -i` 交互模式从 stdin 传入十六进制密文，保证进程 argv 零密钥暴露（防 ps/proc 泄露）。
	encoded := hex.EncodeToString(data)
	line := fmt.Sprintf("add-generic-password -U -s %s -a %s -w %s\n",
		quoteSecurityArg(KeystoreServiceID),
		quoteSecurityArg(account),
		quoteSecurityArg(encoded),
	)
	cmd := exec.Command("/usr/bin/security", "-i")
	cmd.Stdin = strings.NewReader(line)
	if err := cmd.Run(); err == nil {
		_ = os.Remove(fallbackPath)
		return "macos-keychain", nil
	}
	if err := writeFallbackSecret(fallbackPath, data); err != nil {
		return "", err
	}
	return "file-0600-fallback", nil
}

func loadSecret(account, fallbackPath string) ([]byte, string, error) {
	if strings.TrimSpace(os.Getenv("MFN_BRIDGE_HOME")) == "" {
		var out bytes.Buffer
		cmd := exec.Command("/usr/bin/security", "find-generic-password", "-s", KeystoreServiceID, "-a", account, "-w")
		cmd.Stdout = &out
		if err := cmd.Run(); err == nil {
			raw, derr := hex.DecodeString(strings.TrimSpace(out.String()))
			if derr == nil {
				return raw, "macos-keychain", nil
			}
		}
	}
	raw, err := readFallbackSecret(fallbackPath)
	if err != nil {
		return nil, "macos-keychain", err
	}
	return raw, "file-0600-fallback", nil
}

func deleteSecret(account, fallbackPath string) error {
	if strings.TrimSpace(os.Getenv("MFN_BRIDGE_HOME")) == "" {
		_ = exec.Command("/usr/bin/security", "delete-generic-password", "-s", KeystoreServiceID, "-a", account).Run()
	}
	return os.Remove(fallbackPath)
}
