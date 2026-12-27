package model

// PluginRegistryEntry 持久化多实例共享的插件注册表元数据与发布历史（表 plugin_registry_entries）。
type PluginRegistryEntry struct {
	ID            string `json:"id" gorm:"primaryKey;size:128"`
	Source        string `json:"source" gorm:"size:32"`
	FileName      string `json:"fileName" gorm:"size:255"`
	PackageSHA256 string `json:"packageSha256" gorm:"column:package_sha256;size:64"`
	ManifestJSON  string `json:"-" gorm:"type:text"`
	HistoryJSON   string `json:"-" gorm:"type:text"`
	Withdrawn     bool   `json:"withdrawn" gorm:"not null;default:false"`
	Revision      int64  `json:"revision" gorm:"not null;default:1"`
	InstalledAt   string `json:"installedAt" gorm:"size:64"`
	UpdatedAt     string `json:"updatedAt" gorm:"size:64"`
}

// PluginPackageBlob 持久化按内容寻址的插件包二进制体（表 plugin_package_blobs）。
type PluginPackageBlob struct {
	SHA256    string `json:"sha256" gorm:"column:sha256;primaryKey;size:64"`
	Data      []byte `json:"-" gorm:"type:bytea;not null"`
	SizeBytes int64  `json:"sizeBytes" gorm:"not null"`
	CreatedAt string `json:"createdAt" gorm:"size:64"`
}
