package service

import (
	"sync"
	"testing"
)

// TestPresetCatalogDeepCopiesAndConcurrentLookup 确保共享 Catalog 的查询返回深拷贝，
// 并发读取不产生竞态，且调用方修改不会污染 Catalog 内的原始预设。
func TestPresetCatalogDeepCopiesAndConcurrentLookup(t *testing.T) {
	catalog, err := NewPresetCatalog()
	if err != nil {
		t.Fatal(err)
	}
	presets := catalog.Entries()
	if len(presets) == 0 {
		t.Fatal("expected embedded presets")
	}
	provider := presets[0].Provider
	modelName := ""
	if len(presets[0].Models) > 0 {
		modelName = presets[0].Models[0]
		presets[0].Models[0] = "mutated-model"
	}
	if len(presets[0].Video.Ratios) > 0 {
		presets[0].Video.Ratios[0] = "mutated-ratio"
	}
	if len(presets[0].Video.Operations) > 0 {
		presets[0].Video.Operations[0] = "mutated-operation"
	}
	fresh := catalog.Entries()
	if len(fresh[0].Models) > 0 && fresh[0].Models[0] == "mutated-model" {
		t.Fatal("models slice leaked between calls")
	}
	if len(fresh[0].Video.Ratios) > 0 && fresh[0].Video.Ratios[0] == "mutated-ratio" {
		t.Fatal("ratios slice leaked between calls")
	}
	if len(fresh[0].Video.Operations) > 0 && fresh[0].Video.Operations[0] == "mutated-operation" {
		t.Fatal("operations slice leaked between calls")
	}
	if modelName != "" {
		pointer := catalog.Lookup(provider, modelName)
		if pointer == nil {
			t.Fatal("expected preset lookup by original model")
		}
		if len(pointer.Ratios) > 0 && pointer.Ratios[0] == "mutated-ratio" {
			t.Fatal("preset lookup shares mutable slices")
		}
		// 修改 Lookup 返回值同样不能污染后续查询。
		if len(pointer.Operations) > 0 {
			original := pointer.Operations[0]
			pointer.Operations[0] = "lookup-mutated"
			again := catalog.Lookup(provider, modelName)
			if again != nil && len(again.Operations) > 0 && again.Operations[0] != original {
				t.Fatal("lookup result shares mutable operations slice")
			}
		}
	}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			items := catalog.Entries()
			if len(items) == 0 {
				t.Error("concurrent Entries returned empty")
			}
			_ = catalog.Lookup(provider, modelName)
			_ = DefaultModelCapabilityConfigForProtocolWithCatalog(catalog, provider, "video", modelName)
		}()
	}
	wg.Wait()
}
