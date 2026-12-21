package pluginruntime

import (
	"sync"
	"time"
)

// bundledResyncState 封装官方插件包限频热同步的锁与上次执行时间。
type bundledResyncState struct {
	mu   sync.Mutex
	last time.Time
}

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
func (c *Center) ResyncBundledPluginsIfStale() error {
	c.resync.mu.Lock()
	defer c.resync.mu.Unlock()
	if !c.resync.last.IsZero() && time.Since(c.resync.last) < bundledResyncMinInterval {
		return nil
	}
	if err := c.ResyncBundled(); err != nil {
		return err
	}
	c.resync.last = time.Now()
	return nil
}
