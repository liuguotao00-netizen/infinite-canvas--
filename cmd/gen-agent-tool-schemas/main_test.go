package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenAgentToolSchemasHelpFlagDoesNotWriteFile(t *testing.T) {
	dir := t.TempDir()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	for _, args := range [][]string{{"--help"}, {"-h"}} {
		var stdout, stderr bytes.Buffer
		if err := run(args, &stdout, &stderr); err != nil {
			t.Fatalf("args %v expected nil error, got %v", args, err)
		}
		for _, wantFlag := range []string{"-out", "-core-out", "-skills-dir"} {
			if !strings.Contains(stderr.String(), wantFlag) {
				t.Fatalf("args %v expected usage output containing %s, got %q", args, wantFlag, stderr.String())
			}
		}
		if _, statErr := os.Stat(filepath.Join(dir, "--help")); !os.IsNotExist(statErr) {
			t.Fatalf("args %v must not create --help file", args)
		}
	}
}

func TestGenAgentToolSchemasWritesOutAndCoreFromSubdir(t *testing.T) {
	// 测试进程默认工作目录位于 cmd/gen-agent-tool-schemas（非仓库根），验证能自动定位项目根并同步写出 schemas 与 skills/core.ts。
	outDir := t.TempDir()
	out := filepath.Join(outDir, "schemas.generated.ts")
	var stdout, stderr bytes.Buffer
	if err := run([]string{"-out=" + out}, &stdout, &stderr); err != nil {
		t.Fatalf("run failed: %v (stderr=%s)", err, stderr.String())
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read generated file: %v", err)
	}
	if !strings.Contains(string(raw), "CANVAS_AGENT_GENERATED_TOOL_SCHEMAS") {
		t.Fatalf("generated content missing export")
	}
	corePath := filepath.Join(outDir, "skills", "core.ts")
	coreRaw, err := os.ReadFile(corePath)
	if err != nil {
		t.Fatalf("expected skills/core.ts to be generated alongside custom -out: %v", err)
	}
	if !strings.Contains(string(coreRaw), "export const CORE_SKILL =") {
		t.Fatalf("generated core.ts missing CORE_SKILL export")
	}
}

func TestGenAgentToolSchemasRejectsOutFlagAndPositionalConflict(t *testing.T) {
	dir := t.TempDir()
	flagOut := filepath.Join(dir, "from-flag.ts")
	posOut := filepath.Join(dir, "from-pos.ts")

	var stdout, stderr bytes.Buffer
	err := run([]string{"-out=" + flagOut, posOut}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "参数冲突") {
		t.Fatalf("expected conflict error when both -out and positional arg provided, got: %v", err)
	}
	for _, p := range []string{flagOut, posOut} {
		if _, statErr := os.Stat(p); !os.IsNotExist(statErr) {
			t.Fatalf("conflict error must not write output file %s", p)
		}
	}
}

func TestGenAgentToolSchemasPositionalArgStillSupported(t *testing.T) {
	dir := t.TempDir()
	posOut := filepath.Join(dir, "positional.generated.ts")
	var stdout, stderr bytes.Buffer
	if err := run([]string{posOut}, &stdout, &stderr); err != nil {
		t.Fatalf("positional output path failed: %v", err)
	}
	if _, err := os.Stat(posOut); err != nil {
		t.Fatalf("expected positional output file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "skills", "core.ts")); err != nil {
		t.Fatalf("expected sibling skills/core.ts for positional arg: %v", err)
	}
}

func TestGenAgentToolSchemasExplicitCoreOutAndSkillsDirOutsideRepo(t *testing.T) {
	dir := t.TempDir()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	skillsDir := filepath.Join(dir, "custom-skills")
	if err := os.MkdirAll(skillsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillsDir, "core.md"), []byte("公共内容\n\n## 14. 长期记忆与偏好\n服务端私密内容"), 0o644); err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(dir, "dist", "tools.ts")
	coreOut := filepath.Join(dir, "dist", "custom-core.ts")

	var stdout, stderr bytes.Buffer
	if err := run([]string{"-out=" + outPath, "-core-out=" + coreOut, "-skills-dir=" + skillsDir}, &stdout, &stderr); err != nil {
		t.Fatalf("run outside repo with explicit flags failed: %v", err)
	}
	coreRaw, err := os.ReadFile(coreOut)
	if err != nil {
		t.Fatalf("read custom core.ts failed: %v", err)
	}
	if !strings.Contains(string(coreRaw), `export const CORE_SKILL = "公共内容";`) {
		t.Fatalf("unexpected core.ts content: %s", string(coreRaw))
	}
	if strings.Contains(string(coreRaw), "服务端私密内容") {
		t.Fatalf("server-only skill section leaked into core.ts")
	}

	// 缺少分界标题时必须报错且不写入不完整产物。
	badSkillsDir := filepath.Join(dir, "bad-skills")
	if err := os.MkdirAll(badSkillsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badSkillsDir, "core.md"), []byte("无分界内容"), 0o644); err != nil {
		t.Fatal(err)
	}
	badOut := filepath.Join(dir, "bad-dist", "tools.ts")
	if err := run([]string{"-out=" + badOut, "-skills-dir=" + badSkillsDir}, &stdout, &stderr); err == nil {
		t.Fatal("expected error when core.md misses split marker")
	}
	if _, statErr := os.Stat(badOut); !os.IsNotExist(statErr) {
		t.Fatal("failed run must not leave partial output file")
	}
}
