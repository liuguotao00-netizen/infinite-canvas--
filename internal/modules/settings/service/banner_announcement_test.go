package service

import (
	"testing"

	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/kernel"
)

func TestBannerLifecycle(t *testing.T) {
	svc := New(database.OpenTestDB(t))
	req := CreateBannerAnnouncementRequest{Title: "站点更新", Status: "active", NoticeType: "notice"}
	banner, err := svc.CreateBannerAnnouncement("admin-1", req)
	if err != nil {
		t.Fatal(err)
	}
	active, err := svc.ActiveBannerAnnouncements()
	if err != nil || len(active) != 1 || active[0].ID != banner.ID || active[0].CreatedBy != "admin-1" {
		t.Fatalf("公开通知: %+v, %v", active, err)
	}
	req.Status = "disabled"
	if _, err := svc.UpdateBannerAnnouncement(banner.ID, req); err != nil {
		t.Fatal(err)
	}
	if active, err := svc.ActiveBannerAnnouncements(); err != nil || active == nil || len(active) != 0 {
		t.Fatalf("停用后应返回空数组: %+v, %v", active, err)
	}
	page, err := svc.AdminBannerAnnouncementPage(kernel.Query{Status: "disabled", Keyword: "更新"})
	if err != nil || page.Total != 1 || len(page.Banners) != 1 || page.Banners[0].CreatedBy != "admin-1" {
		t.Fatalf("后台筛选: %+v, %v", page, err)
	}
	if err := svc.DeleteBannerAnnouncement(banner.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteBannerAnnouncement(banner.ID); err == nil || err.Error() != "常驻通知不存在" {
		t.Fatalf("重复删除: %v", err)
	}
}
