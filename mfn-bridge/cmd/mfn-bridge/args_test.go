package main

import (
	"bytes"
	"flag"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseCommandArgsMixedPositionalAndFlags(t *testing.T) {
	fs := flag.NewFlagSet("canvas node update", flag.ContinueOnError)
	title := fs.String("title", "", "")
	x := fs.Float64("x", 0, "")
	rev := fs.Int64("rev", 0, "")

	if err := parseCommandArgs(fs, []string{"cv_1", "node_2", "--title", "商品卡", "--x", "-120.5", "--rev", "3"}, 2); err != nil {
		t.Fatalf("parseCommandArgs failed: %v", err)
	}
	if fs.Arg(0) != "cv_1" || fs.Arg(1) != "node_2" || *title != "商品卡" || *x != -120.5 || *rev != 3 {
		t.Fatalf("unexpected parsed result: args=%v title=%s x=%v rev=%d", fs.Args(), *title, *x, *rev)
	}
	if err := parseCommandArgs(fs, []string{"--rev", "-1"}, 2); err == nil {
		t.Fatal("negative --rev must be rejected")
	}
}

func TestResolveModelDisplayNameFallbackOrder(t *testing.T) {
	if got := resolveModelDisplayName(map[string]any{"displayName": "即梦 3.0", "modelKey": "jimeng-3.0", "name": "legacy"}); got != "即梦 3.0" {
		t.Fatalf("expected displayName priority, got %q", got)
	}
	if got := resolveModelDisplayName(map[string]any{"displayName": "", "modelKey": "jimeng-3.0", "name": "legacy"}); got != "jimeng-3.0" {
		t.Fatalf("expected modelKey fallback, got %q", got)
	}
	if got := resolveModelDisplayName(map[string]any{"name": "legacy-only"}); got != "legacy-only" {
		t.Fatalf("expected name fallback, got %q", got)
	}
}

func TestArchitectureFourLayerDAGAndMax650LinesGuard(t *testing.T) {
	root := filepath.Clean("../..")
	const modulePrefix = "mfncanvas/bridge/"

	layerOf := func(relPkg string) int {
		switch {
		case relPkg == "internal/protocol" || relPkg == "internal/identity" || relPkg == "internal/ledger" || relPkg == "internal/procgroup":
			return 1
		case relPkg == "internal/adapters" || relPkg == "internal/artifacts" ||
			relPkg == "internal/gate" || relPkg == "internal/cloudapi" ||
			relPkg == "internal/transport" || relPkg == "internal/skillinstall" ||
			relPkg == "internal/updater" ||
			strings.HasPrefix(relPkg, "internal/runners/"):
			return 2
		case relPkg == "internal/daemon" || relPkg == "internal/ipc" ||
			relPkg == "internal/localmcp" || relPkg == "internal/comfyworker":
			return 3
		case relPkg == "cmd/mfn-bridge":
			return 4
		default:
			t.Fatalf("unclassified package in mfn-bridge: %s", relPkg)
			return 0
		}
	}

	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasPrefix(d.Name(), "._") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		lines := bytes.Count(raw, []byte("\n")) + 1
		if len(raw) > 0 && raw[len(raw)-1] == '\n' {
			lines--
		}
		if lines >= 650 {
			t.Errorf("file %s has %d lines (must be strictly < 650)", path, lines)
		}

		relDir, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		fromPkg := filepath.ToSlash(relDir)
		if fromPkg == "internal/gate" && lines >= 500 {
			t.Errorf("gate file %s has %d lines (must be strictly < 500)", path, lines)
		}
		fromLayer := layerOf(fromPkg)

		astFile, err := parser.ParseFile(fset, path, raw, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range astFile.Imports {
			impPath := strings.Trim(imp.Path.Value, `"`)
			if !strings.HasPrefix(impPath, modulePrefix) {
				continue
			}
			toPkg := strings.TrimPrefix(impPath, modulePrefix)
			toLayer := layerOf(toPkg)
			if toLayer > fromLayer {
				t.Errorf("layer violation: %s (L%d) imports %s (L%d)", fromPkg, fromLayer, toPkg, toLayer)
			}
			// 铁律：同层 runners 之间严禁互相导入
			if strings.HasPrefix(fromPkg, "internal/runners/") && strings.HasPrefix(toPkg, "internal/runners/") && fromPkg != toPkg {
				t.Errorf("runner isolation violation: %s must not import sibling runner %s", fromPkg, toPkg)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
