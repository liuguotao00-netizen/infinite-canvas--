package archtest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"mfncanvas/internal/shared/protocol"
)

// TestImageParameterCrossStackAndPluginLockContract 永久守卫：
// 1) 后端 protocol.ImageParameter 与前端 ImageParameter 16 个字段双向零漂移；
// 2) 前端 manifestImageParametersFromProtocol 不得丢弃 encoding / default / models 等关键契约字段；
// 3) plugin-packages/*.yingce-plugin 与 scripts/yingce-plugin-packages.lock.json SHA256 100% 对齐。
func TestImageParameterCrossStackAndPluginLockContract(t *testing.T) {
	goKeys := structJSONKeys(reflect.TypeOf(protocol.ImageParameter{}))
	tsImageCapSrc := readRepoFile(t, "web/src/shared/types/image-capability.ts")
	tsKeys := tsBlockKeys(tsTypeBlock(tsImageCapSrc, "ImageParameter"))
	if len(tsKeys) == 0 {
		t.Fatal("前端 web/src/shared/types/image-capability.ts 缺少 ImageParameter 类型定义")
	}
	for key := range goKeys {
		if !tsKeys[key] {
			t.Errorf("ImageParameter 跨端契约漂移：后端字段 %q 未出现在前端 ImageParameter", key)
		}
	}
	for key := range tsKeys {
		if !goKeys[key] {
			t.Errorf("ImageParameter 跨端契约漂移：前端字段 %q 未出现在后端 protocol.ImageParameter", key)
		}
	}

	imageParamsSrc := readRepoFile(t, "web/src/shared/lib/image-parameters.ts")
	for _, mustForward := range []string{
		"description:", "values:", "min:", "max:", "step:", "maxLength:",
		"default:", "required:", "pricing:", "binding:", "encoding:", "models:", "enabled:",
	} {
		if !strings.Contains(imageParamsSrc, mustForward) {
			t.Errorf("manifestImageParametersFromProtocol 漏透传协议参数字段 %s", strings.TrimSuffix(mustForward, ":"))
		}
	}

	type lockEntry struct {
		Name   string `json:"name"`
		SHA256 string `json:"sha256"`
	}
	type lockFile struct {
		Count    int         `json:"count"`
		Packages []lockEntry `json:"packages"`
	}
	rawLock := readRepoFile(t, "scripts/yingce-plugin-packages.lock.json")
	var parsed lockFile
	if err := json.Unmarshal([]byte(rawLock), &parsed); err != nil {
		t.Fatalf("parse yingce-plugin-packages.lock.json: %v", err)
	}
	root := repoRootForTest(t)
	pkgDir := filepath.Join(root, "plugin-packages")
	entries, err := os.ReadDir(pkgDir)
	if err != nil {
		t.Fatalf("read plugin-packages: %v", err)
	}
	actual := map[string]string{}
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), "._") || !strings.HasSuffix(entry.Name(), ".yingce-plugin") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(pkgDir, entry.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		sum := sha256.Sum256(raw)
		actual[entry.Name()] = hex.EncodeToString(sum[:])
	}
	if len(actual) != parsed.Count || len(parsed.Packages) != parsed.Count {
		t.Fatalf("lock count mismatch: actual=%d lock.count=%d lock.packages=%d", len(actual), parsed.Count, len(parsed.Packages))
	}
	for _, pkg := range parsed.Packages {
		got, ok := actual[pkg.Name]
		if !ok {
			t.Errorf("lock.json 记录了不存在的插件包 %s", pkg.Name)
			continue
		}
		if !strings.EqualFold(got, pkg.SHA256) {
			t.Errorf("插件包 %s SHA256 与 lock.json 不一致：got=%s want=%s", pkg.Name, got, pkg.SHA256)
		}
	}
}
