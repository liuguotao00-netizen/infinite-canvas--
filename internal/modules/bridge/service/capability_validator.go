package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	bridgedto "mfncanvas/internal/modules/bridge/dto"
)

var (
	// archtest:immutable 只读工作区别名与 MCP 服务别名白名单正则。
	aliasRegex = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
	// archtest:immutable 只读疑似密钥属性名检测正则。
	secretKeyHint = regexp.MustCompile(`(?i)(api[_-]?key|secret|password|token|credential|private[_-]?key)`)
)

// ComputeManifestDigest 计算能力快照的规范化 SHA-256 摘要。
func ComputeManifestDigest(s bridgedto.CapabilitySnapshot) string {
	s.ManifestDigest = ""
	s.ObservedAt = time.Time{}
	s.UntrustedData = false
	raw, _ := json.Marshal(s)
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// ValidateCapabilitySnapshot 校验本机能力与 MCP 目录脱敏快照：
// 拒绝协议版本不匹配、包含本机绝对路径、疑似凭据默认值或超大载荷，并强制标记 UntrustedData = true。
func ValidateCapabilitySnapshot(s *bridgedto.CapabilitySnapshot) error {
	if s == nil {
		return errors.New("capability snapshot is required")
	}
	if s.Protocol != bridgedto.CapabilityProtocolVersion {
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
	for _, toolSummary := range s.Probe.DetectedTools {
		if containsHomePathLeak(toolSummary) {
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
	if s.ManifestDigest == "" {
		s.ManifestDigest = ComputeManifestDigest(*s)
	}
	s.UntrustedData = true
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if len(raw) > bridgedto.MaxCapabilityJSONBytes {
		return fmt.Errorf("capability snapshot exceeds %d bytes", bridgedto.MaxCapabilityJSONBytes)
	}
	return nil
}

// FilterCapabilitySnapshot 按可选的 serverAlias 与 toolName 过滤设备能力快照，避免无谓消耗 Agent 上下文。
func FilterCapabilitySnapshot(snap *bridgedto.CapabilitySnapshot, serverAlias, toolName string) *bridgedto.CapabilitySnapshot {
	if snap == nil {
		return nil
	}
	cloned := *snap
	cloned.UntrustedData = true
	serverFilter := strings.ToLower(strings.TrimSpace(serverAlias))
	toolFilter := strings.ToLower(strings.TrimSpace(toolName))
	if serverFilter == "" && toolFilter == "" {
		return &cloned
	}
	filteredServers := make([]bridgedto.MCPServerSnapshot, 0, len(snap.MCPServers))
	for _, srv := range snap.MCPServers {
		if serverFilter != "" && strings.ToLower(srv.Alias) != serverFilter && strings.ToLower(srv.ServerID) != serverFilter {
			continue
		}
		srvCopy := srv
		if toolFilter != "" {
			tools := make([]bridgedto.MCPToolSummary, 0, len(srv.Tools))
			for _, t := range srv.Tools {
				if strings.Contains(strings.ToLower(t.Name), toolFilter) {
					tools = append(tools, t)
				}
			}
			srvCopy.Tools = tools
			if len(tools) == 0 && serverFilter == "" {
				continue
			}
		}
		filteredServers = append(filteredServers, srvCopy)
	}
	cloned.MCPServers = filteredServers
	return &cloned
}

func containsHomePathLeak(text string) bool {
	return strings.Contains(text, "/Users/") ||
		strings.Contains(text, "/home/") ||
		strings.Contains(strings.ToLower(text), `c:\users\`)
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
