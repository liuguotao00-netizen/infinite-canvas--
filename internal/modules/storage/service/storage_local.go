package service

import (
	"errors"
	"fmt"
	"io"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/storage"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const LocalStorageProviderID = "local-disk"

// LocalStorageDataDir 统一从 DATA_DIR 派生本机对象存储根目录，避免运行期写死相对路径。
func LocalStorageDataDir() string {
	return config.DataPath("resources")
}

func LocalObjectPath(objectKey string) (string, error) {
	key := filepath.Clean(strings.TrimLeft(objectKey, "/"))
	if key == "." || strings.HasPrefix(key, "..") {
		return "", errors.New("对象路径无效")
	}
	return filepath.Join(LocalStorageDataDir(), filepath.FromSlash(key)), nil
}

func PutLocalObject(objectKey string, data []byte) error {
	path, err := LocalObjectPath(objectKey)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// putLocalObjectStream 以流式写入 + 临时文件原子 rename 落盘，避免大文件整包进内存或半写文件被读到。
func PutLocalObjectStream(objectKey string, open func() (io.ReadCloser, error)) error {
	path, err := LocalObjectPath(objectKey)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	renamed := false
	defer func() {
		_ = tmp.Close()
		if !renamed {
			_ = os.Remove(tmpName)
		}
	}()
	reader, err := open()
	if err != nil {
		return err
	}
	defer reader.Close()
	if _, err := io.Copy(tmp, reader); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	renamed = true
	return nil
}

// limitReadCloser 把有界读取器与底层文件句柄绑定，确保 Range 响应体关闭时释放文件描述符。
type limitReadCloser struct {
	io.Reader
	io.Closer
}

func GetLocalObjectStream(objectKey string, rangeHeader string) (storage.ObjectStream, error) {
	path, err := LocalObjectPath(objectKey)
	if err != nil {
		return storage.ObjectStream{}, err
	}
	return openLocalFileStream(path, rangeHeader)
}

// HeadLocalObject 仅通过 os.Stat 读取本机文件元信息与 Range 头语义，不打开文件描述符。
func HeadLocalObject(objectKey string, rangeHeader string) (storage.ObjectStream, error) {
	path, err := LocalObjectPath(objectKey)
	if err != nil {
		return storage.ObjectStream{}, err
	}
	return headLocalFileStream(path, rangeHeader)
}

func headLocalFileStream(path string, rangeHeader string) (storage.ObjectStream, error) {
	info, err := os.Stat(path)
	if err != nil {
		return storage.ObjectStream{}, err
	}
	size := info.Size()
	rangeHeader = strings.TrimSpace(rangeHeader)
	if rangeHeader != "" {
		parsed, ok := parseStorageByteRange(rangeHeader, size)
		if !ok {
			return storage.ObjectStream{
				Body: http.NoBody, StatusCode: http.StatusRequestedRangeNotSatisfiable,
				ContentLength: 0, ContentRange: fmt.Sprintf("bytes */%d", size), AcceptRanges: "bytes",
			}, nil
		}
		end := parsed.offset + parsed.length - 1
		return storage.ObjectStream{
			Body:          http.NoBody,
			StatusCode:    http.StatusPartialContent,
			ContentLength: parsed.length,
			ContentRange:  fmt.Sprintf("bytes %d-%d/%d", parsed.offset, end, size),
			AcceptRanges:  "bytes",
		}, nil
	}
	return storage.ObjectStream{Body: http.NoBody, StatusCode: http.StatusOK, ContentLength: size, AcceptRanges: "bytes"}, nil
}

func openLocalFileStream(path string, rangeHeader string) (storage.ObjectStream, error) {
	file, err := os.Open(path)
	if err != nil {
		return storage.ObjectStream{}, err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return storage.ObjectStream{}, err
	}
	size := info.Size()
	rangeHeader = strings.TrimSpace(rangeHeader)
	if rangeHeader != "" {
		parsed, ok := parseStorageByteRange(rangeHeader, size)
		if !ok {
			_ = file.Close()
			return storage.ObjectStream{
				Body: http.NoBody, StatusCode: http.StatusRequestedRangeNotSatisfiable,
				ContentLength: 0, ContentRange: fmt.Sprintf("bytes */%d", size), AcceptRanges: "bytes",
			}, nil
		}
		if _, err := file.Seek(parsed.offset, io.SeekStart); err != nil {
			_ = file.Close()
			return storage.ObjectStream{}, err
		}
		end := parsed.offset + parsed.length - 1
		return storage.ObjectStream{
			Body:          &limitReadCloser{Reader: io.LimitReader(file, parsed.length), Closer: file},
			StatusCode:    http.StatusPartialContent,
			ContentLength: parsed.length,
			ContentRange:  fmt.Sprintf("bytes %d-%d/%d", parsed.offset, end, size),
			AcceptRanges:  "bytes",
		}, nil
	}
	return storage.ObjectStream{Body: file, StatusCode: http.StatusOK, ContentLength: size, AcceptRanges: "bytes"}, nil
}

func DeleteLocalObject(objectKey string) error {
	path, err := LocalObjectPath(objectKey)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func MeasureLocalStorage() (int64, error) {
	root := LocalStorageDataDir()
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
