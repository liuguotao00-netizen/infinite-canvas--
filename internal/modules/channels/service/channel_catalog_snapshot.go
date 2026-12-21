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

func ChannelCatalogDigest(channel channelsdto.ModelChannel) string {
	data, _ := json.Marshal([]string{
		strings.TrimSpace(channel.BaseURL),
		NormalizeChannelAPIFormat(channel.APIFormat),
		strings.TrimSpace(channel.APIKey),
	})
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func ChannelModelCatalogKey(value string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(value), "models/"))
}

func RetiredChannelModelKeys(raw string) map[string]bool {
	result := map[string]bool{}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return result
	}
	var values []string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return result
	}
	for _, value := range values {
		if key := ChannelModelCatalogKey(value); key != "" {
			result[key] = true
		}
	}
	return result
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
