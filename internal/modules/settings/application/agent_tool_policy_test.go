package application

import (
	"errors"
	"sync"
	"testing"

	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/kernel"
)

func TestAgentToolPolicyDefaultsRevisionAndAudit(t *testing.T) {
	svc, db := newTestSettingsService(t, Deps{})
	policy, err := svc.AgentToolPolicy()
	if err != nil {
		t.Fatal(err)
	}
	if policy.Revision != 1 || len(policy.DisabledTools) != 0 || policy.DisabledTools == nil {
		t.Fatalf("unexpected default policy: %+v", policy)
	}

	saved, err := svc.SaveAgentToolPolicy("admin-1", policy.Revision, []string{" get_node ", "generate_image", "get_node", ""})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Revision != 2 {
		t.Fatalf("revision should increment to 2: %+v", saved)
	}
	if len(saved.DisabledTools) != 2 || saved.DisabledTools[0] != "generate_image" || saved.DisabledTools[1] != "get_node" {
		t.Fatalf("disabled tools should be normalized: %+v", saved.DisabledTools)
	}
	read, err := svc.AgentToolPolicy()
	if err != nil || read.Revision != 2 || len(read.DisabledTools) != 2 {
		t.Fatalf("read policy mismatch: %+v err=%v", read, err)
	}

	var events []audit.AdminAuditEvent
	if err := db.Where("action = ?", "agent_tool_policy.update").Find(&events).Error; err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].ActorUserID != "admin-1" || events[0].TargetID != "agent_tool_policy" {
		t.Fatalf("audit event missing or wrong: %+v", events)
	}
	if !containsAuditText(events[0].MetadataJSON, `"revision":2`) || !containsAuditText(events[0].MetadataJSON, `"before"`) || !containsAuditText(events[0].MetadataJSON, `"after"`) {
		t.Fatalf("audit metadata should contain before/after/revision: %s", events[0].MetadataJSON)
	}

	// 过期版本返回 409，不改数据也不追加审计。
	_, err = svc.SaveAgentToolPolicy("admin-2", 1, []string{"get_node"})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != 409 {
		t.Fatalf("expected 409 conflict, got %v", err)
	}
	read, _ = svc.AgentToolPolicy()
	if read.Revision != 2 || len(read.DisabledTools) != 2 {
		t.Fatalf("conflict must not overwrite policy: %+v", read)
	}
	var count int64
	_ = db.Model(&audit.AdminAuditEvent{}).Where("action = ?", "agent_tool_policy.update").Count(&count).Error
	if count != 1 {
		t.Fatalf("conflict must not append audit, count=%d", count)
	}
}

func TestAgentToolPolicyConcurrentSameRevisionOnlyOneSucceeds(t *testing.T) {
	svc, _ := newTestSettingsService(t, Deps{})
	results := make([]error, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for index, disabled := range [][]string{{"get_node"}, {"generate_video"}} {
		wg.Add(1)
		go func(index int, disabled []string) {
			defer wg.Done()
			<-start
			_, results[index] = svc.SaveAgentToolPolicy("admin-1", 1, disabled)
		}(index, disabled)
	}
	close(start)
	wg.Wait()
	successes, conflicts := 0, 0
	for _, err := range results {
		if err == nil {
			successes++
			continue
		}
		var appErr *kernel.AppError
		if errors.As(err, &appErr) && appErr.Status == 409 {
			conflicts++
			continue
		}
		t.Fatalf("unexpected concurrent save error: %v", err)
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("expected 1 success + 1 conflict, got success=%d conflict=%d errs=%v", successes, conflicts, results)
	}
}

func TestAgentToolPolicySaveAndAuditAtomicRollback(t *testing.T) {
	svc, db := newTestSettingsService(t, Deps{})
	if err := db.Migrator().DropTable(&audit.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveAgentToolPolicy("admin-1", 1, []string{"get_node"}); err == nil {
		t.Fatal("save should fail when audit append fails")
	}
	policy, err := svc.AgentToolPolicy()
	if err != nil {
		t.Fatal(err)
	}
	if policy.Revision != 1 || len(policy.DisabledTools) != 0 {
		t.Fatalf("policy write should roll back with audit failure: %+v", policy)
	}
}

// TestAgentToolPolicyRejectsEmptyActorID 验证空或空白 actorID 会被显式拒绝，禁止静默跳过审计写入。
func TestAgentToolPolicyRejectsEmptyActorID(t *testing.T) {
	svc, db := newTestSettingsService(t, Deps{})
	for _, actorID := range []string{"", "   "} {
		_, err := svc.SaveAgentToolPolicy(actorID, 1, []string{"get_node"})
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != 403 {
			t.Fatalf("empty actorID %q must return 403 AppError, got %v", actorID, err)
		}
	}
	policy, err := svc.AgentToolPolicy()
	if err != nil || policy.Revision != 1 || len(policy.DisabledTools) != 0 {
		t.Fatalf("rejected empty actorID must not modify policy: %+v err=%v", policy, err)
	}
	var count int64
	if err := db.Model(&audit.AdminAuditEvent{}).Where("action = ?", "agent_tool_policy.update").Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("rejected empty actorID must not append audit: count=%d err=%v", count, err)
	}
}

func containsAuditText(value, needle string) bool {
	for i := 0; i+len(needle) <= len(value); i++ {
		if value[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}
