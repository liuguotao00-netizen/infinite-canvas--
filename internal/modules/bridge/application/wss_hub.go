package application

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	goredis "github.com/redis/go-redis/v9"

	bridgedto "mfncanvas/internal/modules/bridge/dto"
	bridgerepo "mfncanvas/internal/modules/bridge/repository"
	bridgesvc "mfncanvas/internal/modules/bridge/service"
	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
)

// Session 表示单条活跃的设备反向 WSS 控制会话句柄。
type Session struct {
	DeviceID string
	UserID   string
	Epoch    int64
	Out      chan bridgedto.Envelope
	Done     chan struct{}
	once     sync.Once

	flushMu sync.Mutex
	sentAt  map[string]time.Time
}

func (s *Session) closeDone() {
	if s == nil {
		return
	}
	s.once.Do(func() { close(s.Done) })
}

type controlBusMessage struct {
	Kind     string `json:"kind"`
	DeviceID string `json:"deviceId"`
	Reason   string `json:"reason,omitempty"`
	Origin   string `json:"origin,omitempty"`
}

// wssHub 管理本实例内存 WSS 会话表，并通过平台 Redis 在线租约与固定频道 Pub/Sub 实现多副本路由唤醒与即时踢线。
type wssHub struct {
	mu         sync.RWMutex
	sessions   map[string]*Session
	nonceMu    sync.Mutex
	seenNonces map[string]time.Time
	redis      *goredis.Client
	instanceID string
	wakeCh     chan string
	logger     *slog.Logger
}

func newWSSHub(redisClient *goredis.Client, instanceID string, logger *slog.Logger) *wssHub {
	if logger == nil {
		logger = slog.Default()
	}
	return &wssHub{
		sessions:   make(map[string]*Session),
		seenNonces: make(map[string]time.Time),
		redis:      redisClient,
		instanceID: instanceID,
		wakeCh:     make(chan string, 256),
		logger:     logger,
	}
}

func bridgeControlChannel() string {
	return platformredis.Key("bridge", "control", "v1")
}

func bridgeOnlineKey(deviceID string) string {
	return platformredis.Key("bridge", "online", deviceID)
}

func bridgeWSNonceKey(replayKey string) string {
	return platformredis.Key("bridge", "ws_nonce", replayKey)
}

// ConsumeConnectNonce 使用 Redis SetNX（无 Redis 时回退进程内带过期表）保证单次 WSS 握手签名/Nonce 不可重放。
func (h *wssHub) ConsumeConnectNonce(ctx context.Context, replayKey string, ttl time.Duration) bool {
	if strings.TrimSpace(replayKey) == "" {
		return false
	}
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	if h.redis != nil {
		opCtx, cancel := kernel.BoundedContext(2 * time.Second)
		if ctx != nil && ctx.Err() == nil {
			opCtx, cancel = context.WithTimeout(ctx, 2*time.Second)
		}
		defer cancel()
		ok, err := h.redis.SetNX(opCtx, bridgeWSNonceKey(replayKey), "1", ttl).Result()
		if err == nil {
			return ok
		}
		// Redis 瞬时异常时降级至本机内存防重放表，避免误放行同副本重放。
	}
	now := time.Now().UTC()
	h.nonceMu.Lock()
	defer h.nonceMu.Unlock()
	for k, exp := range h.seenNonces {
		if now.After(exp) {
			delete(h.seenNonces, k)
		}
	}
	if exp, exists := h.seenNonces[replayKey]; exists && !now.After(exp) {
		return false
	}
	h.seenNonces[replayKey] = now.Add(ttl)
	return true
}

func (h *wssHub) IsConnectedLocal(deviceID string) bool {
	return h.LocalSession(deviceID) != nil
}

func (h *wssHub) LocalSession(deviceID string) *Session {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.sessions[deviceID]
}

func (h *wssHub) ConnectedEpochLocal(deviceID string) int64 {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if sess, ok := h.sessions[deviceID]; ok {
		return sess.Epoch
	}
	return 0
}

// IsDeviceOnline 优先检查本机活跃 WSS 表，未命中时回退查询 Redis 分布式在线租约（45s TTL）。
func (h *wssHub) IsDeviceOnline(ctx context.Context, deviceID string) bool {
	if h.IsConnectedLocal(deviceID) {
		return true
	}
	if h.redis == nil || strings.TrimSpace(deviceID) == "" {
		return false
	}
	opCtx, cancel := kernel.BoundedContext(2 * time.Second)
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			cancel()
			return false
		}
	}
	defer cancel()
	n, err := h.redis.Exists(opCtx, bridgeOnlineKey(deviceID)).Result()
	return err == nil && n > 0
}

func (h *wssHub) RefreshOnlineLease(ctx context.Context, deviceID string, epoch int64) {
	if h.redis == nil || strings.TrimSpace(deviceID) == "" {
		return
	}
	opCtx, cancel := kernel.BoundedContext(2 * time.Second)
	if ctx != nil && ctx.Err() == nil {
		opCtx, cancel = context.WithTimeout(ctx, 2*time.Second)
	}
	defer cancel()
	val := fmt.Sprintf("%s:%d", h.instanceID, epoch)
	_ = h.redis.Set(opCtx, bridgeOnlineKey(deviceID), val, bridgedto.DeviceOnlineLeaseTTL).Err()
}

func (h *wssHub) clearOnlineLeaseIfOwned(deviceID string, epoch int64) {
	if h.redis == nil || strings.TrimSpace(deviceID) == "" {
		return
	}
	// 连接关闭阶段上游请求 ctx 可能已取消，使用短有界后台上下文安全清理本实例租约。
	opCtx, cancel := kernel.BoundedContext(2 * time.Second)
	defer cancel()
	key := bridgeOnlineKey(deviceID)
	expected := fmt.Sprintf("%s:%d", h.instanceID, epoch)
	if cur, err := h.redis.Get(opCtx, key).Result(); err == nil && cur == expected {
		_ = h.redis.Del(opCtx, key).Err()
	}
}

func (h *wssHub) Register(ctx context.Context, deviceID, userID string, epoch int64) *Session {
	sess := &Session{
		DeviceID: deviceID,
		UserID:   userID,
		Epoch:    epoch,
		Out:      make(chan bridgedto.Envelope, 64),
		Done:     make(chan struct{}),
		sentAt:   make(map[string]time.Time),
	}
	h.mu.Lock()
	prev := h.sessions[deviceID]
	h.sessions[deviceID] = sess
	h.mu.Unlock()
	if prev != nil {
		prev.closeDone()
	}
	h.RefreshOnlineLease(ctx, deviceID, epoch)
	return sess
}

func (h *wssHub) Unregister(sess *Session) {
	if sess == nil {
		return
	}
	removed := false
	h.mu.Lock()
	if current, ok := h.sessions[sess.DeviceID]; ok && current == sess {
		delete(h.sessions, sess.DeviceID)
		removed = true
	}
	h.mu.Unlock()
	sess.closeDone()
	if removed {
		h.clearOnlineLeaseIfOwned(sess.DeviceID, sess.Epoch)
	}
}

func (h *wssHub) disconnectLocal(deviceID, reason string) {
	h.mu.Lock()
	sess := h.sessions[deviceID]
	delete(h.sessions, deviceID)
	h.mu.Unlock()
	if sess == nil {
		return
	}
	payload, _ := json.Marshal(bridgedto.DeviceRevokePayload{Reason: reason})
	select {
	case sess.Out <- bridgedto.Envelope{
		Protocol:        bridgedto.ControlProtocolVersion,
		ConnectionEpoch: sess.Epoch,
		MessageID:       bridgesvc.NewPrefixedID(bridgedto.IDPrefixOutbox),
		Type:            bridgedto.MsgDeviceRevoke,
		Payload:         payload,
		IssuedAt:        time.Now().UTC(),
	}:
	default:
	}
	sess.closeDone()
}

// BroadcastRevoke 立即断开本机连接、清理 Redis 在线租约，并通过 Redis 广播通知持有该设备 WSS 的其他副本下发 device.revoke。
func (h *wssHub) BroadcastRevoke(ctx context.Context, deviceID, reason string) {
	h.disconnectLocal(deviceID, reason)
	if h.redis == nil || strings.TrimSpace(deviceID) == "" {
		return
	}
	opCtx, cancel := kernel.BoundedContext(2 * time.Second)
	if ctx != nil && ctx.Err() == nil {
		opCtx, cancel = context.WithTimeout(ctx, 2*time.Second)
	}
	defer cancel()
	_ = h.redis.Del(opCtx, bridgeOnlineKey(deviceID)).Err()
	raw, err := json.Marshal(controlBusMessage{
		Kind:     "device_revoke",
		DeviceID: deviceID,
		Reason:   reason,
		Origin:   h.instanceID,
	})
	if err == nil {
		_ = h.redis.Publish(opCtx, bridgeControlChannel(), raw).Err()
	}
}

func (h *wssHub) SendLocal(deviceID string, env bridgedto.Envelope) bool {
	h.mu.RLock()
	sess := h.sessions[deviceID]
	h.mu.RUnlock()
	if sess == nil {
		return false
	}
	env.ConnectionEpoch = sess.Epoch
	select {
	case sess.Out <- env:
		return true
	default:
		return false
	}
}

func (h *wssHub) NotifyOutbox(ctx context.Context, deviceID string) {
	if strings.TrimSpace(deviceID) == "" {
		return
	}
	select {
	case h.wakeCh <- deviceID:
	default:
	}
	if h.redis == nil {
		return
	}
	opCtx, cancel := kernel.BoundedContext(2 * time.Second)
	if ctx != nil && ctx.Err() == nil {
		opCtx, cancel = context.WithTimeout(ctx, 2*time.Second)
	}
	defer cancel()
	raw, err := json.Marshal(controlBusMessage{
		Kind:     "outbox_wake",
		DeviceID: deviceID,
		Origin:   h.instanceID,
	})
	if err == nil {
		_ = h.redis.Publish(opCtx, bridgeControlChannel(), raw).Err()
	}
}

func (h *wssHub) localDeviceIDs() []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	ids := make([]string, 0, len(h.sessions))
	for id := range h.sessions {
		ids = append(ids, id)
	}
	return ids
}

// OpenSession 递增设备 connection_epoch、注册在线会话、推入首帧 server.hello 并唤醒待发 Outbox。
func (s *Service) OpenSession(ctx context.Context, dev bridgedto.AuthenticatedDevice) (*Session, error) {
	now := time.Now().UTC()
	epoch, err := s.repo.WithContext(ctx).BumpDeviceEpoch(dev.ID, now)
	if err != nil {
		return nil, err
	}
	sess := s.hub.Register(ctx, dev.ID, dev.UserID, epoch)
	helloPayload, _ := json.Marshal(bridgedto.ServerHelloPayload{
		DeviceID:          dev.ID,
		ConnectionEpoch:   epoch,
		HeartbeatInterval: int(bridgedto.DefaultHeartbeatInterval.Seconds()),
		Protocol:          bridgedto.ControlProtocolVersion,
	})
	sess.Out <- bridgedto.Envelope{
		Protocol:        bridgedto.ControlProtocolVersion,
		ConnectionEpoch: epoch,
		MessageID:       bridgesvc.NewPrefixedID(bridgedto.IDPrefixOutbox),
		Type:            bridgedto.MsgServerHello,
		Payload:         helloPayload,
		IssuedAt:        now,
	}
	s.hub.NotifyOutbox(ctx, dev.ID)
	return sess, nil
}

// CloseSession 注销已断开的设备 WSS 会话。
func (s *Service) CloseSession(sess *Session) {
	if s == nil || s.hub == nil {
		return
	}
	s.hub.Unregister(sess)
}

// TouchSessionLease 在服务端心跳周期内刷新 Redis 在线租约 TTL。
func (s *Service) TouchSessionLease(ctx context.Context, sess *Session) {
	if s == nil || s.hub == nil || sess == nil {
		return
	}
	s.hub.RefreshOnlineLease(ctx, sess.DeviceID, sess.Epoch)
}

// RunControlListener 订阅固定频道 mfncanvas:bridge:control:v1（由 bootstrap.Lifecycle.GoWorker 托管），
// 处理跨副本 Outbox 唤醒与 device.revoke 强制踢线；断线自动退避重连，ctx 取消后退出。
func (s *Service) RunControlListener(ctx context.Context) error {
	if s == nil || s.hub == nil || s.hub.redis == nil {
		<-ctx.Done()
		return nil
	}
	channel := bridgeControlChannel()
	for {
		if ctx.Err() != nil {
			return nil
		}
		pubsub := s.hub.redis.Subscribe(ctx, channel)
		if _, err := pubsub.Receive(ctx); err != nil {
			_ = pubsub.Close()
			if ctx.Err() != nil {
				return nil
			}
			s.logger.Warn("bridge control pubsub subscribe failed", "channel", channel, "err", err)
			timer := time.NewTimer(time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil
			case <-timer.C:
			}
			continue
		}
		ch := pubsub.Channel()
		disconnected := false
		for !disconnected {
			select {
			case <-ctx.Done():
				_ = pubsub.Close()
				return nil
			case msg, ok := <-ch:
				if !ok {
					disconnected = true
					break
				}
				if msg == nil || strings.TrimSpace(msg.Payload) == "" {
					continue
				}
				var ctrl controlBusMessage
				if json.Unmarshal([]byte(msg.Payload), &ctrl) != nil || ctrl.DeviceID == "" {
					continue
				}
				if ctrl.Origin != "" && ctrl.Origin == s.hub.instanceID {
					continue
				}
				switch ctrl.Kind {
				case "outbox_wake":
					s.flushOutboxForLocalDevice(ctx, ctrl.DeviceID)
				case "device_revoke":
					s.hub.disconnectLocal(ctrl.DeviceID, ctrl.Reason)
				}
			}
		}
		_ = pubsub.Close()
	}
}

// RunSweepWorker 驱动本机 Outbox 即时刷出与 5s 周期咨询锁全局巡检（由 bootstrap.Lifecycle.GoWorker 托管）。
func (s *Service) RunSweepWorker(ctx context.Context) error {
	if s == nil || s.hub == nil {
		<-ctx.Done()
		return nil
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case deviceID := <-s.hub.wakeCh:
			s.flushOutboxForLocalDevice(ctx, deviceID)
		case <-ticker.C:
			for _, devID := range s.hub.localDeviceIDs() {
				s.flushOutboxForLocalDevice(ctx, devID)
			}
			if s.repo == nil || s.repo.DB() == nil {
				continue
			}
			_, lockErr := database.TryWithAdvisoryLock(ctx, s.repo.DB(), "bridge-sweep", func(lockCtx context.Context) error {
				s.runClusterSweep(lockCtx, time.Now().UTC())
				return nil
			})
			if lockErr != nil && ctx.Err() == nil {
				s.logger.Warn("bridge sweep advisory lock failed", "err", lockErr)
			}
		}
	}
}

func (s *Service) flushOutboxForLocalDevice(ctx context.Context, deviceID string) {
	sess := s.hub.LocalSession(deviceID)
	if sess == nil {
		return
	}
	sess.flushMu.Lock()
	defer sess.flushMu.Unlock()
	if s.hub.LocalSession(deviceID) != sess {
		return
	}
	repo := s.repo.WithContext(ctx)
	rows, err := repo.PendingOutbox(deviceID, 20)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.Warn("bridge outbox load failed", "deviceId", deviceID, "err", err)
		}
		return
	}
	now := time.Now().UTC()
	activeIDs := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		activeIDs[row.ID] = struct{}{}
		if row.ExpiresAt != nil && now.After(*row.ExpiresAt) && row.MessageType == bridgedto.MsgJobStartPermit {
			_ = repo.AckOutboxByID(row.ID, deviceID, now)
			delete(sess.sentAt, row.ID)
			s.markStartPermitExpired(ctx, row.JobID, row.AttemptID, now)
			continue
		}
		// 同一活跃 WSS 会话内对未 Ack 控制帧执行 10s 重传退避；断线重连生成新 Session 时立即补发。
		if lastSent, ok := sess.sentAt[row.ID]; ok && now.Sub(lastSent) < 10*time.Second {
			continue
		}
		env := bridgedto.Envelope{
			Protocol:  bridgedto.ControlProtocolVersion,
			MessageID: row.ID,
			Type:      row.MessageType,
			Payload:   json.RawMessage(row.PayloadJSON),
			IssuedAt:  row.CreatedAt,
			ExpiresAt: row.ExpiresAt,
		}
		if s.hub.SendLocal(deviceID, env) {
			sess.sentAt[row.ID] = now
			_ = repo.MarkOutboxDelivered(row.ID, now)
			if row.MessageType == bridgedto.MsgJobCancel {
				_ = repo.AckOutboxByID(row.ID, deviceID, now)
				delete(sess.sentAt, row.ID)
			}
		}
	}
	for id := range sess.sentAt {
		if _, alive := activeIDs[id]; !alive {
			delete(sess.sentAt, id)
		}
	}
}

func (s *Service) markStartPermitExpired(ctx context.Context, jobID, attemptID string, now time.Time) {
	_ = s.repo.Transaction(ctx, func(tx *bridgerepo.Store) error {
		job, err := tx.JobByID(jobID)
		if err != nil || job.ExecutionPhase != bridgedto.PhaseStartAuthorized {
			return err
		}
		if err := tx.UpdateJobFields(jobID, map[string]any{
			"reconcile_state": bridgedto.ReconcileReconciling,
			"updated_at":      now,
		}); err != nil {
			return err
		}
		if err := tx.UpdateAttemptFields(attemptID, map[string]any{
			"reconcile_state": bridgedto.ReconcileReconciling,
			"updated_at":      now,
		}); err != nil {
			return err
		}
		return tx.AppendJobEvent(job.ID, job.UserID, attemptID, "permit_expired_reconciling", map[string]any{
			"message": "启动许可窗口到期且尚未收到回执，任务进入待核对状态（不会自动重跑）",
		}, now)
	})
}

func (s *Service) runClusterSweep(ctx context.Context, now time.Time) {
	repo := s.repo.WithContext(ctx)
	if queuedDevs, err := repo.QueuedDeviceIDs(100); err == nil {
		for _, id := range queuedDevs {
			s.drainQueuedJobsForDevice(ctx, id)
		}
	}
	if outboxDevs, err := repo.PendingOutboxDevices(100); err == nil {
		for _, id := range outboxDevs {
			if s.hub.IsConnectedLocal(id) {
				s.flushOutboxForLocalDevice(ctx, id)
			} else if s.hub.IsDeviceOnline(ctx, id) {
				s.hub.NotifyOutbox(ctx, id)
			}
		}
	}
	if expired, err := repo.ExpiredElevationJobs(now, 50); err == nil {
		for _, job := range expired {
			_ = s.repo.Transaction(ctx, func(tx *bridgerepo.Store) error {
				affected, err := tx.UpdateJobWherePhase(job.ID, bridgedto.PhaseAwaitingLocalElevation, map[string]any{
					"execution_phase": bridgedto.PhaseRejected,
					"error_reason":    bridgedto.ReasonElevationTimeout,
					"error_message":   "等待本机提权确认超时，任务已安全拒绝（未执行任何操作）",
					"completed_at":    now,
					"updated_at":      now,
				})
				if err != nil || affected == 0 {
					return err
				}
				if err := tx.UpdateAttemptFields(job.ActiveAttemptID, map[string]any{
					"execution_phase": bridgedto.PhaseRejected,
					"finished_at":     now,
					"updated_at":      now,
				}); err != nil {
					return err
				}
				return tx.AppendJobEvent(job.ID, job.UserID, job.ActiveAttemptID, "elevation_timeout", map[string]any{
					"reason": bridgedto.ReasonElevationTimeout,
				}, now)
			})
		}
	}
	stale, err := repo.StaleJobsForReconcile(now.Add(-bridgedto.OfflineAfter), 50)
	if err != nil {
		s.logger.Warn("bridge stale job reconcile query failed", "err", err)
		return
	}
	for _, job := range stale {
		if s.hub.IsDeviceOnline(ctx, job.DeviceID) {
			continue
		}
		_ = s.repo.Transaction(ctx, func(tx *bridgerepo.Store) error {
			affected, err := tx.UpdateJobWhereReconcile(job.ID, bridgedto.ReconcileObserved, map[string]any{
				"reconcile_state": bridgedto.ReconcileReconciling,
				"updated_at":      now,
			})
			if err != nil || affected == 0 {
				return err
			}
			if err := tx.UpdateAttemptFields(job.ActiveAttemptID, map[string]any{
				"reconcile_state": bridgedto.ReconcileReconciling,
				"updated_at":      now,
			}); err != nil {
				return err
			}
			return tx.AppendJobEvent(job.ID, job.UserID, job.ActiveAttemptID, "device_lost_reconciling", map[string]any{
				"message": "设备失联，任务结果待重连核对（不会自动重跑）",
			}, now)
		})
	}

	// 长期停留在 reconciling 且设备仍未重连的 post-permit 任务自动 CAS 升级为 outcome_unknown，
	// 解除人工核对（ReconcileJob）的 409 状态死锁。
	staleReconciling, err := repo.StaleReconcilingJobs(now.Add(-2*time.Minute), 50)
	if err != nil {
		s.logger.Warn("bridge stale reconciling escalate query failed", "err", err)
		return
	}
	for _, job := range staleReconciling {
		if s.hub.IsDeviceOnline(ctx, job.DeviceID) {
			continue
		}
		_ = s.repo.Transaction(ctx, func(tx *bridgerepo.Store) error {
			affected, err := tx.UpdateJobWhereReconcile(job.ID, bridgedto.ReconcileReconciling, map[string]any{
				"reconcile_state": bridgedto.ReconcileOutcomeUnknown,
				"updated_at":      now,
			})
			if err != nil || affected == 0 {
				return err
			}
			if err := tx.UpdateAttemptFields(job.ActiveAttemptID, map[string]any{
				"reconcile_state": bridgedto.ReconcileOutcomeUnknown,
				"updated_at":      now,
			}); err != nil {
				return err
			}
			return tx.AppendJobEvent(job.ID, job.UserID, job.ActiveAttemptID, "reconciling_escalated_unknown", map[string]any{
				"message": "设备持续失联超过对账宽限期，任务已自动升级为结果未知，支持人工核对收敛",
			}, now)
		})
	}
}
