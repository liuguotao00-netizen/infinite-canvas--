package pluginruntime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"

	"mfncanvas/internal/shared/protocol"
)

type officialPluginPackage struct {
	path   string
	source os.FileInfo
	hash   string
	info   protocol.PluginPackageInfo
}

type officialPluginPackageMetadata struct {
	source   os.FileInfo
	hash     string
	manifest string
}

// officialPluginPackageCacheState 缓存官方插件包的 stat 指纹与清单，避免每次请求重复解包。
type officialPluginPackageCacheState struct {
	sync.Mutex
	entries map[string]officialPluginPackageMetadata
}

func newOfficialPluginPackageCacheState() *officialPluginPackageCacheState {
	return &officialPluginPackageCacheState{entries: make(map[string]officialPluginPackageMetadata)}
}

func (c *Center) inspectOfficialPluginPackage(path string) (officialPluginPackage, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return officialPluginPackage{}, err
	}
	c.packages.Lock()
	defer c.packages.Unlock()
	info, err := os.Stat(path)
	if err != nil {
		delete(c.packages.entries, path)
		return officialPluginPackage{}, err
	}
	cached, ok := c.packages.entries[path]
	if !ok || !sameOfficialPluginFile(cached.source, info) {
		delete(c.packages.entries, path)
		if !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > protocol.PluginPackageMaxBytes {
			return officialPluginPackage{}, errors.New("官方插件包不是有效大小的普通文件")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return officialPluginPackage{}, err
		}
		pkg, err := protocol.InspectPluginPackage(data)
		if err != nil {
			return officialPluginPackage{}, err
		}
		after, err := os.Stat(path)
		if err != nil {
			return officialPluginPackage{}, err
		}
		if !sameOfficialPluginFile(info, after) || int64(len(data)) != info.Size() {
			return officialPluginPackage{}, errors.New("官方插件包在校验期间发生变化")
		}
		cached = officialPluginPackageMetadata{source: info, hash: pluginHash(data), manifest: string(pkg.ManifestRaw)}
		c.packages.entries[path] = cached
	}
	raw := []byte(cached.manifest)
	var manifest protocol.Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return officialPluginPackage{}, err
	}
	return officialPluginPackage{path: path, source: cached.source, hash: cached.hash, info: protocol.PluginPackageInfo{Manifest: manifest, ManifestRaw: raw}}, nil
}

func sameOfficialPluginFile(left, right os.FileInfo) bool {
	return left != nil && right != nil && os.SameFile(left, right) && left.Size() == right.Size() && left.ModTime().Equal(right.ModTime())
}

func cachePluginPackage(path string, official officialPluginPackage) error {
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() == official.source.Size() {
		return nil
	}
	source, err := os.Open(official.path)
	if err != nil {
		return err
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil {
		return err
	}
	if !sameOfficialPluginFile(official.source, info) {
		return errors.New("官方插件包在缓存落盘前发生变化")
	}
	if os.Link(official.path, path) == nil {
		linked, err := os.Stat(path)
		if err == nil && sameOfficialPluginFile(official.source, linked) {
			return nil
		}
		_ = os.Remove(path)
		return errors.New("官方插件包在缓存链接期间发生变化")
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".plugin-*.tmp")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	defer temporary.Close()
	if err := temporary.Chmod(0o600); err != nil {
		return err
	}
	digest := sha256.New()
	written, err := io.Copy(io.MultiWriter(temporary, digest), io.LimitReader(source, official.source.Size()+1))
	if err != nil {
		return err
	}
	if written != official.source.Size() || hex.EncodeToString(digest.Sum(nil)) != official.hash {
		return errors.New("官方插件包缓存完整性校验失败")
	}
	if err := temporary.Sync(); err != nil {
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporaryPath, path)
}
