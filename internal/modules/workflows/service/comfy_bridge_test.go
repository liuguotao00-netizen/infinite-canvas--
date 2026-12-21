package service

import (
	"strings"
	"testing"
	"time"

	"mfncanvas/internal/platform/database"
)

func TestComfyBridgeRegistrationHeartbeatAndCredentials(t *testing.T) {
	db := database.OpenTestDB(t)

	registration, err := RegisterComfyBridge(db, "personal", "owner-1", "本机 Comfy")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if len(registration.Token) != 64 || registration.Bridge.ID == "" || !registration.Bridge.Enabled {
		t.Fatalf("registration = %#v", registration)
	}
	bridge, err := AuthenticateComfyBridge(db, registration.Token)
	if err != nil || bridge.ID != registration.Bridge.ID || bridge.OwnerID != "owner-1" {
		t.Fatalf("authenticate valid token bridge=%#v err=%v", bridge, err)
	}
	for _, bad := range []string{"", "short", strings.Repeat("z", 64), strings.Repeat("0", 64)} {
		if _, err := AuthenticateComfyBridge(db, bad); err == nil {
			t.Fatalf("token %q must be rejected", bad)
		}
	}

	if err := HeartbeatComfyBridge(db, bridge.ID, map[string]any{"workflows": []string{"img2img"}}); err != nil {
		t.Fatalf("heartbeat: %v", err)
	}
	listed, err := ListComfyBridges(db, "personal", "owner-1")
	if err != nil || len(listed) != 1 {
		t.Fatalf("list=%#v err=%v", listed, err)
	}
	if !listed[0].Online || listed[0].Capabilities["workflows"] == nil {
		t.Fatalf("bridge after heartbeat = %#v", listed[0])
	}
	// 其他所有者不可见，未注册/禁用 token 不可认证。
	if other, err := ListComfyBridges(db, "personal", "owner-2"); err != nil || len(other) != 0 {
		t.Fatalf("other owner list=%#v err=%v", other, err)
	}
	if err := db.Exec("UPDATE comfy_bridges SET enabled = ? WHERE id = ?", false, bridge.ID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := AuthenticateComfyBridge(db, registration.Token); err == nil {
		t.Fatal("disabled bridge token must be rejected")
	}
	_ = time.Now()
}
