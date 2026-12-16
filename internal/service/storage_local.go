package service

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"mfncanvas/internal/config"
	"mfncanvas/internal/model"
)

const localStorageProviderID = "local-disk"

func localStorageDataDir() string {
	dsn := strings.TrimSpace(config.Cfg.DatabaseDSN)
	pathPart := dsn
	if index := strings.Index(dsn, "?"); index >= 0 {
		pathPart = dsn[:index]
	}
	if config.Cfg.StorageDriver == "sqlite" && pathPart != "" && pathPart != ":memory:" && !strings.HasPrefix(pathPart, "file:") {
		dir := filepath.Dir(pathPart)
		if dir != "" && dir != "." {
			return filepath.Join(dir, "resources")
		}
	}
	return filepath.Join("data", "resources")
}

func localObjectPath(objectKey string) (string, error) {
	key := filepath.Clean(strings.TrimLeft(objectKey, "/"))
	if key == "." || strings.HasPrefix(key, "..") {
		return "", errors.New("对象路径无效")
	}
	return filepath.Join(localStorageDataDir(), filepath.FromSlash(key)), nil
}

func putLocalObject(objectKey string, data []byte) error {
	path, err := localObjectPath(objectKey)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func getLocalObjectStream(objectKey string, rangeHeader string) (storageObjectStream, error) {
	path, err := localObjectPath(objectKey)
	if err != nil {
		return storageObjectStream{}, err
	}
	return openLocalFileStream(path, rangeHeader)
}

func openLocalFileStream(path string, rangeHeader string) (storageObjectStream, error) {
	file, err := os.Open(path)
	if err != nil {
		return storageObjectStream{}, err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return storageObjectStream{}, err
	}
	size := info.Size()
	if parsed, ok := parseStorageByteRange(rangeHeader, size); ok {
		if _, err := file.Seek(parsed.offset, io.SeekStart); err != nil {
			_ = file.Close()
			return storageObjectStream{}, err
		}
		end := parsed.offset + parsed.length - 1
		return storageObjectStream{
			Body:          io.NopCloser(io.LimitReader(file, parsed.length)),
			StatusCode:    http.StatusPartialContent,
			ContentLength: parsed.length,
			ContentRange:  fmt.Sprintf("bytes %d-%d/%d", parsed.offset, end, size),
			AcceptRanges:  true,
		}, nil
	}
	return storageObjectStream{Body: file, StatusCode: http.StatusOK, ContentLength: size, AcceptRanges: true}, nil
}

func deleteLocalObject(objectKey string) error {
	path, err := localObjectPath(objectKey)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func measureLocalStorage() (int64, error) {
	root := localStorageDataDir()
	var total int64
	err := filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total, err
}

func localDiskProvider(storage model.PrivateStorageSetting) model.StorageProvider {
	prefix := "canvas"
	return model.StorageProvider{
		ID:            localStorageProviderID,
		Name:          "服务器本地",
		Vendor:        model.StorageVendorLocal,
		Type:          model.StorageProviderTypeLocal,
		Enabled:       true,
		PathPrefix:    prefix,
		PublicBaseURL: strings.TrimRight(strings.TrimSpace(storage.ServerPublicBaseURL), "/"),
	}
}
