// Package bundle 封装内嵌的 MIT 开源离线知识库压缩包与清单读取逻辑。
package bundle

import (
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/json"
	"fmt"
)

//go:embed knowledge.json.gz manifest.json
var embeddedFS embed.FS

// Manifest 描述离线知识包的校验哈希与规模元数据。
type Manifest struct {
	FormatVersion int    `json:"formatVersion"`
	BundleHash    string `json:"bundleHash"`
	SourceCount   int    `json:"sourceCount"`
	EntryCount    int    `json:"entryCount"`
	License       string `json:"license"`
}

// RawSource 是离线包中的系统知识源定义。
type RawSource struct {
	ID             string `json:"id"`
	Scope          string `json:"scope"`
	OwnerUserID    string `json:"ownerUserId"`
	Name           string `json:"name"`
	Description    string `json:"description"`
	Domain         string `json:"domain"`
	SourceType     string `json:"sourceType"`
	RepoURL        string `json:"repoUrl"`
	Repository     string `json:"repository"`
	CommitRef      string `json:"commitRef"`
	License        string `json:"license"`
	LicenseText    string `json:"licenseText"`
	Version        string `json:"version"`
	Status         string `json:"status"`
	LastSyncedAt   string `json:"lastSyncedAt"`
	DuplicateCount int    `json:"duplicateCount"`
}

// RawEntry 是离线包中的系统知识条目定义。
type RawEntry struct {
	ID              string         `json:"id"`
	SourceID        string         `json:"sourceId"`
	Scope           string         `json:"scope"`
	OwnerUserID     string         `json:"ownerUserId"`
	KnowledgeDomain string         `json:"knowledgeDomain"`
	EntryType       string         `json:"entryType"`
	Title           string         `json:"title"`
	Summary         string         `json:"summary"`
	ContentJSON     map[string]any `json:"contentJson"`
	Category        string         `json:"category"`
	Platforms       []string       `json:"platforms"`
	Tags            []string       `json:"tags"`
	Languages       []string       `json:"languages"`
	Regions         []string       `json:"regions"`
	Styles          []string       `json:"styles"`
	ImageTypes      []string       `json:"imageTypes"`
	SourceURL       string         `json:"sourceUrl"`
	SourceCommit    string         `json:"sourceCommit"`
	License         string         `json:"license"`
	Version         string         `json:"version"`
	VerifiedAt      string         `json:"verifiedAt"`
	ValidUntil      string         `json:"validUntil"`
	TrustLevel      string         `json:"trustLevel"`
	ReviewStatus    string         `json:"reviewStatus"`
	DedupHash       string         `json:"dedupHash"`
}

// Payload 是解压后的完整离线知识包。
type Payload struct {
	FormatVersion int         `json:"formatVersion"`
	GeneratedAt   string      `json:"generatedAt"`
	Sources       []RawSource `json:"sources"`
	Entries       []RawEntry  `json:"entries"`
}

// LoadManifest 仅读取清单哈希，用于快速判定是否已同步最新内置包。
func LoadManifest() (Manifest, error) {
	raw, err := embeddedFS.ReadFile("manifest.json")
	if err != nil {
		return Manifest{}, fmt.Errorf("read embedded knowledge manifest: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return Manifest{}, fmt.Errorf("decode embedded knowledge manifest: %w", err)
	}
	return m, nil
}

// LoadPayload 解压并解析完整的离线知识包内容。
func LoadPayload() (Payload, Manifest, error) {
	manifest, err := LoadManifest()
	if err != nil {
		return Payload{}, Manifest{}, err
	}
	gzRaw, err := embeddedFS.ReadFile("knowledge.json.gz")
	if err != nil {
		return Payload{}, Manifest{}, fmt.Errorf("read embedded knowledge bundle: %w", err)
	}
	reader, err := gzip.NewReader(bytes.NewReader(gzRaw))
	if err != nil {
		return Payload{}, Manifest{}, fmt.Errorf("open embedded knowledge gzip: %w", err)
	}
	defer reader.Close()
	var payload Payload
	if err := json.NewDecoder(reader).Decode(&payload); err != nil {
		return Payload{}, Manifest{}, fmt.Errorf("decode embedded knowledge payload: %w", err)
	}
	return payload, manifest, nil
}
