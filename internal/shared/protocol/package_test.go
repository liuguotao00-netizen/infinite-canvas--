package protocol

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

func TestParsePluginPackageRejectsBareManifest(t *testing.T) {
	if _, err := ParsePluginPackage([]byte(`{"apiVersion":"yingce.plugin/v1"}`)); err == nil {
		t.Fatal("bare JSON manifest was accepted as a plugin package")
	}
}

func TestParsePluginPackageValidatesWebEntry(t *testing.T) {
	manifest := []byte(`{
        "apiVersion":"yingce.plugin/v1",
        "id":"ui-extension",
        "name":"UI Extension",
        "version":"1.0.0",
        "entry":"web/entry.js",
        "surfaces":["fullscreen"],
        "runtime":{"web":"sandbox"},
        "contributes":{"commands":[{"id":"ui-extension/open","label":"Open UI"}]}
    }`)
	pkg, err := ParsePluginPackage(zipPluginPackage(t, map[string][]byte{"manifest.json": manifest, "web/entry.js": []byte("self.postMessage({type:'ready'})")}))
	if err != nil {
		t.Fatal(err)
	}
	if pkg.Manifest.Entry != "web/entry.js" || len(pkg.Files["web/entry.js"]) == 0 {
		t.Fatalf("package = %#v", pkg)
	}

	missingEntry := zipPluginPackage(t, map[string][]byte{"manifest.json": manifest})
	if _, err := ParsePluginPackage(missingEntry); err == nil {
		t.Fatal("missing web entry was accepted")
	}

	forbidden := zipPluginPackage(t, map[string][]byte{"manifest.json": manifest, "web/entry.js": []byte("ready"), "server/entry.js": []byte("unsafe")})
	if _, err := ParsePluginPackage(forbidden); err == nil {
		t.Fatal("forbidden package path was accepted")
	}
}

func TestParsePluginPackageAcceptsTaggedRPCBackend(t *testing.T) {
	manifest := []byte(`{
        "apiVersion":"yingce.plugin/v1",
        "id":"tagged-payment",
        "name":"Tagged Payment",
        "version":"1.0.0",
        "author":"Test",
        "enabled":true,
        "runtime":{"backend":"rpc","backendEntry":"backend/provider"},
        "contributes":{"paymentProviders":[{"id":"tagged-pay","label":"Tagged","icon":"brand:test","checkoutMode":"qr_code","expiryPolicy":{"defaultMinutes":30,"minMinutes":5,"maxMinutes":1440}}]}
    }`)
	pkg, err := ParsePluginPackage(zipPluginPackage(t, map[string][]byte{
		"manifest.json":                 manifest,
		"backend/provider-darwin-arm64": []byte("darwin-provider"),
	}))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := pkg.Files["backend/provider"]; ok {
		t.Fatal("canonical backend/provider should not be required when a tagged artifact exists")
	}

	if _, err := ParsePluginPackage(zipPluginPackage(t, map[string][]byte{"manifest.json": manifest})); err == nil {
		t.Fatal("rpc package without any backend artifact was accepted")
	}
}

// InspectPluginPackage 只解压清单：结构校验与 ParsePluginPackage 相同（路径白名单、运行时入口），
// 但返回值不携带文件内容，调用方无法把「只校验过结构」的可执行文件写盘。
func TestInspectPluginPackageValidatesStructureWithoutContents(t *testing.T) {
	manifest := []byte(`{
        "apiVersion":"yingce.plugin/v1",
        "id":"tagged-payment",
        "name":"Tagged Payment",
        "version":"1.0.0",
        "author":"Test",
        "enabled":true,
        "runtime":{"backend":"rpc","backendEntry":"backend/provider"},
        "contributes":{"paymentProviders":[{"id":"tagged-pay","label":"Tagged","icon":"brand:test","checkoutMode":"qr_code","expiryPolicy":{"defaultMinutes":30,"minMinutes":5,"maxMinutes":1440}}]}
    }`)
	info, err := InspectPluginPackage(zipPluginPackage(t, map[string][]byte{"manifest.json": manifest, "backend/provider-linux-amd64": []byte("binary")}))
	if err != nil {
		t.Fatal(err)
	}
	if info.Manifest.Metadata.ID != "tagged-payment" || len(info.ManifestRaw) == 0 {
		t.Fatalf("info = %#v", info)
	}
	if _, err := InspectPluginPackage(zipPluginPackage(t, map[string][]byte{"manifest.json": manifest})); err == nil {
		t.Fatal("rpc package without any backend artifact was accepted by inspection")
	}
	if _, err := InspectPluginPackage(zipPluginPackage(t, map[string][]byte{"manifest.json": manifest, "backend/provider": []byte("x"), "server/evil": []byte("x")})); err == nil {
		t.Fatal("forbidden package path was accepted by inspection")
	}
}

// ParsePluginPackageFiles 只解压选中的条目；未选中的条目以 nil 登记，便于存在性判断。
func TestParsePluginPackageFilesLoadsOnlySelectedEntries(t *testing.T) {
	manifest := []byte(`{"apiVersion":"yingce.plugin/v1","id":"tagged-payment","name":"Tagged Payment","version":"1.0.0","author":"Test","enabled":true,"runtime":{"backend":"rpc","backendEntry":"backend/provider"},"contributes":{"paymentProviders":[{"id":"tagged-pay","label":"Tagged","icon":"brand:test","checkoutMode":"qr_code","expiryPolicy":{"defaultMinutes":30,"minMinutes":5,"maxMinutes":1440}}]}}`)
	data := zipPluginPackage(t, map[string][]byte{
		"manifest.json":                 manifest,
		"backend/provider-linux-amd64":  []byte("linux"),
		"backend/provider-darwin-arm64": []byte("darwin"),
	})
	pkg, err := ParsePluginPackageFiles(data, func(name string) bool { return name == "backend/provider-linux-amd64" })
	if err != nil {
		t.Fatal(err)
	}
	if string(pkg.Files["backend/provider-linux-amd64"]) != "linux" {
		t.Fatalf("selected entry content = %q", pkg.Files["backend/provider-linux-amd64"])
	}
	if content, listed := pkg.Files["backend/provider-darwin-arm64"]; !listed || content != nil {
		t.Fatalf("unselected entry must be listed with nil content, got listed=%v content=%q", listed, content)
	}
	if len(pkg.ManifestRaw) == 0 {
		t.Fatal("manifest must always be loaded")
	}
}

func zipPluginPackage(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, data := range files {
		file, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestParsePluginPackageBlocksZipBombAndTotalSizeLimit(t *testing.T) {
	manifest := []byte(`{
		"apiVersion":"yingce.plugin/v1",
		"id":"zip-bomb-test",
		"name":"Zip Bomb Test",
		"version":"1.0.0",
		"author":"Test",
		"contributes":{"smsProviders":[{"id":"zip-bomb-sms","label":"Bomb"}]}
	}`)

	t.Run("单文件高压缩比 Zip Bomb 立即拦截", func(t *testing.T) {
		// 4 MiB 全零数据经 DEFLATE 压缩后约 ~4 KiB，压缩比 > 900x，远超 100x 上限。
		bomb := zipPluginPackage(t, map[string][]byte{
			"manifest.json":   manifest,
			"assets/bomb.bin": bytes.Repeat([]byte{0}, 4<<20),
		})
		if _, err := ParsePluginPackage(bomb); err == nil || !strings.Contains(err.Error(), "compression ratio") {
			t.Fatalf("single-file zip bomb expected compression ratio error, got %v", err)
		}
		if _, err := InspectPluginPackage(bomb); err == nil || !strings.Contains(err.Error(), "compression ratio") {
			t.Fatalf("InspectPluginPackage single-file zip bomb expected compression ratio error, got %v", err)
		}
	})

	t.Run("拆分多小文件绕过单文件阈值的高压缩比 Zip Bomb 被整包比率拦截", func(t *testing.T) {
		files := map[string][]byte{"manifest.json": manifest}
		// 6 个 800 KiB 全零文件（每个 < 1 MiB 阈值，总计 4.8 MiB，压缩后不足 10 KiB，整包压缩比 > 400x）。
		chunk := bytes.Repeat([]byte{0}, 800<<10)
		for i := 0; i < 6; i++ {
			files[fmt.Sprintf("assets/part-%d.bin", i)] = chunk
		}
		bomb := zipPluginPackage(t, files)
		if _, err := ParsePluginPackage(bomb); err == nil || !strings.Contains(err.Error(), "compression ratio") {
			t.Fatalf("multi-file zip bomb expected compression ratio error, got %v", err)
		}
	})

	t.Run("总解压大小超过硬上限立即拦截", func(t *testing.T) {
		// 用重复模式加高熵填充生成低压缩比数据：压缩比 ~1.5x（低于 100x），但总解压超过 64 MiB 且压缩包本身 <= 48 MiB。
		// 构造 6 个 12 MiB 文件 = 72 MiB 解压大小，使用伪随机高熵块让每个文件压成 ~6 MiB（整包 ~36 MiB < 48 MiB）。
		incompressible := make([]byte, 12<<20)
		// 每 64 字节填充 32 字节 SHA-256 哈希 + 32 字节重复字节 -> 压缩比约 2x，6 份压缩后 ~36 MiB，解压 72 MiB > 64 MiB。
		var seed [32]byte
		for offset := 0; offset+64 <= len(incompressible); offset += 64 {
			seed = sha256.Sum256(seed[:])
			copy(incompressible[offset:offset+32], seed[:])
		}
		files := map[string][]byte{"manifest.json": manifest}
		for i := 0; i < 6; i++ {
			files[fmt.Sprintf("assets/blob-%d.bin", i)] = incompressible
		}
		oversized := zipPluginPackage(t, files)
		if len(oversized) > PluginPackageMaxBytes {
			t.Fatalf("test archive unexpectedly exceeded PluginPackageMaxBytes: %d", len(oversized))
		}
		if _, err := ParsePluginPackage(oversized); err == nil || !strings.Contains(err.Error(), "total uncompressed size") {
			t.Fatalf("oversized uncompressed package expected total size error, got %v", err)
		}
	})
}
