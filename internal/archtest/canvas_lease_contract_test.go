package archtest

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	"mfncanvas/internal/platform/kernel"
)

// TestCanvasLeaseTerminalContract 固化节点级租约终态：
// 唯一维度 ownerKey+canvasId+nodeId，不再有 field 维度列/DTO/冲突函数，列表不暴露持有者凭证。
func TestCanvasLeaseTerminalContract(t *testing.T) {
	proofKeys := structJSONKeys(reflect.TypeOf(canvasmodel.CanvasEditProof{}))
	assertKeySets(t, "CanvasEditProof", proofKeys, []string{"nodeId", "sessionId", "token"})
	assertKeySets(t, "CanvasEditLeaseRequest", structJSONKeys(reflect.TypeOf(canvassvc.CanvasEditLeaseRequest{})), []string{"nodeId", "sessionId", "token", "action"})
	assertKeySets(t, "CanvasEditLeaseView", structJSONKeys(reflect.TypeOf(canvassvc.CanvasEditLeaseView{})), []string{"nodeId", "sessionId", "expiresAt"})
	assertKeySets(t, "CanvasAgentActivityView", structJSONKeys(reflect.TypeOf(canvassvc.CanvasAgentActivityView{})), []string{"runId", "status", "cleanupPending"})
	leaseKeys := structJSONKeys(reflect.TypeOf(canvasmodel.CanvasEditLease{}))
	assertKeySets(t, "CanvasEditLease", leaseKeys, []string{"nodeId", "sessionId", "expiresAt"})
	statusKeys := structJSONKeys(reflect.TypeOf(canvassvc.CanvasSyncStatusView{}))
	assertKeySets(t, "CanvasSyncStatusView", statusKeys, []string{"revision", "exists", "serverTime", "leases", "agent"})

	assertNoFieldDimension := func(label string, model any) {
		t.Helper()
		typ := reflect.TypeOf(model)
		for i := 0; i < typ.NumField(); i++ {
			field := typ.Field(i)
			if field.Name == "Field" {
				t.Errorf("%s 仍包含已删除的字段维度成员", label)
			}
			tag := field.Tag.Get("json") + " " + field.Tag.Get("gorm")
			if strings.Contains(tag, `json:"field`) || strings.Contains(tag, "column:field") {
				t.Errorf("%s 仍包含 field JSON/列维度: %s", label, tag)
			}
		}
	}
	assertNoFieldDimension("canvas model CanvasEditLease", canvasmodel.CanvasEditLease{})
	assertNoFieldDimension("canvas model CanvasEditProof", canvasmodel.CanvasEditProof{})

	root := repoRootForTest(t)
	forbidden := []string{"NormalizeCanvasLeaseField", "CanvasLeaseFieldsConflict", "canvasLeaseFieldChanged", "canvasLeaseChangedFields"}
	offenders := []string{}
	walkErr := filepath.WalkDir(filepath.Join(root, "internal", "modules", "canvas"), func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasPrefix(entry.Name(), "._") {
			return nil
		}
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		text := string(raw)
		for _, token := range forbidden {
			if strings.Contains(text, token) {
				rel, _ := filepath.Rel(root, path)
				offenders = append(offenders, filepath.ToSlash(rel)+" -> "+token)
			}
		}
		return nil
	})
	if walkErr != nil {
		t.Fatal(walkErr)
	}
	if len(offenders) > 0 {
		t.Fatalf("仍残留旧字段级租约函数/测试: %v", offenders)
	}
	if got := kernel.StatusForReason(kernel.ReasonAssetInUse); got != 409 {
		t.Fatalf("asset_in_use status=%d want 409", got)
	}
	if got := kernel.StatusForReason(kernel.ReasonCanvasAgentBusy); got != 409 {
		t.Fatalf("canvas_agent_busy status=%d want 409", got)
	}
}
