package pluginruntime

import (
	"encoding/json"
	"strings"
	"time"

	"mfncanvas/internal/shared/protocol"
)

type PluginView struct {
	Manifest    PluginManifestView `json:"manifest"`
	Source      string             `json:"source"`
	FileName    string             `json:"fileName"`
	Package     string             `json:"package"`
	SHA256      string             `json:"sha256,omitempty"`
	InstalledAt time.Time          `json:"installedAt"`
	UpdatedAt   time.Time          `json:"updatedAt"`
	Status      string             `json:"status"`
	Error       string             `json:"error,omitempty"`
}

type PluginManifestView struct {
	APIVersion    string                         `json:"apiVersion"`
	ID            string                         `json:"id"`
	Name          string                         `json:"name"`
	Version       string                         `json:"version"`
	Entry         string                         `json:"entry,omitempty"`
	Surfaces      []string                       `json:"surfaces,omitempty"`
	Description   string                         `json:"description,omitempty"`
	Documentation string                         `json:"documentation,omitempty"`
	Author        string                         `json:"author,omitempty"`
	Permissions   []string                       `json:"permissions"`
	Trusted       bool                           `json:"trusted"`
	Runtime       protocol.ManifestRuntime       `json:"runtime,omitempty"`
	Configuration protocol.ManifestConfiguration `json:"configuration,omitempty"`
	Contributes   protocol.ManifestContributions `json:"contributes"`
}

func manifestView(raw []byte, metadata protocol.Metadata, source string) PluginManifestView {
	var manifest protocol.Manifest
	_ = json.Unmarshal(raw, &manifest)
	meta := metadata
	if strings.TrimSpace(meta.ID) == "" {
		meta = manifest.Metadata
	} else {
		if strings.TrimSpace(meta.Description) == "" {
			meta.Description = manifest.Metadata.Description
		}
		if strings.TrimSpace(meta.Documentation) == "" {
			meta.Documentation = manifest.Metadata.Documentation
		}
		if strings.TrimSpace(meta.Name) == "" {
			meta.Name = manifest.Metadata.Name
		}
		if strings.TrimSpace(meta.Version) == "" {
			meta.Version = manifest.Metadata.Version
		}
		if strings.TrimSpace(meta.Vendor) == "" {
			meta.Vendor = manifest.Metadata.Vendor
		}
	}
	if strings.TrimSpace(meta.Documentation) == "" {
		var wire struct {
			Documentation string `json:"documentation"`
		}
		_ = json.Unmarshal(raw, &wire)
		meta.Documentation = strings.TrimSpace(wire.Documentation)
	}
	view := PluginManifestView{
		APIVersion: manifest.APIVersion, ID: meta.ID, Name: meta.Name,
		Version: meta.Version, Entry: manifest.Entry, Surfaces: manifest.Surfaces,
		Description: meta.Description, Documentation: meta.Documentation,
		Author: meta.Vendor, Permissions: manifest.Permissions, Trusted: true,
		Runtime: manifest.Runtime, Configuration: manifest.Configuration, Contributes: manifest.Contributes,
	}
	if view.APIVersion == "" {
		view.APIVersion = "yingce.plugin/v1"
	}
	_ = source
	return view
}
