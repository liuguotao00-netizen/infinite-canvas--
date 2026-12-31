package rag

import (
	"context"
	"strings"
	"testing"

	"mfncanvas/bridge/internal/adapters"
)

func TestLocalFolderIngestAndChineseBigramSearch(t *testing.T) {
	dir := t.TempDir()
	cfg := adapters.RAGConfig{Folders: []string{dir}}
	if _, err := Ingest(cfg, IngestArgs{
		Title:   "商品规格卡",
		Content: "极简钛合金保温杯，容量480ml，支持24小时长效锁温，配备茶水分离滤网。",
	}); err != nil {
		t.Fatal(err)
	}
	res, err := Search(context.Background(), cfg, SearchArgs{Query: "钛合金 茶水分离", TopK: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Hits) == 0 || !strings.Contains(res.Hits[0].Snippet, "茶水分离滤网") {
		t.Fatalf("expected hit containing 茶水分离滤网, got %#v", res)
	}
	if strings.Contains(res.Hits[0].Source, dir) {
		t.Fatalf("source leaked absolute local path: %s", res.Hits[0].Source)
	}
	// 验证已取消的 ctx 能立即中止 WalkDir 检索
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Search(cctx, cfg, SearchArgs{Query: "钛合金", TopK: 5}); err == nil {
		t.Fatal("expected canceled context to abort rag.Search")
	}
}
