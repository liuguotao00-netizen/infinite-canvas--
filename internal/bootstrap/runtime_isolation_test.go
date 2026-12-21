package bootstrap

import (
	"sync"
	"testing"
	"time"

	"mfncanvas/internal/modules/channels/provider"
	"mfncanvas/internal/modules/channels/provider/bailian"
	paymenthost "mfncanvas/internal/modules/payment/service/gateway"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/pluginruntime"
)

type runtimeIsolationFixture struct {
	pool      *outbound.Pool
	plugins   *pluginruntime.Center
	providers *provider.Registry
}

func newRuntimeIsolationFixture(t *testing.T) runtimeIsolationFixture {
	t.Helper()
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	center, err := pluginruntime.New(t.TempDir(), pluginruntime.WithPaymentRegistryBuilder(paymenthost.BuildPluginRegistry))
	if err != nil {
		t.Fatal(err)
	}
	providers := &provider.Registry{}
	providers.Register(bailian.New())
	return runtimeIsolationFixture{pool: pool, plugins: center, providers: providers}
}

func TestRuntimeIsolationAndConcurrentReload(t *testing.T) {
	a, b := newRuntimeIsolationFixture(t), newRuntimeIsolationFixture(t)
	beforeA := a.plugins.ProtocolRegistry()
	beforeB := b.plugins.ProtocolRegistry()
	client := a.pool.OutboundHTTPClient(time.Second)
	proxy := a.pool.OutboundHTTPClientWithProxy(time.Second, "http://localhost:8888")
	if client.Transport == a.pool.CustomRelayHTTPClient(time.Second).Transport || client.Transport == a.pool.MCPHTTPClient(time.Second).Transport || client.Transport == b.pool.OutboundHTTPClient(time.Second).Transport || proxy.Transport == client.Transport {
		t.Fatal("不同出口或服务共享连接")
	}
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := a.plugins.ResyncBundledPluginsIfStale(); err != nil {
				t.Error(err)
			}
			if a.pool.OutboundHTTPClient(time.Minute).Transport != client.Transport || a.pool.OutboundHTTPClientWithProxy(time.Minute, "http://localhost:8888").Transport != proxy.Transport {
				t.Error("同一策略未复用连接池")
			}
			a.providers.Register(bailian.New())
			if _, ok := a.providers.GetProvider(bailian.New().GetProviderID()); !ok || len(a.providers.ListProviders()) != 1 {
				t.Error("并发注册丢失或重复")
			}
		}()
	}
	wg.Wait()
	if a.plugins.ProtocolRegistry() == beforeA || b.plugins.ProtocolRegistry() != beforeB {
		t.Fatal("重载未发布或影响了另一实例")
	}
	if a.providers == b.providers {
		t.Fatal("服务共享厂商注册表")
	}
	if err := b.plugins.ResyncBundledPluginsIfStale(); err != nil {
		t.Fatal(err)
	}
	if b.plugins.ProtocolRegistry() == beforeB {
		t.Fatal("另一实例被错误限频")
	}
}
