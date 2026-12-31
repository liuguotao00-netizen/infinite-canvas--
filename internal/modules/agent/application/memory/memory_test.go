package memory

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
)

type memStore struct {
	mu               sync.Mutex
	docs             map[string]*agentmodel.AgentMemoryDocument
	revisions        map[string]*agentmodel.AgentMemoryRevision
	profiles         map[string]*agentmodel.AgentProfile
	canvasSettings   map[string]*agentmodel.AgentCanvasMemorySettings
	candidates       map[string]*agentmodel.AgentMemoryCandidate
	runs             []agentdto.AgentRun
	txCount          int
	forUpdateCount   int
	createProfileErr error
}

func newMemStore() *memStore {
	return &memStore{
		docs:           map[string]*agentmodel.AgentMemoryDocument{},
		revisions:      map[string]*agentmodel.AgentMemoryRevision{},
		profiles:       map[string]*agentmodel.AgentProfile{},
		canvasSettings: map[string]*agentmodel.AgentCanvasMemorySettings{},
		candidates:     map[string]*agentmodel.AgentMemoryCandidate{},
	}
}

func profileKey(userID, scope, canvasID string) string {
	return strings.TrimSpace(userID) + "|" + strings.TrimSpace(scope) + "|" + strings.TrimSpace(canvasID)
}

func (m *memStore) Transaction(ctx context.Context, fn func(tx Store) error) error {
	m.mu.Lock()
	m.txCount++
	m.mu.Unlock()
	return fn(m)
}

func (m *memStore) EnsureMemoryDocument(_ context.Context, userID string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	userID = strings.TrimSpace(userID)
	if _, ok := m.docs[userID]; !ok {
		m.docs[userID] = &agentmodel.AgentMemoryDocument{
			UserID: userID, EntriesJSON: "[]", Revision: 1, Mode: agentdto.AgentMemoryModeAuto,
			Capacity: agentservice.MemoryDefaultCapacity, CreatedAt: now, UpdatedAt: now,
		}
	}
	return nil
}

func (m *memStore) GetMemoryDocument(_ context.Context, userID string) (*agentmodel.AgentMemoryDocument, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	doc, ok := m.docs[strings.TrimSpace(userID)]
	if !ok {
		return nil, false, nil
	}
	copied := *doc
	return &copied, true, nil
}

func (m *memStore) GetMemoryDocumentForUpdate(ctx context.Context, userID string) (*agentmodel.AgentMemoryDocument, bool, error) {
	m.mu.Lock()
	m.forUpdateCount++
	m.mu.Unlock()
	return m.GetMemoryDocument(ctx, userID)
}

func (m *memStore) SaveMemoryDocument(_ context.Context, doc *agentmodel.AgentMemoryDocument) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	copied := *doc
	m.docs[doc.UserID] = &copied
	return nil
}

func (m *memStore) UpdateMemoryDocumentMode(_ context.Context, userID, mode string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if doc, ok := m.docs[strings.TrimSpace(userID)]; ok {
		doc.Mode = mode
		doc.UpdatedAt = now
	}
	return nil
}

func (m *memStore) CreateMemoryRevision(_ context.Context, revision *agentmodel.AgentMemoryRevision) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	copied := *revision
	m.revisions[revision.ID] = &copied
	return nil
}

func (m *memStore) SaveMemoryRevision(_ context.Context, revision *agentmodel.AgentMemoryRevision) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	copied := *revision
	m.revisions[revision.ID] = &copied
	return nil
}

func (m *memStore) GetMemoryRevision(_ context.Context, userID, id string) (*agentmodel.AgentMemoryRevision, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rev, ok := m.revisions[strings.TrimSpace(id)]
	if !ok || rev.UserID != strings.TrimSpace(userID) {
		return nil, false, nil
	}
	copied := *rev
	return &copied, true, nil
}

func (m *memStore) FindMemoryRevisionByCall(_ context.Context, userID, runID, callID string) (*agentmodel.AgentMemoryRevision, bool, error) {
	if strings.TrimSpace(runID) == "" || strings.TrimSpace(callID) == "" {
		return nil, false, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var matched *agentmodel.AgentMemoryRevision
	for _, rev := range m.revisions {
		if rev.UserID == userID && rev.RunID == runID && rev.CallID == callID {
			if matched == nil || rev.CreatedAt.After(matched.CreatedAt) {
				copied := *rev
				matched = &copied
			}
		}
	}
	return matched, matched != nil, nil
}

func (m *memStore) ListMemoryRevisions(_ context.Context, userID, status string, limit int) ([]agentmodel.AgentMemoryRevision, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	out := make([]agentmodel.AgentMemoryRevision, 0)
	for _, rev := range m.revisions {
		if rev.UserID != strings.TrimSpace(userID) {
			continue
		}
		if strings.TrimSpace(status) != "" && rev.Status != strings.TrimSpace(status) {
			continue
		}
		out = append(out, *rev)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *memStore) CountPendingMemoryRevisions(_ context.Context, userID string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var count int64
	for _, rev := range m.revisions {
		if rev.UserID == strings.TrimSpace(userID) && rev.Status == agentdto.AgentMemoryRevisionPending {
			count++
		}
	}
	return count, nil
}

func (m *memStore) CountMemoryRevisionsForRun(_ context.Context, userID, runID string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var count int64
	for _, rev := range m.revisions {
		if rev.UserID == strings.TrimSpace(userID) && rev.RunID == strings.TrimSpace(runID) && rev.Actor == agentdto.AgentMemoryActorAgent {
			count++
		}
	}
	return count, nil
}

func (m *memStore) TrimMemoryRevisions(_ context.Context, userID string, keep int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if keep <= 0 {
		keep = 100
	}
	var list []*agentmodel.AgentMemoryRevision
	for _, rev := range m.revisions {
		if rev.UserID == strings.TrimSpace(userID) {
			list = append(list, rev)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if !list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].CreatedAt.After(list[j].CreatedAt)
		}
		return list[i].ID > list[j].ID
	})
	for i := keep; i < len(list); i++ {
		delete(m.revisions, list[i].ID)
	}
	return nil
}

func (m *memStore) GetProfile(_ context.Context, userID, scope, canvasID string) (*agentmodel.AgentProfile, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.profiles[profileKey(userID, scope, canvasID)]
	if !ok {
		return nil, false, nil
	}
	copied := *p
	return &copied, true, nil
}

func (m *memStore) GetProfileForUpdate(ctx context.Context, userID, scope, canvasID string) (*agentmodel.AgentProfile, bool, error) {
	return m.GetProfile(ctx, userID, scope, canvasID)
}

func (m *memStore) CreateProfile(_ context.Context, profile *agentmodel.AgentProfile) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.createProfileErr != nil {
		return m.createProfileErr
	}
	key := profileKey(profile.UserID, profile.Scope, profile.CanvasID)
	if _, exists := m.profiles[key]; exists {
		return ErrDuplicateKey
	}
	copied := *profile
	m.profiles[key] = &copied
	return nil
}

func (m *memStore) SaveProfile(_ context.Context, profile *agentmodel.AgentProfile) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	copied := *profile
	m.profiles[profileKey(profile.UserID, profile.Scope, profile.CanvasID)] = &copied
	return nil
}

func (m *memStore) ListProfiles(_ context.Context, userID string) ([]agentmodel.AgentProfile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]agentmodel.AgentProfile, 0)
	for _, p := range m.profiles {
		if p.UserID == strings.TrimSpace(userID) {
			out = append(out, *p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Scope != out[j].Scope {
			return out[i].Scope < out[j].Scope
		}
		return out[i].CanvasID < out[j].CanvasID
	})
	return out, nil
}

func canvasSettingsKey(userID, canvasID string) string {
	return strings.TrimSpace(userID) + "|" + strings.TrimSpace(canvasID)
}

func (m *memStore) GetCanvasMemorySettings(_ context.Context, userID, canvasID string) (*agentmodel.AgentCanvasMemorySettings, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.canvasSettings[canvasSettingsKey(userID, canvasID)]
	if !ok {
		return nil, false, nil
	}
	copied := *row
	return &copied, true, nil
}

func (m *memStore) GetCanvasMemorySettingsForUpdate(ctx context.Context, userID, canvasID string) (*agentmodel.AgentCanvasMemorySettings, bool, error) {
	return m.GetCanvasMemorySettings(ctx, userID, canvasID)
}

func (m *memStore) CreateCanvasMemorySettings(_ context.Context, row *agentmodel.AgentCanvasMemorySettings) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := canvasSettingsKey(row.UserID, row.CanvasID)
	if _, exists := m.canvasSettings[key]; exists {
		return ErrDuplicateKey
	}
	copied := *row
	m.canvasSettings[key] = &copied
	return nil
}

func (m *memStore) SaveCanvasMemorySettings(_ context.Context, row *agentmodel.AgentCanvasMemorySettings) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	copied := *row
	m.canvasSettings[canvasSettingsKey(row.UserID, row.CanvasID)] = &copied
	return nil
}

func (m *memStore) ListMemoryCandidates(_ context.Context, userID, canvasID, status string, limit int) ([]agentmodel.AgentMemoryCandidate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]agentmodel.AgentMemoryCandidate, 0)
	for _, row := range m.candidates {
		if row.UserID != strings.TrimSpace(userID) || row.CanvasID != strings.TrimSpace(canvasID) {
			continue
		}
		if strings.TrimSpace(status) != "" && row.Status != strings.TrimSpace(status) {
			continue
		}
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *memStore) ListMemoryCandidatesForUpdateByIDs(_ context.Context, userID, canvasID string, ids []string) ([]agentmodel.AgentMemoryCandidate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	wanted := make(map[string]bool, len(ids))
	for _, id := range ids {
		wanted[id] = true
	}
	out := make([]agentmodel.AgentMemoryCandidate, 0)
	for _, row := range m.candidates {
		if row.UserID == strings.TrimSpace(userID) && row.CanvasID == strings.TrimSpace(canvasID) &&
			row.Status == agentdto.MemoryCandidateStatusPending && wanted[row.ID] {
			out = append(out, *row)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (m *memStore) ListMemoryCandidateFingerprints(_ context.Context, userID, canvasID string, statuses []string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	allowed := make(map[string]bool, len(statuses))
	for _, st := range statuses {
		allowed[st] = true
	}
	out := make([]string, 0)
	for _, row := range m.candidates {
		if row.UserID == strings.TrimSpace(userID) && row.CanvasID == strings.TrimSpace(canvasID) && allowed[row.Status] {
			out = append(out, row.Fingerprint)
		}
	}
	return out, nil
}

func (m *memStore) CreateMemoryCandidates(_ context.Context, items []agentmodel.AgentMemoryCandidate) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, item := range items {
		copied := item
		m.candidates[item.ID] = &copied
	}
	return nil
}

func (m *memStore) UpdateMemoryCandidatesStatus(_ context.Context, userID, canvasID string, ids []string, status string, decidedAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	wanted := make(map[string]bool, len(ids))
	for _, id := range ids {
		wanted[id] = true
	}
	for _, row := range m.candidates {
		if row.UserID == strings.TrimSpace(userID) && row.CanvasID == strings.TrimSpace(canvasID) && wanted[row.ID] {
			row.Status = status
			t := decidedAt
			row.DecidedAt = &t
		}
	}
	return nil
}

func (m *memStore) TrimPendingMemoryCandidates(_ context.Context, userID, canvasID string, keep int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	pending := make([]*agentmodel.AgentMemoryCandidate, 0)
	for _, row := range m.candidates {
		if row.UserID == strings.TrimSpace(userID) && row.CanvasID == strings.TrimSpace(canvasID) && row.Status == agentdto.MemoryCandidateStatusPending {
			pending = append(pending, row)
		}
	}
	if len(pending) <= keep {
		return nil
	}
	sort.Slice(pending, func(i, j int) bool {
		if !pending[i].CreatedAt.Equal(pending[j].CreatedAt) {
			return pending[i].CreatedAt.After(pending[j].CreatedAt)
		}
		return pending[i].ID > pending[j].ID
	})
	for _, stale := range pending[keep:] {
		delete(m.candidates, stale.ID)
	}
	return nil
}

func (m *memStore) ListRecentCompletedRuns(_ context.Context, userID, excludeRunID string, limit int) ([]agentdto.AgentRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]agentdto.AgentRun, 0)
	for _, run := range m.runs {
		if run.UserID != strings.TrimSpace(userID) || run.Status != agentdto.RunStatusCompleted {
			continue
		}
		if strings.TrimSpace(excludeRunID) != "" && run.ID == strings.TrimSpace(excludeRunID) {
			continue
		}
		out = append(out, run)
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *memStore) ListMemoryDocuments(_ context.Context, userID string, page, pageSize int) ([]agentmodel.AgentMemoryDocument, int64, int, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 200 {
		pageSize = 200
	}
	all := make([]agentmodel.AgentMemoryDocument, 0)
	for _, doc := range m.docs {
		if trimmed := strings.TrimSpace(userID); trimmed != "" && doc.UserID != trimmed {
			continue
		}
		all = append(all, *doc)
	}
	sort.Slice(all, func(i, j int) bool {
		if !all[i].UpdatedAt.Equal(all[j].UpdatedAt) {
			return all[i].UpdatedAt.After(all[j].UpdatedAt)
		}
		return all[i].UserID < all[j].UserID
	})
	total := int64(len(all))
	start := (page - 1) * pageSize
	if start >= len(all) {
		return []agentmodel.AgentMemoryDocument{}, total, page, pageSize, nil
	}
	end := start + pageSize
	if end > len(all) {
		end = len(all)
	}
	return all[start:end], total, page, pageSize, nil
}

func (m *memStore) DeleteUserMemoryData(_ context.Context, userID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.docs, userID)
	for id, rev := range m.revisions {
		if rev.UserID == userID {
			delete(m.revisions, id)
		}
	}
	for k, p := range m.profiles {
		if p.UserID == userID {
			delete(m.profiles, k)
		}
	}
	return nil
}

type stubCanvasAccess struct {
	allowed map[string]bool
}

func (s stubCanvasAccess) CheckProjectAccess(_ context.Context, userID, projectID string) error {
	if s.allowed[userID+":"+projectID] {
		return nil
	}
	return errors.New("forbidden")
}

func newMemoryTestService(t *testing.T, access ...agentdto.CanvasAccessPort) (*Service, *memStore) {
	t.Helper()
	store := newMemStore()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(store, logger, observability.NewMetrics(), access...), store
}

func requireAppStatus(t *testing.T, err error, status int) {
	t.Helper()
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != status {
		t.Fatalf("expected status %d, got %v", status, err)
	}
}

func toolCtx(userID, runID, callID, mode string) agentdto.MemoryToolContext {
	return agentdto.MemoryToolContext{UserID: userID, RunID: runID, CallID: callID, MemoryMode: mode}
}

func TestPureReadsAreLockFree(t *testing.T) {
	svc, store := newMemoryTestService(t)
	ctx := context.Background()

	view, err := svc.Document(ctx, "u-readonly")
	if err != nil || view.Revision != 1 || view.Mode != "auto" || len(view.Entries) != 0 {
		t.Fatalf("Document failed: %+v err=%v", view, err)
	}
	if _, err := svc.Revisions(ctx, "u-readonly", "", 10); err != nil {
		t.Fatalf("Revisions failed: %v", err)
	}
	if _, err := svc.SearchMemory(ctx, toolCtx("u-readonly", "r1", "c1", "auto"), "电影", 3); err != nil {
		t.Fatalf("SearchMemory failed: %v", err)
	}
	if _, err := svc.BuildRunContext(ctx, "u-readonly", "p1", "记住我喜欢冷色", "r1"); err != nil {
		t.Fatalf("BuildRunContext failed: %v", err)
	}
	if store.txCount != 0 || store.forUpdateCount != 0 {
		t.Fatalf("pure reads must not acquire tx/FOR UPDATE: tx=%d forUpdate=%d", store.txCount, store.forUpdateCount)
	}
}

func TestMemoryDocumentAutoReviewOffAndRevisions(t *testing.T) {
	svc, _ := newMemoryTestService(t)
	ctx := context.Background()

	result, event, err := svc.UpdateMemory(ctx, toolCtx("u1", "run-1", "call-1", "auto"), agentdto.MemoryUpdateInput{
		Operations: []agentdto.MemoryUpdateOperation{
			{Action: "add", Section: "user", Text: "用户喜欢冷色调电影感"},
			{Action: "add", Section: "notes", Text: "出图默认使用 16:9"},
			{Action: "add", Section: "user", Text: "用户喜欢冷色调电影感"},
		},
		Reason: "整理偏好",
	})
	if err != nil || result["status"] != "applied" || event == nil || len(event.Changes) != 2 || result["duplicates"] != 1 {
		t.Fatalf("auto update failed: result=%+v event=%+v err=%v", result, event, err)
	}

	view, _ := svc.Document(ctx, "u1")
	if view.Revision != 2 || len(view.Entries) != 2 {
		t.Fatalf("doc after auto wrong: %+v", view)
	}

	// 同 run+callId 幂等 replay。
	replay, replayEvent, err := svc.UpdateMemory(ctx, toolCtx("u1", "run-1", "call-1", "auto"), agentdto.MemoryUpdateInput{
		Operations: []agentdto.MemoryUpdateOperation{{Action: "add", Section: "user", Text: "另一条不应写入"}},
	})
	if err != nil || replay["status"] != "applied" || replayEvent == nil || replayEvent.RevisionID != event.RevisionID {
		t.Fatalf("replay failed: %+v %+v %v", replay, replayEvent, err)
	}

	// review 模式 -> approve -> undo。
	if _, err := svc.UpdateMode(ctx, "u1", "review"); err != nil {
		t.Fatal(err)
	}
	_, pendingEvent, err := svc.UpdateMemory(ctx, toolCtx("u1", "run-2", "call-3", "review"), agentdto.MemoryUpdateInput{
		Operations: []agentdto.MemoryUpdateOperation{{Action: "add", Section: "notes", Text: "生成旁白时使用沉稳男声"}},
	})
	if err != nil || pendingEvent == nil || pendingEvent.Status != "pending_review" {
		t.Fatalf("review update failed: %+v %v", pendingEvent, err)
	}
	view, err = svc.Decide(ctx, "u1", pendingEvent.RevisionID, "approve")
	if err != nil || view.Revision != 3 || len(view.Entries) != 3 {
		t.Fatalf("approve failed: %+v err=%v", view, err)
	}
	view, err = svc.Undo(ctx, "u1", pendingEvent.RevisionID)
	if err != nil || view.Revision != 4 || len(view.Entries) != 2 {
		t.Fatalf("undo failed: %+v err=%v", view, err)
	}
	requireAppStatus(t, func() error { _, err := svc.Undo(ctx, "u1", pendingEvent.RevisionID); return err }(), 409)
}

func TestHardeningDuplicateIDSearchTermsProfileErrorsAndContextDedup(t *testing.T) {
	access := stubCanvasAccess{allowed: map[string]bool{"u1:canvas-1": true}}
	svc, store := newMemoryTestService(t, access)
	ctx := context.Background()

	// 1. 重复 ID 返回 400。
	_, err := svc.SaveEntries(ctx, "u1", 1, []agentdto.MemoryEntryInput{
		{ID: "u1", Section: "user", Text: "偏好一"},
		{ID: "u1", Section: "notes", Text: "偏好二"},
	})
	requireAppStatus(t, err, 400)

	// 2. SearchMemory 截断前超 6 词返 400。
	_, err = svc.SearchMemory(ctx, toolCtx("u1", "r1", "c1", "auto"), "a b c d e f g", 3)
	requireAppStatus(t, err, 400)

	// 3. CanvasAccessPort 校验画布归属。
	_, err = svc.UpdateProfile(ctx, "u1", agentdto.AgentProfileUpdateRequest{
		Scope: agentdto.AgentProfileScopeCanvas, CanvasID: "canvas-denied", Content: "未授权画布偏好", ExpectedRevision: 0,
	})
	requireAppStatus(t, err, 404)

	// 4. UpdateProfile 非唯一键错误不误报 409；唯一键冲突返回 409。
	store.createProfileErr = errors.New("connection refused")
	_, err = svc.UpdateProfile(ctx, "u1", agentdto.AgentProfileUpdateRequest{
		Scope: agentdto.AgentProfileScopeUser, Content: "偏好", ExpectedRevision: 0,
	})
	var appErr *kernel.AppError
	if err == nil || errors.As(err, &appErr) {
		t.Fatalf("non-unique DB error must not be wrapped as 409 AppError, got %v", err)
	}
	store.createProfileErr = fmt.Errorf("ERROR: duplicate key value violates unique constraint (SQLSTATE 23505)")
	_, err = svc.UpdateProfile(ctx, "u1", agentdto.AgentProfileUpdateRequest{
		Scope: agentdto.AgentProfileScopeUser, Content: "偏好", ExpectedRevision: 0,
	})
	requireAppStatus(t, err, 409)
	store.createProfileErr = nil

	// 正常更新用户与画布偏好后，BuildRunContextMessages 去重不双拼 Layers。
	if _, err := svc.UpdateProfile(ctx, "u1", agentdto.AgentProfileUpdateRequest{
		Scope: agentdto.AgentProfileScopeUser, Content: "用户偏好唯一标记ABC", ExpectedRevision: 0,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateProfile(ctx, "u1", agentdto.AgentProfileUpdateRequest{
		Scope: agentdto.AgentProfileScopeCanvas, CanvasID: "canvas-1", Content: "画布偏好唯一标记XYZ", ExpectedRevision: 0,
	}); err != nil {
		t.Fatal(err)
	}
	data, err := svc.BuildRunContext(ctx, "u1", "canvas-1", "测试", "run-now")
	if err != nil {
		t.Fatal(err)
	}
	msgs := BuildRunContextMessages(data.MemoryMode, data.MemoryJSON, data.WorkRecallJSON, data.ProfileJSON)
	if len(msgs) != 1 || msgs[0].Source != "agent_profile" {
		t.Fatalf("unexpected context messages: %+v", msgs)
	}
	if strings.Count(msgs[0].Content, "用户偏好唯一标记ABC") != 1 || strings.Count(msgs[0].Content, "画布偏好唯一标记XYZ") != 1 {
		t.Fatalf("profile layers must not be duplicated in prompt context: %s", msgs[0].Content)
	}
	if strings.Contains(msgs[0].Content, `"layers"`) {
		t.Fatalf("prompt context should not dump raw layers JSON alongside merged text: %s", msgs[0].Content)
	}
}
