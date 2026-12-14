package pluginruntime

import (
	"archive/zip"
	"bytes"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
)

func packManifestDir(dir string) ([]byte, string, error) {
	manifestPath := filepath.Join(dir, manifestFileName)
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, "", err
	}
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	entry, err := writer.Create(manifestFileName)
	if err != nil {
		return nil, "", err
	}
	if _, err := entry.Write(raw); err != nil {
		return nil, "", err
	}
	if err := writer.Close(); err != nil {
		return nil, "", err
	}
	name := filepath.Base(dir) + ".yingce-plugin"
	return buf.Bytes(), name, nil
}

func parseSHA256(value string) ([]byte, error) {
	return hex.DecodeString(value)
}

func packManifestRaw(raw []byte) ([]byte, error) {
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	entry, err := writer.Create(manifestFileName)
	if err != nil {
		return nil, err
	}
	if _, err := entry.Write(raw); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func readZipManifest(data []byte) ([]byte, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	for _, file := range reader.File {
		if file.Name == manifestFileName {
			rc, err := file.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(rc)
		}
	}
	return nil, os.ErrNotExist
}