package service

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"mfncanvas/internal/platform/config"
)

var (
	// ErrMediaStreamLimitExceeded 表示流式写入受控临时文件时超过允许的最大字节数。
	ErrMediaStreamLimitExceeded = errors.New("媒体文件超过大小限制")
	// ErrMediaStreamEmpty 表示媒体流内容为空。
	ErrMediaStreamEmpty = errors.New("媒体内容为空")
)

const mediaStreamHeadProbeBytes = 512

// MediaStreamTempDir 返回大媒体流式下载/转存使用的受控临时目录（DATA_DIR/tmp/media-stream）。
// 当数据目录不可用时自动回落至系统临时目录下的隔离命名空间。
func MediaStreamTempDir() string {
	dir := strings.TrimSpace(config.DataPath("tmp", "media-stream"))
	if dir != "" {
		return dir
	}
	return filepath.Join(os.TempDir(), "mfncanvas-media-stream")
}

// CreateMediaStreamTempFile 在受控临时目录创建单个临时文件，调用方负责关闭句柄并清理路径。
func CreateMediaStreamTempFile(prefix string) (*os.File, string, error) {
	dir := MediaStreamTempDir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, "", err
	}
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		prefix = "stream"
	}
	file, err := os.CreateTemp(dir, prefix+"-*.tmp")
	if err != nil {
		return nil, "", err
	}
	return file, file.Name(), nil
}

// MediaStreamFile 持有流式落盘后的受控临时文件句柄、路径、字节数与前 512 字节头部探针。
// 调用方必须通过 defer m.CloseAndRemove() 及时关闭文件描述符并删除临时文件。
type MediaStreamFile struct {
	File      *os.File
	Path      string
	Size      int64
	Head      []byte
	closeOnce sync.Once
}

// CloseAndRemove 幂等关闭底层文件句柄并删除受控临时文件，避免 FD 或磁盘泄漏。
func (m *MediaStreamFile) CloseAndRemove() {
	if m == nil {
		return
	}
	m.closeOnce.Do(func() {
		if m.File != nil {
			_ = m.File.Close()
		}
		if strings.TrimSpace(m.Path) != "" {
			_ = os.Remove(m.Path)
		}
	})
}

// StreamToTempFile 以 io.Copy + io.LimitReader 将任意 io.Reader 流式落盘至受控临时文件，
// 避免大视频/大音频整包加载进 Go 堆内存引发 3.3x OOM：
//   - maxBytes > 0 时严格限制最大写入字节，超限返回 ErrMediaStreamLimitExceeded 并自动清理临时文件；
//   - 写入为 0 字节时返回 ErrMediaStreamEmpty 并自动清理临时文件；
//   - 成功后自动读取前 512 字节填充 Head 并将文件偏移重置回文件开头。
func StreamToTempFile(src io.Reader, maxBytes int64, prefix string) (*MediaStreamFile, error) {
	if src == nil {
		return nil, ErrMediaStreamEmpty
	}
	file, path, err := CreateMediaStreamTempFile(prefix)
	if err != nil {
		return nil, err
	}
	cleanup := func() {
		_ = file.Close()
		_ = os.Remove(path)
	}
	reader := src
	if maxBytes > 0 {
		reader = io.LimitReader(src, maxBytes+1)
	}
	written, copyErr := io.Copy(file, reader)
	if copyErr != nil {
		cleanup()
		return nil, copyErr
	}
	if maxBytes > 0 && written > maxBytes {
		cleanup()
		return nil, ErrMediaStreamLimitExceeded
	}
	if written == 0 {
		cleanup()
		return nil, ErrMediaStreamEmpty
	}
	if _, seekErr := file.Seek(0, io.SeekStart); seekErr != nil {
		cleanup()
		return nil, seekErr
	}
	headLen := min(int64(mediaStreamHeadProbeBytes), written)
	head := make([]byte, headLen)
	n, readErr := io.ReadFull(file, head)
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		cleanup()
		return nil, readErr
	}
	if _, seekErr := file.Seek(0, io.SeekStart); seekErr != nil {
		cleanup()
		return nil, seekErr
	}
	return &MediaStreamFile{
		File: file,
		Path: path,
		Size: written,
		Head: head[:n],
	}, nil
}

// isPathWithinMediaStreamDir 校验路径严格落在受控临时目录内。
func isPathWithinMediaStreamDir(filePath string) bool {
	cleaned := filepath.Clean(strings.TrimSpace(filePath))
	root := filepath.Clean(MediaStreamTempDir())
	if cleaned == "" || root == "" || cleaned == root {
		return false
	}
	rel, err := filepath.Rel(root, cleaned)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
