package provider

import (
	"sync"
)

// Registry 插件注册中心
type Registry struct {
	mu        sync.RWMutex
	providers []ModelCatalogPlugin
}

// Register 注册插件
func (r *Registry) Register(discovery ModelCatalogPlugin) {
	r.mu.Lock()
	defer r.mu.Unlock()

	id := discovery.GetProviderID()
	for index, registered := range r.providers {
		if registered.GetProviderID() == id {
			r.providers[index] = discovery
			return
		}
	}
	r.providers = append(r.providers, discovery)
}

// GetProvider 根据 ID 获取插件
func (r *Registry) GetProvider(id string) (ModelCatalogPlugin, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, registered := range r.providers {
		if registered.GetProviderID() == id {
			return registered, true
		}
	}
	return nil, false
}

// MatchProvider 根据配置匹配插件
func (r *Registry) MatchProvider(baseURL string, headers map[string]string) ModelCatalogPlugin {
	r.mu.RLock()
	defer r.mu.RUnlock()

	// 按注册顺序匹配，避免 map 遍历导致多个厂商规则命中时结果不稳定。
	for _, registered := range r.providers {
		if registered.Match(baseURL, headers) {
			return registered
		}
	}
	return nil
}

// ListProviders 列出所有已注册插件
func (r *Registry) ListProviders() []ProviderMetadata {
	r.mu.RLock()
	defer r.mu.RUnlock()

	result := make([]ProviderMetadata, 0, len(r.providers))
	for _, registered := range r.providers {
		result = append(result, registered.GetMetadata())
	}
	return result
}
