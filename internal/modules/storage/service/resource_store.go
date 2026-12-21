package service

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"

	storagedto "mfncanvas/internal/modules/storage/dto"

	_ "image/gif"

	_ "image/jpeg"

	_ "image/png"
	"io"
	"os"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/image/webp"
)

// StoredResource 写入后的对外引用（影策同构合同）。
type StoredResource struct {
	ID         string
	URL        string
	StorageKey string
	Bytes      int64
	MimeType   string
	Width      int
	Height     int
	DurationMs int64
}

func ImageDimensionsFromFile(filePath string) (int, int) {
	file, err := os.Open(filePath)
	if err != nil {
		return 0, 0
	}
	defer file.Close()
	if config, _, err := image.DecodeConfig(file); err == nil {
		return config.Width, config.Height
	}
	if _, err := file.Seek(0, io.SeekStart); err == nil {
		if config, err := webp.DecodeConfig(file); err == nil {
			return config.Width, config.Height
		}
	}
	return 0, 0
}

// imageDimensions 对齐影策：从图片字节探测宽高；失败返回 0,0。
func ImageDimensions(data []byte) (int, int) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		// webp 不在标准库，单独尝试。
		if cfg, err := webp.DecodeConfig(bytes.NewReader(data)); err == nil {
			return cfg.Width, cfg.Height
		}
		return 0, 0
	}
	return config.Width, config.Height
}

func ToStoredResource(resource *storagedto.Resource) StoredResource {
	return StoredResource{
		ID: resource.ID, URL: ResourceFileURL(resource.ID), StorageKey: ResourceStorageKey(resource.ID),
		Bytes: resource.Size, MimeType: resource.MimeType, Width: resource.Width, Height: resource.Height, DurationMs: resource.DurationMs,
	}
}

func NormalizedResourceUploadKey(identity string) *string {
	identity = strings.TrimSpace(identity)
	if identity == "" {
		return nil
	}
	digest := sha256.Sum256([]byte(identity))
	value := hex.EncodeToString(digest[:])
	return &value
}

type ResourceContentSource struct {
	Size        int64
	PayloadHash string
	Data        []byte
	Path        string
}

func (source ResourceContentSource) Open() (io.ReadCloser, error) {
	if strings.TrimSpace(source.Path) != "" {
		return os.Open(source.Path)
	}
	return io.NopCloser(bytes.NewReader(source.Data)), nil
}

func LocalResourceObjectKey(userID, kind, fileName, mimeType string, now time.Time) string {
	ext := path.Ext(fileName)
	if ext == "" {
		ext = ExtensionForContentType(mimeType)
	}
	return path.Join("users", safeResourceSegment(userID), kind, now.Format("2006/01/02"), uuid.NewString()+ext)
}

func safeResourceSegment(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "unknown"
	}
	var b strings.Builder
	for _, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') || char == '-' || char == '_' {
			b.WriteRune(char)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func NormalizeResourceKind(kind, mimeType string) string {
	kind = strings.ToLower(strings.TrimSpace(kind))
	switch kind {
	case "image", "video", "audio", "file":
		return kind
	}
	mimeType = strings.ToLower(strings.TrimSpace(mimeType))
	switch {
	case strings.HasPrefix(mimeType, "image/"):
		return "image"
	case strings.HasPrefix(mimeType, "video/"):
		return "video"
	case strings.HasPrefix(mimeType, "audio/"):
		return "audio"
	default:
		return "file"
	}
}

var ErrNoCloudStorageProvider = errors.New("没有可用对象存储配置")
