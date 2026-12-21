package service

import (
	"archive/zip"
	"bytes"

	"strings"
)

func PackDeclarativeProtocolPlugin(manifestRaw []byte) ([]byte, error) {
	var data bytes.Buffer
	writer := zip.NewWriter(&data)
	header := &zip.FileHeader{Name: "manifest.json", Method: zip.Deflate}
	entry, err := writer.CreateHeader(header)
	if err != nil {
		return nil, err
	}
	if _, err := entry.Write(manifestRaw); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return data.Bytes(), nil
}

func RenameProtocolReferences(value any, previous, next string) {
	switch value := value.(type) {
	case map[string]any:
		for key, child := range value {
			if text, ok := child.(string); ok && (key == "$ref" || key == "binding") {
				prefix := "providerOptions." + previous + "."
				requestPrefix := "request." + prefix
				if strings.HasPrefix(text, prefix) {
					value[key] = "providerOptions." + next + "." + strings.TrimPrefix(text, prefix)
				} else if strings.HasPrefix(text, requestPrefix) {
					value[key] = "request.providerOptions." + next + "." + strings.TrimPrefix(text, requestPrefix)
				}
			} else {
				RenameProtocolReferences(child, previous, next)
			}
		}
	case []any:
		for _, child := range value {
			RenameProtocolReferences(child, previous, next)
		}
	}
}
