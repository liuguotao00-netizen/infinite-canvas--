// Package runtime 只负责 Node 子进程监督、stdin/stdout NDJSON、临时目录隔离与取消/kill。
// 不提供 HTTP 路由、不访问数据库、不依赖 service/application/repository/handler。
package runtime

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	runMarkerFileName = ".agent-run.json"
	defaultOrphanTTL  = 24 * time.Hour
	maxRunMarkerBytes = 1024
)

// RunDir 是单次 Run 的隔离临时目录（0700 权限），结构与远端 agent-runner/run-directories.mjs 保持一致。
type RunDir struct {
	Root      string
	Work      string
	Home      string
	Tmp       string
	AgentDir  string
	parentPID int
	createdAt int64
}

type runDirMarker struct {
	Version   int   `json:"version"`
	ParentPID int   `json:"parentPID"`
	ChildPID  int   `json:"childPID"`
	CreatedAt int64 `json:"createdAt"`
}

func resolveRunTempRoot(root string) string {
	if strings.TrimSpace(root) == "" {
		return filepath.Join(os.TempDir(), "mfncanvas-agent-runs")
	}
	return strings.TrimSpace(root)
}

// ensurePrivateRunRoot 校验并初始化私有临时根目录：必须是非符号链接的私有目录（无 group/other 权限）且归当前用户所有。
func ensurePrivateRunRoot(root string) (string, error) {
	absRoot, err := filepath.Abs(resolveRunTempRoot(root))
	if err != nil {
		return "", fmt.Errorf("resolve agent run root: %w", err)
	}
	info, err := os.Lstat(absRoot)
	if errors.Is(err, os.ErrNotExist) {
		if mkErr := os.MkdirAll(absRoot, 0o700); mkErr != nil {
			return "", fmt.Errorf("create agent run root: %w", mkErr)
		}
		if chmodErr := os.Chmod(absRoot, 0o700); chmodErr != nil {
			return "", fmt.Errorf("chmod agent run root: %w", chmodErr)
		}
		info, err = os.Lstat(absRoot)
	}
	if err != nil {
		return "", fmt.Errorf("stat agent run root: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || !isOwnedByCurrentUser(info) {
		return "", errors.New("agent temporary root must be a private directory owned by the service")
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		// 拒绝任何 group/other 可写目录；若仅含读/执行位（如 Go t.TempDir() 在私有 0700 父目录下创建的 0755 子目录），
		// 仅当其直接父目录已严格 0700 归属当前用户时自动收紧至 0700，否则一律拒绝。
		if perm&0o022 != 0 || !isStrictPrivateDir(filepath.Dir(absRoot)) {
			return "", errors.New("agent temporary root must be a private directory owned by the service")
		}
		if chmodErr := os.Chmod(absRoot, 0o700); chmodErr != nil {
			return "", fmt.Errorf("chmod agent run root: %w", chmodErr)
		}
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", fmt.Errorf("realpath agent run root: %w", err)
	}
	return realRoot, nil
}

func isStrictPrivateDir(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	return info.IsDir() && info.Mode()&os.ModeSymlink == 0 && info.Mode().Perm()&0o077 == 0 && isOwnedByCurrentUser(info)
}

// CreateRunDir 在指定私有根目录下创建单次 Run 的隔离目录、子目录（work/home/tmp/agent）与 .agent-run.json 标记文件。
func CreateRunDir(root, runID string) (*RunDir, error) {
	realRoot, err := ensurePrivateRunRoot(root)
	if err != nil {
		return nil, err
	}
	safe := sanitizeName(runID)
	base, err := os.MkdirTemp(realRoot, "agent-run-"+safe+"-")
	if err != nil {
		return nil, fmt.Errorf("create agent run dir: %w", err)
	}
	if err := os.Chmod(base, 0o700); err != nil {
		_ = os.RemoveAll(base)
		return nil, fmt.Errorf("chmod agent run dir: %w", err)
	}
	dir := &RunDir{
		Root:      base,
		Work:      filepath.Join(base, "work"),
		Home:      filepath.Join(base, "home"),
		Tmp:       filepath.Join(base, "tmp"),
		AgentDir:  filepath.Join(base, "agent"),
		parentPID: os.Getpid(),
		createdAt: time.Now().UnixMilli(),
	}
	for _, sub := range []string{dir.Work, dir.Home, dir.Tmp, dir.AgentDir} {
		if err := os.MkdirAll(sub, 0o700); err != nil {
			_ = os.RemoveAll(base)
			return nil, fmt.Errorf("create agent run subdir: %w", err)
		}
		if err := os.Chmod(sub, 0o700); err != nil {
			_ = os.RemoveAll(base)
			return nil, fmt.Errorf("chmod agent run subdir: %w", err)
		}
	}
	if err := writeRunMarkerExclusive(filepath.Join(base, runMarkerFileName), runDirMarker{
		Version:   1,
		ParentPID: dir.parentPID,
		ChildPID:  0,
		CreatedAt: dir.createdAt,
	}); err != nil {
		_ = os.RemoveAll(base)
		return nil, fmt.Errorf("write agent run marker: %w", err)
	}
	return dir, nil
}

// recordChildPID 在子进程启动后原子更新 .agent-run.json 中的 childPID，供启动期孤儿清扫判定存活状态。
func (d *RunDir) recordChildPID(pid int) error {
	if d == nil || d.Root == "" || pid <= 0 {
		return nil
	}
	markerPath := filepath.Join(d.Root, runMarkerFileName)
	tmpPath := markerPath + ".tmp"
	if err := writeRunMarkerExclusive(tmpPath, runDirMarker{
		Version:   1,
		ParentPID: d.parentPID,
		ChildPID:  pid,
		CreatedAt: d.createdAt,
	}); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, markerPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func writeRunMarkerExclusive(path string, marker runDirMarker) error {
	data, err := json.Marshal(marker)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}

// sweepOrphanRunDirs 扫描并清理私有临时根目录下的孤儿运行目录：
// 1. 合法 .agent-run.json 且父/子进程均已退出时立即回收；
// 2. 缺失或损坏标记文件的残留目录按 orphanTTL 兜底回收，防止误删并发创建中的目录。
func sweepOrphanRunDirs(root string, orphanTTL time.Duration, now time.Time, isActive func(string) bool, logger *slog.Logger) {
	if orphanTTL <= 0 {
		orphanTTL = defaultOrphanTTL
	}
	realRoot, err := ensurePrivateRunRoot(root)
	if err != nil {
		if logger != nil {
			logger.Warn("agent orphan sweep skipped invalid temp root", "root", root, "err", err)
		}
		return
	}
	entries, err := os.ReadDir(realRoot)
	if err != nil {
		if logger != nil {
			logger.Warn("agent orphan sweep read root failed", "root", realRoot, "err", err)
		}
		return
	}
	currentPID := os.Getpid()
	for _, entry := range entries {
		name := entry.Name()
		if !isRunDirName(name) || !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		dirPath := filepath.Join(realRoot, name)
		if isActive != nil && isActive(dirPath) {
			continue
		}
		dirInfo, statErr := os.Lstat(dirPath)
		if statErr != nil || !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 || !isOwnedByCurrentUser(dirInfo) {
			continue
		}
		shouldRemove, removeReasonErr := inspectOrphanRunDir(dirPath, dirInfo, currentPID, orphanTTL, now)
		if removeReasonErr != nil && logger != nil {
			logger.Warn("agent orphan directory inspection failed", "path", dirPath, "err", removeReasonErr)
		}
		if !shouldRemove {
			continue
		}
		if isActive != nil && isActive(dirPath) {
			continue
		}
		if rmErr := os.RemoveAll(dirPath); rmErr != nil && logger != nil {
			logger.Warn("agent orphan directory cleanup failed", "path", dirPath, "err", rmErr)
		}
	}
}

func inspectOrphanRunDir(dirPath string, dirInfo os.FileInfo, currentPID int, orphanTTL time.Duration, now time.Time) (bool, error) {
	markerPath := filepath.Join(dirPath, runMarkerFileName)
	file, err := openReadOnlyNoFollow(markerPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return now.Sub(dirInfo.ModTime()) >= orphanTTL, nil
		}
		return false, err
	}
	defer file.Close()

	markerInfo, err := file.Stat()
	if err != nil {
		return false, err
	}
	if !markerInfo.Mode().IsRegular() || markerInfo.Size() > maxRunMarkerBytes || markerInfo.Mode().Perm()&0o077 != 0 {
		return false, nil
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxRunMarkerBytes+1))
	if err != nil {
		return false, err
	}
	if len(raw) > maxRunMarkerBytes {
		return false, nil
	}
	var marker runDirMarker
	if err := json.Unmarshal(raw, &marker); err != nil {
		return now.Sub(dirInfo.ModTime()) >= orphanTTL, nil
	}
	if marker.Version != 1 || marker.CreatedAt <= 0 {
		return false, nil
	}
	// 同进程且尚未记录子进程 PID 的极新目录可能正由同进程其他实例初始化，留给 TTL 兜底而不立即误删。
	if marker.ParentPID == currentPID && marker.ChildPID == 0 {
		return now.Sub(time.UnixMilli(marker.CreatedAt)) >= orphanTTL, nil
	}
	parentAlive := marker.ParentPID != currentPID && processAlive(marker.ParentPID)
	childAlive := marker.ChildPID > 0 && processAlive(marker.ChildPID)
	if parentAlive || childAlive {
		return false, nil
	}
	return true, nil
}

func isRunDirName(name string) bool {
	return strings.HasPrefix(name, "agent-run-") || strings.HasPrefix(name, "run-")
}

func (d *RunDir) Cleanup() {
	if d == nil || d.Root == "" {
		return
	}
	_ = os.RemoveAll(d.Root)
}

func sanitizeName(value string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(value) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	if b.Len() == 0 {
		return "run"
	}
	if b.Len() > 48 {
		return b.String()[:48]
	}
	return b.String()
}
