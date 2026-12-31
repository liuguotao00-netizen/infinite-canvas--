package protocol

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// PairingExchangeMessage 构造配对挑战 Ed25519 签名原文（跨端冻结协议）。
func PairingExchangeMessage(deviceCode, serverInstance string, timestamp int64) []byte {
	return []byte("mfn-bridge-pair/v1\x00" + deviceCode + "\x00" + serverInstance + "\x00" + strconv.FormatInt(timestamp, 10))
}

// TokenRefreshMessage 构造刷新令牌轮换 Ed25519 签名原文（跨端冻结协议）。
func TokenRefreshMessage(deviceID, refreshTokenHash string, timestamp int64) []byte {
	return []byte("mfn-bridge-refresh/v1\x00" + deviceID + "\x00" + refreshTokenHash + "\x00" + strconv.FormatInt(timestamp, 10))
}

// ConnectProofMessage 构造 WSS 反向通道握手 Ed25519 签名原文（跨端冻结协议）。
func ConnectProofMessage(deviceID, accessTokenHash string, timestamp int64) []byte {
	return []byte("mfn-bridge-connect/v1\x00" + deviceID + "\x00" + accessTokenHash + "\x00" + strconv.FormatInt(timestamp, 10))
}

// ComputeCallHash 为规范化执行参数生成确定性 SHA-256 摘要，锁定审批与 StartPermit 载荷一致性。
func ComputeCallHash(command string, capabilityRev, grantRev int64, arguments json.RawMessage) string {
	var normalized any
	if len(arguments) > 0 && json.Unmarshal(arguments, &normalized) == nil {
		if re, err := json.Marshal(normalized); err == nil {
			arguments = re
		}
	}
	payload := fmt.Sprintf("mfn-bridge-call/v1\x00%s\x00%d\x00%d\x00%s", command, capabilityRev, grantRev, string(arguments))
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func ComputeReceiptDigest(r JobReceiptPayload) string {
	r.ReceiptDigest = ""
	raw, _ := json.Marshal(r)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func ComputeManifestDigest(s CapabilitySnapshot) string {
	s.ManifestDigest = ""
	s.ObservedAt = time.Time{}
	raw, _ := json.Marshal(s)
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func IsAllowedCommand(cmd string) bool {
	switch cmd {
	case CmdProbeSystem, CmdMCPListTools, CmdMCPCallTool,
		CmdJianyingCreateDraft, CmdRAGSearch, CmdRAGIngest, CmdComfyUIRun, CmdMediaInspect:
		return true
	default:
		return false
	}
}

var (
	aliasRegex    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
	secretKeyHint = regexp.MustCompile(`(?i)(api[_-]?key|secret|password|token|credential|private[_-]?key)`)
)

// ContainsHomePathLeak 检测文本是否泄露 macOS / Linux / Windows（大小写不敏感）用户主目录物理路径。
func ContainsHomePathLeak(text string) bool {
	if strings.Contains(text, "/Users/") || strings.Contains(text, "/home/") {
		return true
	}
	return strings.Contains(strings.ToLower(text), `c:\users\`)
}

// ValidateCapabilitySnapshot 强校验上报云端的能力快照绝不泄露本机物理路径或默认密钥。
func ValidateCapabilitySnapshot(s *CapabilitySnapshot) error {
	if s == nil {
		return errors.New("capability snapshot is required")
	}
	if s.Protocol != CapabilityProtocolVersion {
		return fmt.Errorf("unsupported capability protocol: %s", s.Protocol)
	}
	if s.GrantRevision < 0 {
		return errors.New("grantRevision must be non-negative")
	}
	for _, grant := range s.TrustProfile.MCPServers {
		if !aliasRegex.MatchString(grant.Alias) {
			return fmt.Errorf("invalid trust profile MCP server alias: %s", grant.Alias)
		}
	}
	for _, tool := range s.Probe.DetectedTools {
		if ContainsHomePathLeak(tool) {
			return errors.New("detected tool summary must not expose user home paths")
		}
	}
	for _, srv := range s.MCPServers {
		if !aliasRegex.MatchString(srv.Alias) {
			return fmt.Errorf("invalid MCP server alias: %s", srv.Alias)
		}
		if srv.Revision < 1 {
			return fmt.Errorf("invalid MCP server revision for %s", srv.Alias)
		}
		for _, tool := range srv.Tools {
			if len(tool.Description) > 240 {
				return fmt.Errorf("MCP tool description too long: %s", tool.Name)
			}
			if containsSecretLikeDefault(tool.InputSchema) {
				return fmt.Errorf("MCP tool schema contains unsafe default secret value: %s", tool.Name)
			}
		}
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if len(raw) > MaxCapabilityJSONBytes {
		return fmt.Errorf("capability snapshot exceeds %d bytes", MaxCapabilityJSONBytes)
	}
	if s.ManifestDigest == "" {
		s.ManifestDigest = ComputeManifestDigest(*s)
	}
	return nil
}

func containsSecretLikeDefault(schema map[string]any) bool {
	if schema == nil {
		return false
	}
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		return false
	}
	for k, v := range props {
		if !secretKeyHint.MatchString(k) {
			continue
		}
		if prop, ok := v.(map[string]any); ok {
			if def, exists := prop["default"]; exists && def != nil && def != "" {
				return true
			}
		}
	}
	return false
}

func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func GenerateOpaqueToken(prefix string, byteLen int) (string, error) {
	buf := make([]byte, byteLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(buf), nil
}

// KeyThumbprint 计算人类可读的 Ed25519 公钥 SHA-256 指纹（用于配对防钓鱼核验）。
func KeyThumbprint(pubKeyB64 string) (string, error) {
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(pubKeyB64))
	if err != nil {
		raw, err = base64.StdEncoding.DecodeString(strings.TrimSpace(pubKeyB64))
		if err != nil {
			return "", errors.New("invalid ed25519 public key encoding")
		}
	}
	if len(raw) != ed25519.PublicKeySize {
		return "", errors.New("invalid ed25519 public key length")
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:16]), nil
}

func DecodePublicKey(pubKeyB64 string) (ed25519.PublicKey, error) {
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(pubKeyB64))
	if err != nil {
		raw, err = base64.StdEncoding.DecodeString(strings.TrimSpace(pubKeyB64))
		if err != nil {
			return nil, errors.New("invalid ed25519 public key encoding")
		}
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, errors.New("invalid ed25519 public key length")
	}
	return ed25519.PublicKey(raw), nil
}

func VerifySignature(pubKeyB64 string, message []byte, sigB64 string) error {
	pub, err := DecodePublicKey(pubKeyB64)
	if err != nil {
		return err
	}
	sig, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(sigB64))
	if err != nil {
		sig, err = base64.StdEncoding.DecodeString(strings.TrimSpace(sigB64))
		if err != nil {
			return errors.New("invalid signature encoding")
		}
	}
	if len(sig) != ed25519.SignatureSize || !ed25519.Verify(pub, message, sig) {
		return errors.New("invalid ed25519 signature")
	}
	return nil
}

// TruncateUTF8Tail 按字节上限保留尾部输出，同时保证不会在多字节 UTF-8 中间截断。
func TruncateUTF8Tail(s string, maxBytes int) (string, bool) {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s, false
	}
	start := len(s) - maxBytes
	for start < len(s) && (s[start]&0xC0) == 0x80 {
		start++
	}
	return s[start:], true
}
