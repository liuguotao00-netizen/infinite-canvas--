package service

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"mfncanvas/internal/testutil/testdb"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/outbound"
)

type fakeCloudMultipartSession struct {
	key       string
	parts     map[int][]byte
	etags     map[int]string
	completed bool
	aborted   bool
}

type fakeS3MultipartStore struct {
	mu          sync.Mutex
	seq         int
	sessions    map[string]*fakeCloudMultipartSession
	objects     map[string][]byte
	abortedIDs  []string
	abortErrors map[string]int
}

func newFakeS3MultipartServer(t *testing.T) (*httptest.Server, *fakeS3MultipartStore) {
	t.Helper()
	st := &fakeS3MultipartStore{
		sessions:    map[string]*fakeCloudMultipartSession{},
		objects:     map[string][]byte{},
		abortErrors: map[string]int{},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		key := strings.TrimPrefix(strings.TrimLeft(r.URL.Path, "/"), "media/")
		switch {
		case r.Method == http.MethodPost && q.Has("uploads"):
			st.mu.Lock()
			st.seq++
			uploadID := fmt.Sprintf("s3-mpu-%d", st.seq)
			st.sessions[uploadID] = &fakeCloudMultipartSession{
				key:   key,
				parts: map[int][]byte{},
				etags: map[int]string{},
			}
			st.mu.Unlock()
			w.Header().Set("Content-Type", "application/xml")
			_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><InitiateMultipartUploadResult><Bucket>media</Bucket><Key>%s</Key><UploadId>%s</UploadId></InitiateMultipartUploadResult>`, key, uploadID)
		case r.Method == http.MethodPut && q.Get("uploadId") != "" && q.Get("partNumber") != "":
			uploadID := q.Get("uploadId")
			partNumber, err := strconv.Atoi(q.Get("partNumber"))
			if err != nil || partNumber < 1 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			data, _ := io.ReadAll(r.Body)
			sum := md5.Sum(data)
			etag := hex.EncodeToString(sum[:])
			st.mu.Lock()
			sess := st.sessions[uploadID]
			if sess == nil || sess.aborted || sess.completed {
				st.mu.Unlock()
				w.WriteHeader(http.StatusNotFound)
				return
			}
			sess.parts[partNumber] = data
			sess.etags[partNumber] = etag
			st.mu.Unlock()
			w.Header().Set("ETag", `"`+etag+`"`)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && q.Get("uploadId") != "":
			uploadID := q.Get("uploadId")
			raw, _ := io.ReadAll(r.Body)
			var req struct {
				Parts []struct {
					PartNumber int    `xml:"PartNumber"`
					ETag       string `xml:"ETag"`
				} `xml:"Part"`
			}
			if err := xml.Unmarshal(raw, &req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			st.mu.Lock()
			sess := st.sessions[uploadID]
			if sess == nil || sess.aborted || sess.completed {
				st.mu.Unlock()
				w.WriteHeader(http.StatusNotFound)
				return
			}
			var merged bytes.Buffer
			for _, p := range req.Parts {
				if strings.Trim(p.ETag, `"`) != sess.etags[p.PartNumber] {
					st.mu.Unlock()
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				merged.Write(sess.parts[p.PartNumber])
			}
			sess.completed = true
			finalData := merged.Bytes()
			st.objects[key] = finalData
			sum := md5.Sum(finalData)
			finalETag := hex.EncodeToString(sum[:]) + "-" + strconv.Itoa(len(req.Parts))
			st.mu.Unlock()
			w.Header().Set("Content-Type", "application/xml")
			_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><CompleteMultipartUploadResult><Bucket>media</Bucket><Key>%s</Key><ETag>"%s"</ETag></CompleteMultipartUploadResult>`, key, finalETag)
		case r.Method == http.MethodDelete && q.Get("uploadId") != "":
			uploadID := q.Get("uploadId")
			st.mu.Lock()
			if code := st.abortErrors[uploadID]; code > 0 {
				st.mu.Unlock()
				w.WriteHeader(code)
				return
			}
			sess := st.sessions[uploadID]
			if sess == nil || sess.aborted || sess.completed {
				st.mu.Unlock()
				w.WriteHeader(http.StatusNotFound)
				return
			}
			sess.aborted = true
			st.abortedIDs = append(st.abortedIDs, uploadID)
			st.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodHead:
			st.mu.Lock()
			obj, exists := st.objects[key]
			st.mu.Unlock()
			if !exists {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			sum := md5.Sum(obj)
			w.Header().Set("Content-Length", strconv.Itoa(len(obj)))
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:])+`"`)
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, st
}

func TestCloudMultipartUploadAcrossMultipleInstances(t *testing.T) {
	withTempDataDir(t)
	withTestEncryptionKey(t)
	prevHosts := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = prevHosts })

	store := testdb.OpenTestDB(t)
	srv, cloud := newFakeS3MultipartServer(t)
	seedCloudStorageSetting(t, store, srv.URL, true)

	newInstance := func() Service {
		pool := outbound.NewPool()
		t.Cleanup(pool.Close)
		return NewService(store, ServiceDeps{
			Settings:     &fakeSettingsGateway{},
			Users:        &fakeStorageUsers{actor: Actor{ID: "multi-node-user", Role: "user"}},
			OutboundPool: pool,
			GoAsync:      func(fn func(context.Context)) { fn(context.Background()) },
		})
	}
	nodeA := newInstance()
	nodeB := newInstance()
	nodeC := newInstance()

	ctx := context.Background()
	chunk0 := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte("A"), int(UploadChunkSizeBytes)-9)...)
	chunk1 := []byte("tail-bytes-from-node-c")
	totalSize := int64(len(chunk0) + len(chunk1))

	// 实例 A 创建会话：持久化云端 Multipart 四列且绝不创建本机 upload-chunks 目录。
	session, err := nodeA.CreateUploadSession(ctx, CreateUploadSessionRequest{
		Size: totalSize, Filename: "multi.pdf", ContentType: "application/pdf",
	})
	if err != nil {
		t.Fatalf("nodeA CreateUploadSession: %v", err)
	}
	if session.ChunkCount != 2 || session.ChunkSize != UploadChunkSizeBytes {
		t.Fatalf("unexpected session: %+v", session)
	}
	if _, statErr := os.Stat(ChunkUploadDir(session.UploadID)); !os.IsNotExist(statErr) {
		t.Fatalf("cloud multipart upload must not create local chunk dir, statErr=%v", statErr)
	}
	resRow, err := storagerepository.NewStore(store).GetUploadReservation(session.UploadID)
	if err != nil {
		t.Fatalf("get reservation: %v", err)
	}
	if resRow.StorageLocationID == "" || resRow.ObjectKey == "" || resRow.MultipartUploadID == "" || resRow.PartsJSON == "" {
		t.Fatalf("cloud multipart columns missing: %+v", resRow)
	}

	// 缺片时 Complete 失败并保留预留以支持继续补片。
	if _, err := nodeC.CompleteUploadSession(ctx, session.UploadID); err == nil {
		t.Fatal("complete before uploading parts must fail")
	}

	// 实例 B 与实例 C 并发乱序上传两片，验证 PG 行锁原子更新 parts_json 零丢片。
	start := make(chan struct{})
	var wg sync.WaitGroup
	partErrs := make([]error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		partErrs[1] = nodeC.PutUploadChunk(ctx, session.UploadID, 1, bytes.NewReader(chunk1), int64(len(chunk1)))
	}()
	go func() {
		defer wg.Done()
		<-start
		partErrs[0] = nodeB.PutUploadChunk(ctx, session.UploadID, 0, bytes.NewReader(chunk0), int64(len(chunk0)))
	}()
	close(start)
	wg.Wait()
	for i, pErr := range partErrs {
		if pErr != nil {
			t.Fatalf("chunk %d upload failed: %v", i, pErr)
		}
	}

	// 实例 B 与实例 C 并发调用 CompleteUploadSession，验证跨实例幂等返回同一资源。
	completeStart := make(chan struct{})
	var cwg sync.WaitGroup
	results := make([]UploadedStorageObject, 2)
	cErrs := make([]error, 2)
	cwg.Add(2)
	go func() {
		defer cwg.Done()
		<-completeStart
		results[0], cErrs[0] = nodeB.CompleteUploadSession(ctx, session.UploadID)
	}()
	go func() {
		defer cwg.Done()
		<-completeStart
		results[1], cErrs[1] = nodeC.CompleteUploadSession(ctx, session.UploadID)
	}()
	close(completeStart)
	cwg.Wait()
	for i := 0; i < 2; i++ {
		if cErrs[i] != nil {
			t.Fatalf("concurrent complete[%d] failed: %v", i, cErrs[i])
		}
		if results[i].ID == "" || results[i].ID != results[0].ID {
			t.Fatalf("concurrent complete returned mismatched resources: %+v vs %+v", results[0], results[i])
		}
	}

	// 校验云端对象完整字节与数据库资源行。
	resource, err := storagerepository.NewStore(store).GetResource(results[0].ID)
	if err != nil {
		t.Fatalf("get completed resource: %v", err)
	}
	if resource.Provider != "s3" || resource.ObjectKey != resRow.ObjectKey || resource.Size != totalSize || resource.MimeType != "application/pdf" {
		t.Fatalf("unexpected resource: %+v", resource)
	}
	cloud.mu.Lock()
	mergedBytes := cloud.objects[resource.ObjectKey]
	cloud.mu.Unlock()
	wantBytes := append(append([]byte{}, chunk0...), chunk1...)
	if !bytes.Equal(mergedBytes, wantBytes) {
		t.Fatalf("cloud merged object len=%d, want %d", len(mergedBytes), len(wantBytes))
	}

	// 已消费会话在清理时绝不能误调云端 AbortMultipartUpload。
	nodeA.CleanupExpiredUploadSessionsContext(ctx, time.Now().UTC().Add(UploadReservationTTL+time.Hour))
	cloud.mu.Lock()
	abortedCount := len(cloud.abortedIDs)
	cloud.mu.Unlock()
	if abortedCount != 0 {
		t.Fatalf("consumed cloud multipart session must never be aborted, aborted=%d", abortedCount)
	}
}

func TestCloudMultipartExpiredSessionAbortsRemoteUpload(t *testing.T) {
	withTempDataDir(t)
	withTestEncryptionKey(t)
	prevHosts := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = prevHosts })

	store := testdb.OpenTestDB(t)
	srv, cloud := newFakeS3MultipartServer(t)
	seedCloudStorageSetting(t, store, srv.URL, true)

	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	svc := NewService(store, ServiceDeps{
		Settings:     &fakeSettingsGateway{},
		Users:        &fakeStorageUsers{actor: Actor{ID: "abort-user", Role: "user"}},
		OutboundPool: pool,
		GoAsync:      func(fn func(context.Context)) { fn(context.Background()) },
	})

	ctx := context.Background()
	session1, err := svc.CreateUploadSession(ctx, CreateUploadSessionRequest{
		Size: 16, Filename: "orphan1.txt", ContentType: "text/plain",
	})
	if err != nil {
		t.Fatalf("create session1: %v", err)
	}
	if err := svc.PutUploadChunk(ctx, session1.UploadID, 0, strings.NewReader("0123456789abcdef"), 16); err != nil {
		t.Fatalf("put chunk session1: %v", err)
	}
	row1, err := storagerepository.NewStore(store).GetUploadReservation(session1.UploadID)
	if err != nil {
		t.Fatal(err)
	}

	// 场景 1：远端 Abort 临时失败时，保留 DB 记录以便下轮重试，不丢失碎片清理线索。
	cloud.mu.Lock()
	cloud.abortErrors[row1.MultipartUploadID] = http.StatusInternalServerError
	cloud.mu.Unlock()
	future := time.Now().UTC().Add(UploadReservationTTL + time.Minute)
	svc.CleanupExpiredUploadSessionsContext(ctx, future)
	if _, err := storagerepository.NewStore(store).GetUploadReservation(session1.UploadID); err != nil {
		t.Fatalf("reservation should be retained when remote abort fails: %v", err)
	}

	// 场景 2：恢复后通过清理入口自动 Abort 云端碎片并删除 DB 预留行。
	cloud.mu.Lock()
	delete(cloud.abortErrors, row1.MultipartUploadID)
	cloud.mu.Unlock()
	svc.CleanupExpiredUploadSessionsContext(ctx, future)
	if _, err := storagerepository.NewStore(store).GetUploadReservation(session1.UploadID); err == nil {
		t.Fatal("expired cloud upload reservation should be deleted after successful abort")
	}
	cloud.mu.Lock()
	aborted1 := cloud.sessions[row1.MultipartUploadID].aborted
	cloud.mu.Unlock()
	if !aborted1 {
		t.Fatal("expected cloud multipart upload 1 to be aborted")
	}

	// 场景 3：验证重复清理带注入 Service 的过期云端会话同样自动 Abort 碎片。
	session2, err := svc.CreateUploadSession(ctx, CreateUploadSessionRequest{
		Size: 12, Filename: "orphan2.txt", ContentType: "text/plain",
	})
	if err != nil {
		t.Fatalf("create session2: %v", err)
	}
	row2, err := storagerepository.NewStore(store).GetUploadReservation(session2.UploadID)
	if err != nil {
		t.Fatal(err)
	}
	svc.CleanupExpiredUploadSessionsContext(ctx, future)
	if _, err := storagerepository.NewStore(store).GetUploadReservation(session2.UploadID); err == nil {
		t.Fatal("cleanup entry should delete expired cloud reservation after abort")
	}
	cloud.mu.Lock()
	aborted2 := cloud.sessions[row2.MultipartUploadID].aborted
	cloud.mu.Unlock()
	if !aborted2 {
		t.Fatal("cleanup entry must abort remote cloud multipart upload")
	}
	var remaining int64
	if err := store.Model(&storagemodel.UploadReservation{}).Where("user_id = ? AND status = ?", "abort-user", storagedto.UploadReservationStatusActive).Count(&remaining).Error; err != nil || remaining != 0 {
		t.Fatalf("remaining active reservations = %d err=%v", remaining, err)
	}
}

// TestCompleteCloudUploadPersistFailureEnqueuesDeletionJob 验证 H-C6：
// 云端 Multipart 合并成功后若 persistReadyResource 发生非 duplicate 失败（例如预留行在合并期间被清理），
// 必须将已合并的云对象自动登记到 resource_deletion_jobs，防止云端永久孤儿对象。
func TestCompleteCloudUploadPersistFailureEnqueuesDeletionJob(t *testing.T) {
	withTempDataDir(t)
	withTestEncryptionKey(t)
	prevHosts := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = prevHosts })

	store := testdb.OpenTestDB(t)
	s3Srv, cloud := newFakeS3MultipartServer(t)
	seedCloudStorageSetting(t, store, s3Srv.URL, true)

	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	svc := NewService(store, ServiceDeps{
		Settings:     &fakeSettingsGateway{},
		Users:        &fakeStorageUsers{actor: Actor{ID: "orphan-cloud-user", Role: "user"}},
		OutboundPool: pool,
		GoAsync:      func(fn func(context.Context)) { fn(context.Background()) },
	})

	ctx := context.Background()
	session, err := svc.CreateUploadSession(ctx, CreateUploadSessionRequest{
		Size: 16, Filename: "orphan-after-merge.bin", ContentType: "application/octet-stream",
	})
	if err != nil {
		t.Fatalf("create upload session: %v", err)
	}
	if err := svc.PutUploadChunk(ctx, session.UploadID, 0, strings.NewReader("0123456789abcdef"), 16); err != nil {
		t.Fatalf("put chunk: %v", err)
	}
	reservation, err := storagerepository.NewStore(store).GetUploadReservation(session.UploadID)
	if err != nil || reservation == nil {
		t.Fatalf("get reservation: %v", err)
	}
	// 在当前隔离测试 schema 的 resources 表上挂一个一次性触发器：
	// 使 CompleteMultipartUpload 正常完成云端对象合并，但随后的 persistReadyResource 落库触发非 duplicate 失败。
	if err := store.Exec(`
		CREATE OR REPLACE FUNCTION fail_orphan_cloud_resource_insert() RETURNS trigger AS $$
		BEGIN
			IF NEW.object_key = '` + reservation.ObjectKey + `' THEN
				RAISE EXCEPTION 'simulated persist resource failure';
			END IF;
			RETURN NEW;
		END;
		$$ LANGUAGE plpgsql;
		CREATE TRIGGER trg_fail_orphan_cloud_resource_insert
		BEFORE INSERT ON resources
		FOR EACH ROW EXECUTE FUNCTION fail_orphan_cloud_resource_insert();
	`).Error; err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	t.Cleanup(func() {
		_ = store.Exec(`DROP TRIGGER IF EXISTS trg_fail_orphan_cloud_resource_insert ON resources`).Error
		_ = store.Exec(`DROP FUNCTION IF EXISTS fail_orphan_cloud_resource_insert()`).Error
	})

	_, err = svc.CompleteUploadSession(ctx, session.UploadID)
	if err == nil {
		t.Fatal("expected CompleteUploadSession to fail when persistReadyResource fails")
	}

	// 确认云端确实已完成合并，且数据库中已自动登记对应的 resource_deletion_jobs 补偿删除任务。
	cloud.mu.Lock()
	_, objectMerged := cloud.objects[reservation.ObjectKey]
	cloud.mu.Unlock()
	if !objectMerged {
		t.Fatalf("expected cloud object %q to be merged before persist failure", reservation.ObjectKey)
	}
	var jobs []storagemodel.ResourceDeletionJob
	if err := store.Where("object_key = ?", reservation.ObjectKey).Find(&jobs).Error; err != nil {
		t.Fatalf("query deletion jobs: %v", err)
	}
	if len(jobs) != 1 || jobs[0].Status != storagedto.ResourceDeletionStatusPending || jobs[0].StorageSettingID != reservation.StorageLocationID {
		t.Fatalf("expected 1 pending resource_deletion_job for orphan cloud object, got %+v", jobs)
	}
}
