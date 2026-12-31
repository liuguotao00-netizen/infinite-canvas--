package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	channelsdto "mfncanvas/internal/modules/channels/dto"

	"sort"
	"strings"
	"time"
)

type ChannelCatalogStatus struct {
	Models []string   `json:"models"`
	ReadAt *time.Time `json:"readAt,omitempty"`
	Stale  bool       `json:"stale"`
}

type ChannelCatalogDiff struct {
	Models         []string   `json:"models"`
	Added          []string   `json:"added"`
	Retained       []string   `json:"retained"`
	Missing        []string   `json:"missing"`
	Disabled       []string   `json:"disabled"`
	Unavailable    []string   `json:"unavailable"`
	FirstRead      bool       `json:"firstRead"`
	BaselineReset  bool       `json:"baselineReset"`
	ReadAt         time.Time  `json:"readAt"`
	PreviousReadAt *time.Time `json:"previousReadAt,omitempty"`
}

type AdminChannelModelImportResult struct {
	Models []string `json:"models"`
	Added  int64    `json:"added"`
}

// ChannelCatalogDigest 基于渠道地址、协议格式与当前启用密钥池标识生成稳定摘要（零明文解密），
// 确保 AdminChannelCatalogStatus 与 ReadAdminChannelCatalog 在多 Key 轮询场景下摘要完全一致。
func ChannelCatalogDigest(channel channelsdto.ModelChannel) string {
	parts := []string{
		strings.TrimSpace(channel.BaseURL),
		NormalizeChannelAPIFormat(channel.APIFormat),
	}
	if len(channel.Keys) > 0 {
		keyIDs := make([]string, 0, len(channel.Keys))
		for _, k := range channel.Keys {
			if k.Status == channelsdto.ChannelKeyStatusActive && strings.TrimSpace(k.ID) != "" {
				keyIDs = append(keyIDs, strings.TrimSpace(k.ID))
			}
		}
		parts = append(parts, UniqueNonEmptySorted(keyIDs)...)
	} else {
		parts = append(parts, strings.TrimSpace(channel.APIKey))
	}
	data, _ := json.Marshal(parts)
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func ChannelModelCatalogKey(value string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(value), "models/"))
}

func UniqueNonEmptySorted(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

// parseSnapshotModelIDs 解析快照模型列表，格式为 string[]。
func ParseSnapshotModelIDs(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []string{}, nil
	}
	var names []string
	if err := json.Unmarshal([]byte(raw), &names); err != nil {
		return nil, err
	}
	return UniqueNonEmptySorted(names), nil
}
