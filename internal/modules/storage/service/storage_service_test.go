package service

import (
	"bytes"
	"context"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"os"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/config"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/outbound"
)

type fakeSettingsGateway struct {
	runtime storagedto.RuntimePolicy
}

func (f *fakeSettingsGateway) LoadRuntimePolicy(*gorm.DB) (storagedto.RuntimePolicy, error) {
	if f.runtime == (storagedto.RuntimePolicy{}) {
		return DefaultRuntimePolicy(), nil
	}
	return f.runtime, nil
}

type fakeStorageUsers struct {
	actor    Actor
	users    map[string]UserInfo
	keywords []string
}

func (f *fakeStorageUsers) UserFromContext(ctx context.Context) (Actor, bool) {
	return f.actor, f.actor.ID != ""
}
func (f *fakeStorageUsers) UserByID(id string) (UserInfo, bool, error) {
	u, ok := f.users[id]
	return u, ok, nil
}
func (f *fakeStorageUsers) UsersByIDs(ids []string) (map[string]UserInfo, error) {
	out := map[string]UserInfo{}
	for _, id := range ids {
		if u, ok := f.users[id]; ok {
			out[id] = u
		}
	}
	return out, nil
}
func (f *fakeStorageUsers) UserIDsByKeyword(keyword string) ([]string, error) {
	return f.keywords, nil
}

type fakeStorageProfile struct {
	membership UserStorageMembership
	credits    storagedto.CreditAccountPublic
}

func (f fakeStorageProfile) Membership(userID string) (UserStorageMembership, error) {
	return f.membership, nil
}
func (f fakeStorageProfile) CreditAccountPublic(userID string) (storagedto.CreditAccountPublic, error) {
	return f.credits, nil
}

type fakeReferences struct{ refs []storagedto.StorageObjectRef }

func (f fakeReferences) ListReferences(_ *gorm.DB, resourceID string) ([]storagedto.StorageObjectRef, error) {
	return f.refs, nil
}

func withTempDataDir(t *testing.T) {
	t.Helper()
	previous := config.Cfg.DataDir
	config.Cfg.DataDir = t.TempDir()
	t.Cleanup(func() { config.Cfg.DataDir = previous })
}

func withTestEncryptionKey(t *testing.T) {
	t.Helper()
	if config.Cfg.DataEncryptKey != "" {
		return
	}
	previous := config.Cfg.DataEncryptKey
	config.Cfg.DataEncryptKey = "mfncanvas-storage-test-key"
	t.Cleanup(func() { config.Cfg.DataEncryptKey = previous })
}

func localStorageService(t *testing.T, store *gorm.DB, users *fakeStorageUsers) Service {
	t.Helper()
	gateway := &fakeSettingsGateway{}
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	return NewService(store, ServiceDeps{
		Settings:     gateway,
		Users:        users,
		References:   fakeReferences{},
		OutboundPool: pool,
		GoAsync:      func(fn func(context.Context)) { fn(context.Background()) },
	})
}

func TestStorageSettingsNormalizeTicketAndSecrets(t *testing.T) {
	withTestEncryptionKey(t)
	now := time.Now().UTC()
	provider := storagedto.StorageProvider{
		Type: storageProviderTypeS3, Vendor: storageVendorS3, S3Preset: "aws",
		Endpoint: "https://s3.us-east-1.amazonaws.com", Region: "us-east-1", Bucket: "media",
		AccessKeyID: "AKID", SecretAccessKey: "SECRET",
	}
	normalized := NormalizeStorageProvider(provider)
	if normalized.PathPrefix != "mfncanvas" || normalized.ID == "" {
		t.Fatalf("normalized = %#v", normalized)
	}
	if err := ValidateEnabledStorageDraft(normalized); err != nil {
		t.Fatalf("valid draft rejected: %v", err)
	}
	bad := normalized
	bad.Vendor = "webdav"
	if err := ValidateEnabledStorageDraft(bad); err == nil {
		t.Fatal("unknown vendor should be rejected")
	}
	if err := ValidateServerPublicBaseURL("https://canvas.example.com/api"); err == nil {
		t.Fatal("/api base should be rejected")
	}
	ticket := IssueStorageTestTicket(normalized, "canvas.example.com", now)
	if !ValidateStorageTestTicket(normalized, ticket, now.Add(time.Minute)) {
		t.Fatal("ticket should validate")
	}
	if ValidateStorageTestTicket(normalized, ticket, now.Add(2*time.Hour)) {
		t.Fatal("expired ticket must fail")
	}
	tampered := normalized
	tampered.SecretAccessKey = "OTHER"
	if ValidateStorageTestTicket(tampered, ticket, now.Add(time.Minute)) {
		t.Fatal("ticket must bind secret")
	}
	encrypted, err := EncryptStorageProviderSecrets(normalized)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(encrypted.SecretAccessKey, EncryptedSecretPrefix) || strings.Contains(encrypted.SecretAccessKey, "SECRET") {
		t.Fatalf("secret not encrypted: %#v", encrypted)
	}
	decrypted := DecryptStorageProviderSecrets(encrypted)
	if decrypted.SecretAccessKey != "SECRET" {
		t.Fatalf("decrypt = %#v", decrypted)
	}
	normalizedSetting := NormalizePrivateStorageSetting(storagedto.PrivateStorageSetting{})
	if normalizedSetting.AllowPrivateProxy == nil || *normalizedSetting.AllowPrivateProxy {
		t.Fatal("allowPrivateProxy default must be false")
	}
	if normalizedSetting.Mode != "server_local" {
		t.Fatalf("mode = %q", normalizedSetting.Mode)
	}
}

func TestUploadResourceIdempotentAccessAndDeleteOutbox(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "u1", Role: "user"}, users: map[string]UserInfo{"u1": {ID: "u1", Username: "alice", Role: "user"}}}
	svc := localStorageService(t, store, users)
	payload := []byte("hello-storage")
	first, err := svc.UploadStorageObjectFromReader(context.Background(), "a.txt", "text/plain", int64(len(payload)), bytes.NewReader(payload), UploadMediaMeta{})
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	if first.ID == "" || first.Bytes != int64(len(payload)) || first.MimeType != "text/plain" {
		t.Fatalf("uploaded = %#v", first)
	}
	resource, err := svc.GetReadyResource("u1", first.ID)
	if err != nil || resource.Status != storagedto.ResourceStatusReady {
		t.Fatalf("ready resource = %#v err=%v", resource, err)
	}
	if _, err := svc.GetReadyResource("other", first.ID); err == nil {
		t.Fatal("foreign user must be denied")
	}
	stream, err := svc.OpenResourceRangeContext(context.Background(), resource, "")
	if err != nil {
		t.Fatalf("open range: %v", err)
	}
	body := new(bytes.Buffer)
	_, _ = body.ReadFrom(stream.Body)
	_ = stream.Body.Close()
	if body.String() != string(payload) {
		t.Fatalf("stored bytes = %q", body.String())
	}
	// 幂等上传：相同 Idempotency-Key 返回同一资源
	ctx := WithIdempotencyKey(context.Background(), "idem-upload-1")
	again1, err := svc.UploadStorageObjectWithProvider(ctx, "b.txt", "text/plain", []byte("same"))
	if err != nil {
		t.Fatal(err)
	}
	again2, err := svc.UploadStorageObjectWithProvider(ctx, "b.txt", "text/plain", []byte("same"))
	if err != nil || again2.ID != again1.ID {
		t.Fatalf("idempotent upload = %#v / %#v err=%v", again1, again2, err)
	}
	// 有引用时删除阻断
	blockedSvc := NewService(store, ServiceDeps{
		Settings:   &fakeSettingsGateway{},
		Users:      users,
		References: fakeReferences{refs: []storagedto.StorageObjectRef{{Kind: "canvas", ID: "p1"}}},
		GoAsync:    func(fn func(context.Context)) { fn(context.Background()) },
	})
	if err := blockedSvc.DeleteStorageObject(context.Background(), first.ID); err == nil {
		t.Fatal("referenced resource delete must fail")
	}
	_ = again1
	// 无引用删除：硬删行 + outbox 物理文件清理
	if err := svc.DeleteStorageObject(context.Background(), first.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := storagerepository.NewStore(store).GetResource(first.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("resource row should be deleted, err=%v", err)
	}
	localPath, err := LocalObjectPath(resource.ObjectKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(localPath); !os.IsNotExist(err) {
		t.Fatalf("local object should be deleted, stat err=%v", err)
	}
}

func TestUploadSessionChunkLifecycle(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "u1", Role: "user"}}
	svc := localStorageService(t, store, users)
	payload := []byte("chunked-content")
	session, err := svc.CreateUploadSession(context.Background(), CreateUploadSessionRequest{Size: int64(len(payload)), Filename: "r.bin", ContentType: "application/octet-stream"})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if session.ChunkCount != 1 || session.UploadID == "" {
		t.Fatalf("session = %#v", session)
	}
	if err := svc.PutUploadChunk(context.Background(), session.UploadID, 0, bytes.NewReader([]byte("short")), 5); err == nil {
		t.Fatal("wrong chunk size must fail")
	}
	if err := svc.PutUploadChunk(context.Background(), session.UploadID, 0, bytes.NewReader(payload), int64(len(payload))); err != nil {
		t.Fatalf("put chunk: %v", err)
	}
	done, err := svc.CompleteUploadSession(context.Background(), session.UploadID)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if done.ID == "" || done.Bytes != int64(len(payload)) {
		t.Fatalf("completed = %#v", done)
	}
	if _, err := os.Stat(ChunkUploadDir(session.UploadID)); !os.IsNotExist(err) {
		t.Fatalf("chunk dir should be removed, err=%v", err)
	}
	users.actor = Actor{ID: "u2", Role: "user"}
	if err := svc.PutUploadChunk(context.Background(), session.UploadID, 0, bytes.NewReader(payload), int64(len(payload))); err == nil {
		t.Fatal("foreign user chunk must fail")
	}
}

func TestStorageUsageQuotaAndGrants(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{
		actor: Actor{ID: "u1", Role: "user", UserGroup: "vip"},
		users: map[string]UserInfo{"u1": {ID: "u1", Username: "alice", UserGroup: "vip"}},
	}
	svc := NewService(store, ServiceDeps{
		Settings: &fakeSettingsGateway{},
		Users:    users,
		Profile:  fakeStorageProfile{membership: UserStorageMembership{Active: true, BaseGroup: "vip", EffectiveGroup: "vip", EndsAt: "2027-01-01T00:00:00Z"}, credits: storagedto.CreditAccountPublic{AvailableMicrocredits: 5}},
		UsageQuery: func(db *gorm.DB, userID string) (StructuredUsage, error) {
			return StructuredUsage{CanvasBytes: 10, CanvasCount: 1, AssetBytes: 20, AssetCount: 2, TaskBytes: 30, TaskCount: 3}, nil
		},
		GoAsync: func(fn func(context.Context)) { fn(context.Background()) },
	})
	if _, err := svc.UploadStorageObjectWithProvider(context.Background(), "a.bin", "application/octet-stream", []byte("12345")); err != nil {
		t.Fatalf("seed upload: %v", err)
	}
	usage, err := svc.CurrentUserStorageUsage(context.Background())
	if err != nil {
		t.Fatalf("usage: %v", err)
	}
	if usage.File.Used != 5 || usage.Structured.Used != 30 || usage.Task.Bytes != 30 || usage.Credits.AvailableMicrocredits != 5 {
		t.Fatalf("usage = %#v", usage)
	}
	if usage.Membership.EffectiveGroup != "vip" || usage.Membership.Active != true {
		t.Fatalf("membership = %#v", usage.Membership)
	}
	// 管理员授权/撤销
	admin := Actor{ID: "admin", Role: "admin"}
	if _, err := svc.AdminGrantUserStorage(Actor{ID: "u1", Role: "user"}, "u1", AdminStorageGrantRequest{Bytes: 1 << 30, DurationDays: 30}); err == nil {
		t.Fatal("non-admin grant must fail")
	}
	grant, err := svc.AdminGrantUserStorage(admin, "u1", AdminStorageGrantRequest{Bytes: 1 << 30, DurationDays: 30, Note: "活动赠送"})
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	view, err := svc.AdminUserStorage(admin, "u1")
	if err != nil {
		t.Fatalf("admin user storage: %v", err)
	}
	if view.Usage.GrantedBytes != 1<<30 || len(view.Grants) != 1 || view.Grants[0].ID != grant.ID {
		t.Fatalf("view = %#v", view)
	}
	if _, err := svc.AdminRevokeUserStorageGrant(admin, grant.ID, RevokeStorageGrantRequest{}); err == nil {
		t.Fatal("empty reason must fail")
	}
	revoked, err := svc.AdminRevokeUserStorageGrant(admin, grant.ID, RevokeStorageGrantRequest{Reason: "测试撤销"})
	if err != nil || revoked.RevokedAt == "" {
		t.Fatalf("revoke = %#v err=%v", revoked, err)
	}
	grants, err := svc.UserStorageGrants(Actor{ID: "u1", Role: "user"})
	if err != nil || len(grants) != 1 {
		t.Fatalf("grants = %#v err=%v", grants, err)
	}
}

func TestStorageAdminObjectsAndOffloadAdmin(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{
		actor:    Actor{ID: "u1", Role: "user"},
		users:    map[string]UserInfo{"u1": {ID: "u1", Username: "alice", Role: "user"}},
		keywords: []string{"u1"},
	}
	gateway := &fakeSettingsGateway{}
	svc := NewService(store, ServiceDeps{Settings: gateway, Users: users, References: fakeReferences{}, GoAsync: func(fn func(context.Context)) { fn(context.Background()) }})
	uploaded, err := svc.UploadStorageObjectWithProvider(context.Background(), "a.txt", "text/plain", []byte("abc"))
	if err != nil {
		t.Fatal(err)
	}
	list, err := svc.AdminListStorageObjects(kernel.Query{UserID: "u1"})
	if err != nil || list.Total != 1 || list.Items[0].UserName != "alice" || list.Bytes != 3 {
		t.Fatalf("list = %#v err=%v", list, err)
	}
	del, err := svc.AdminDeleteStorageObjects([]string{uploaded.ID, "missing-id"})
	if err != nil || len(del.Deleted) != 2 || len(del.Blocked) != 0 {
		t.Fatalf("admin delete = %#v err=%v", del, err)
	}
	// 补传队列管理
	if err := svc.saveStorageSettings(storagedto.PrivateStorageSetting{OffloadEnabled: boolPtr(true)}); err != nil {
		t.Fatal(err)
	}
	uploaded2, err := svc.UploadStorageObjectWithProvider(context.Background(), "b.txt", "text/plain", []byte("def"))
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.EnqueueResourceOffload(uploaded2.ID, "u1", resourceKeyForTest(t, store, uploaded2.ID), "prov-1", "loc-1", "https://s3.example.com", "media", "target/key", 3); err != nil {
		t.Fatalf("enqueue offload: %v", err)
	}
	admin := Actor{ID: "admin", Role: "admin"}
	jobs, err := svc.AdminListOffloadJobs(admin, kernel.Query{})
	if err != nil || jobs.Total != 1 || len(jobs.Items) != 1 {
		t.Fatalf("offload jobs = %#v err=%v", jobs, err)
	}
	cancelled, err := svc.AdminCancelOffloadJob(admin, jobs.Items[0].ID)
	if err != nil || cancelled.Status != storagedto.ResourceOffloadCancelled {
		t.Fatalf("cancel offload = %#v err=%v", cancelled, err)
	}
	if err := svc.saveStorageSettings(storagedto.PrivateStorageSetting{CapacityCheck: storagedto.StorageCapacityCheckSetting{Enabled: boolPtr(true), Cron: "0 */6 * * *"}}); err != nil {
		t.Fatal(err)
	}
	if cron, err := svc.CapacitySchedule(); err != nil || cron != "0 */6 * * *" {
		t.Fatalf("capacity schedule = %q err=%v", cron, err)
	}
}

func boolPtr(v bool) *bool { return &v }

func resourceKeyForTest(t *testing.T, store *gorm.DB, id string) string {
	t.Helper()
	resource, err := storagerepository.NewStore(store).GetResource(id)
	if err != nil {
		t.Fatal(err)
	}
	return resource.ObjectKey
}
