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
		if !strings.Contains(stderr.String(), "-out") {
			t.Fatalf("args %v expected usage output containing -out, got %q", args, stderr.String())
		}
		if _, statErr := os.Stat(filepath.Join(dir, "--help")); !os.IsNotExist(statErr) {
			t.Fatalf("args %v must not create --help file", args)
		}
	}
}

func TestGenAgentToolSchemasWritesOutFromSubdir(t *testing.T) {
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
	if !strings.Contains(string(raw), "CANVAS_AGENT_GENERATED_TOOL_SCHEMAS") || !strings.Contains(string(raw), "bridge_submit_job") {
		t.Fatalf("generated content missing expected exports")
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
}
