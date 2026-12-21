package pluginruntime

// PackageVersion archives a prior request-protocol plugin release.
type PackageVersion struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

// InstallResult is returned when a plugin package is installed or upgraded.
type InstallResult struct {
	Plugin  PluginView
	Changed bool
}

const (
	OriginOfficial = "official"
	OriginSystem   = "system"
	OriginUploaded = "uploaded"
)
