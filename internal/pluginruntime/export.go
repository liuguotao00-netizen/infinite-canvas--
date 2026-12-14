package pluginruntime

import (
	"sort"
	"time"

	"mfncanvas/internal/protocol"
)

// ExportedRecord exposes a plugin snapshot for other packages.
type ExportedRecord struct {
	Raw           []byte
	Metadata      protocol.Metadata
	Source        string
	FileName      string
	PackagePath   string
	Status        string
	Error         string
	SHA256        string
	History       []PackageVersion
	InstalledAt   time.Time
	UpdatedAt     time.Time
	View          PluginView
}

func (c *Center) ExportSnapshot() []ExportedRecord {
	snaps := c.Snapshot()
	out := make([]ExportedRecord, 0, len(snaps))
	for _, snap := range snaps {
		view := snap.view()
		out = append(out, ExportedRecord{
			Raw: snap.Raw, Metadata: snap.Metadata, Source: snap.Source, FileName: snap.FileName,
			PackagePath: snap.PackagePath, Status: snap.Status, Error: snap.Error, SHA256: snap.SHA256,
			History: snap.History, InstalledAt: snap.InstalledAt, UpdatedAt: snap.UpdatedAt, View: view,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Metadata.ID < out[j].Metadata.ID })
	return out
}