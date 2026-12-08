package service

import (
	"reflect"
	"testing"

	"mfncanvas/model"
)

func TestFilterAdminOpenCatalogRowsByChannelAndKeyword(t *testing.T) {
	rows := []model.AdminOpenCatalogItem{
		{Key: "gpt-4o", Label: "gpt-4o", Source: "主渠道、备用", ChannelIDs: []string{"ch-1", "ch-2"}, Enabled: true},
		{Key: "claude-3", Label: "claude-3", Source: "主渠道", ChannelIDs: []string{"ch-1"}, Enabled: false},
	}

	filtered := filterAdminOpenCatalogRows(rows, "ch-2", "gpt")
	if len(filtered) != 1 || filtered[0].Key != "gpt-4o" {
		t.Fatalf("channel + keyword filter = %#v, want only gpt-4o", filtered)
	}

	filtered = filterAdminOpenCatalogRows(rows, "", "备用")
	if len(filtered) != 1 || filtered[0].Key != "gpt-4o" {
		t.Fatalf("keyword on source = %#v, want gpt-4o", filtered)
	}
}

func TestBuildAdminOpenWorkflowRowsUsesBillingName(t *testing.T) {
	rows := buildAdminOpenWorkflowRows([]model.ModelChannel{
		{
			ID: "wf-channel", Protocol: "runninghub", Name: "RH", Enabled: true,
			Workflows: []model.WorkflowEntry{
				{Provider: "runninghub", Kind: "image", WorkflowID: "abc", Title: "绘图", Enabled: true},
			},
		},
	}, []string{"workflow:system:wf-channel:image:abc"})

	if len(rows) != 1 {
		t.Fatalf("rows = %#v, want 1 workflow row", rows)
	}
	wantKey := "workflow:system:wf-channel:image:abc"
	if rows[0].Key != wantKey {
		t.Fatalf("key = %q, want %q", rows[0].Key, wantKey)
	}
	if !rows[0].Enabled {
		t.Fatal("expected workflow to be marked enabled")
	}
}

func TestPaginateAdminOpenCatalogRows(t *testing.T) {
	rows := []model.AdminOpenCatalogItem{{Key: "a"}, {Key: "b"}, {Key: "c"}}
	query := model.Query{Page: 2, PageSize: 1}
	query.Normalize()
	got, total := paginateAdminOpenCatalogRows(rows, query)
	want := []model.AdminOpenCatalogItem{{Key: "b"}}
	if total != 3 || !reflect.DeepEqual(got, want) {
		t.Fatalf("paginate = (%#v, %d), want (%#v, 3)", got, total, want)
	}
}