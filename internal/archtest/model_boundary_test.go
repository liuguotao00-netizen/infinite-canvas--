package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestNoCrossModuleModelImport 强制执行 Clean Modular Monolith 持久化模型边界：
//   - 全仓生产代码（含 bootstrap/transport/cmd/platform/shared 及各业务模块）严禁跨模块导入其他模块的 model 包；
//   - 业务模块测试代码同样禁止跨模块导入其他模块的 model 包；
//   - 仅允许模块自身子包（internal/modules/<M>/...）导入 internal/modules/<M>/model，
//     以及 internal/archtest（收集全仓表模型做物理 schema 校验）和 internal/bootstrap/*_test.go（跨模块集成测试夹具）。
func TestNoCrossModuleModelImport(t *testing.T) {
	root := repoRootForTest(t)
	fset := token.NewFileSet()
	var violations []violation

	for _, base := range []string{"internal", "cmd"} {
		dir := filepath.Join(root, base)
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil || entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasPrefix(entry.Name(), "._") {
				return walkErr
			}
			rel, _ := filepath.Rel(root, path)
			rel = filepath.ToSlash(rel)
			isTest := strings.HasSuffix(entry.Name(), "_test.go")
			// 仅放行 archtest 与 bootstrap 集成测试夹具。
			if strings.HasPrefix(rel, "internal/archtest/") || (strings.HasPrefix(rel, "internal/bootstrap/") && isTest) {
				return nil
			}
			callerModule := ""
			if rest, ok := strings.CutPrefix(rel, "internal/modules/"); ok {
				if idx := strings.IndexByte(rest, '/'); idx > 0 {
					callerModule = rest[:idx]
				}
			}
			file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("parse %s: %v", rel, err)
			}
			for _, imp := range file.Imports {
				dep, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					continue
				}
				rest, ok := strings.CutPrefix(dep, "mfncanvas/internal/modules/")
				if !ok {
					continue
				}
				parts := strings.Split(rest, "/")
				if len(parts) < 2 || parts[1] != "model" {
					continue
				}
				targetModule := parts[0]
				if callerModule != targetModule {
					violations = append(violations, violation{
						Kind: "cross-module-model-import",
						From: rel,
						To:   dep,
					})
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", base, err)
		}
	}
	assertNoViolations(t, "cross-module-model-import", "禁止跨模块导入持久化 model 包；请通过模块 dto 或公开应用/服务接口通信", violations)
}

// TestNoGormTagInDTO 强制保障全部 internal/modules/*/dto/*.go 为纯契约包：
// 禁止结构体字段携带 gorm: 标签、禁止导入 gorm.io/*、禁止声明 TableName() 持久化表映射方法。
func TestNoGormTagInDTO(t *testing.T) {
	root := repoRootForTest(t)
	modulesDir := filepath.Join(root, "internal", "modules")
	entries, err := os.ReadDir(modulesDir)
	if err != nil {
		t.Fatalf("read modules dir: %v", err)
	}
	fset := token.NewFileSet()
	var violations []violation

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dtoDir := filepath.Join(modulesDir, entry.Name(), "dto")
		if _, err := os.Stat(dtoDir); os.IsNotExist(err) {
			continue
		}
		walkErr := filepath.WalkDir(dtoDir, func(fullPath string, f os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".go") || strings.HasPrefix(f.Name(), "._") || strings.HasSuffix(f.Name(), "_test.go") {
				return nil
			}
			rel, _ := filepath.Rel(root, fullPath)
			rel = filepath.ToSlash(rel)
			parsed, err := parser.ParseFile(fset, fullPath, nil, 0)
			if err != nil {
				t.Fatalf("parse %s: %v", rel, err)
			}
			for _, imp := range parsed.Imports {
				dep, err := strconv.Unquote(imp.Path.Value)
				if err == nil && strings.HasPrefix(dep, "gorm.io/") {
					violations = append(violations, violation{
						Kind: "dto-gorm-dependency",
						From: rel,
						To:   dep,
					})
				}
			}
			for _, decl := range parsed.Decls {
				if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv != nil && fn.Name != nil && fn.Name.Name == "TableName" {
					violations = append(violations, violation{
						Kind: "dto-tablename-method",
						From: rel,
						To:   fn.Name.Name,
					})
				}
			}
			ast.Inspect(parsed, func(n ast.Node) bool {
				field, ok := n.(*ast.Field)
				if !ok || field.Tag == nil {
					return true
				}
				tag, err := strconv.Unquote(field.Tag.Value)
				if err != nil {
					return true
				}
				if strings.Contains(tag, "gorm:") {
					fieldName := "<embedded>"
					if len(field.Names) > 0 {
						fieldName = field.Names[0].Name
					}
					violations = append(violations, violation{
						Kind: "dto-gorm-tag",
						From: rel + "->" + fieldName,
						To:   tag,
					})
				}
				return true
			})
			return nil
		})
		if walkErr != nil {
			t.Fatalf("walk %s: %v", dtoDir, walkErr)
		}
	}
	assertNoViolations(t, "dto-gorm-contamination", "dto 包严禁包含 gorm: 标签、gorm.io/* 依赖或 TableName() 方法，持久化实体必须定义在模块 model/ 包", violations)
}
