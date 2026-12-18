package service

import (
	"mfncanvas/internal/pluginruntime"
	"mfncanvas/internal/protocol"
)

func mustPluginCenter() (*pluginruntime.Center, error) {
	return pluginruntime.Default()
}

func mustPluginRecords() []pluginruntime.ExportedRecord {
	center, err := pluginruntime.Default()
	if err != nil {
		return nil
	}
	return center.ExportSnapshot()
}

func verifiedRequestManifest(id string, release pluginruntime.PackageVersion, enabled bool) (*protocol.Manifest, error) {
	center, err := pluginruntime.Default()
	if err != nil {
		return nil, err
	}
	return center.VerifiedRequestManifest(id, release, enabled)
}

func publishDeclarativeProtocol(id, expectedSHA256 string, prepare func(nextVersion string) ([]byte, error)) (pluginruntime.PluginView, error) {
	center, err := pluginruntime.Default()
	if err != nil {
		return pluginruntime.PluginView{}, err
	}
	return center.PublishDeclarativeProtocol(id, expectedSHA256, prepare)
}
