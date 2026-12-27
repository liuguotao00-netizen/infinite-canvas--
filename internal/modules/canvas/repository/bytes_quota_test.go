package repository

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
)

func TestByteQuotaSumsUseOctetLengthForMultibyteUTF8(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)

	projectData := `{"title":"中文画布数据测试"}`
	if err := db.Create(&canvasmodel.CanvasProject{
		OwnerKey: "u-utf8", ID: "c-utf8", Revision: 1,
		ProjectData: projectData, CreatedAt: nowStr, UpdatedAt: nowStr,
	}).Error; err != nil {
		t.Fatalf("seed canvas project: %v", err)
	}

	projectBytes, err := store.SumCanvasProjectDataBytes("u-utf8")
	if err != nil {
		t.Fatalf("SumCanvasProjectDataBytes failed: %v", err)
	}
	if projectBytes != int64(len(projectData)) {
		t.Fatalf("SumCanvasProjectDataBytes = %d, want UTF-8 byte len %d (rune len %d)", projectBytes, len(projectData), len([]rune(projectData)))
	}

	mediaJSON := `{"label":"主图中文"}`
	candidatesJSON := `[{"name":"候选一"}]`
	generationJSON := `{"prompt":"生图提示词"}`
	inputJSON := `{"text":"输入快照"}`
	receiptJSON := `{"note":"回执"}`
	if err := db.Create(&canvasmodel.CanvasMediaVersion{
		ID: "v-utf8", OwnerKey: "u-utf8", CanvasID: "c-utf8", NodeID: "n1",
		VersionNumber: 1, Source: "generation", DedupKey: "dk-1", MediaFingerprint: "fp-1",
		MediaJSON: mediaJSON, CandidatesJSON: candidatesJSON, GenerationJSON: generationJSON,
		InputSnapshotJSON: inputJSON, ReceiptJSON: receiptJSON, CreatedAt: now,
	}).Error; err != nil {
		t.Fatalf("seed canvas media version: %v", err)
	}

	wantVersionBytes := int64(len(mediaJSON) + len(candidatesJSON) + len(generationJSON) + len(inputJSON) + len(receiptJSON))
	gotVersionBytes, err := store.SumCanvasMediaVersionBytesTx(db, "u-utf8")
	if err != nil {
		t.Fatalf("SumCanvasMediaVersionBytesTx failed: %v", err)
	}
	if gotVersionBytes != wantVersionBytes {
		t.Fatalf("SumCanvasMediaVersionBytesTx = %d, want UTF-8 byte len %d", gotVersionBytes, wantVersionBytes)
	}
}
