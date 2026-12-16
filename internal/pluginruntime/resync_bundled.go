package pluginruntime

import (
	"sync"
	"time"
)

var (
	bundledResyncMu     sync.Mutex
	lastBundledResyncAt time.Time
)

const bundledResyncMinInterval = 8 * time.Second

// ResyncBundled 重新扫描 plugin-packages 目录中的官方 .yingce-plugin / 清单目录并热加载协议注册表。
func (c *Center) ResyncBundled() error {
	c.mutationMu.Lock()
	defer c.mutationMu.Unlock()
	if err := c.bootstrapBundled(); err != nil {
		return err
	}
	return c.reloadLocked()
}

// ResyncBundledPluginsIfStale 限频热同步，避免管理端列表/协议下拉每次请求都全量扫盘。
func ResyncBundledPluginsIfStale() error {
	bundledResyncMu.Lock()
	defer bundledResyncMu.Unlock()
	if !lastBundledResyncAt.IsZero() && time.Since(lastBundledResyncAt) < bundledResyncMinInterval {
		return nil
	}
	center, err := Default()
	if err != nil {
		return err
	}
	if err := center.ResyncBundled(); err != nil {
		return err
	}
	lastBundledResyncAt = time.Now()
	return nil
}