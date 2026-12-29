package agentadapters

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"

	"mfncanvas/internal/modules/agent/runtime"
	"mfncanvas/internal/platform/outbound"
	platformredis "mfncanvas/internal/platform/redis"
)

const (
	defaultRemoteCancelGrace  = 5 * time.Second
	agentCancelReconnectDelay = time.Second
	agentCancelPublishTimeout = 2 * time.Second
)

func agentCancelChannel() string {
	return platformredis.Key("agent", "cancel", "v1")
}

// RemoteRunner 将单次 Agent Run 委托给独立的 agent-runner HTTP 服务。
// 远端调用失败绝不回退到本地内嵌 Node 进程，避免同一步被重复执行或重复计费。
type RemoteRunner struct {
	endpoint    string
	token       string
	client      *http.Client
	logger      *slog.Logger
	cancelGrace time.Duration

	mu       sync.Mutex
	redis    *redis.Client
	starting map[string]context.CancelFunc
	active   map[string]*remoteSession
}

// SetRedisClient 注入多实例共享 Redis 客户端，启用跨实例 Agent Run 取消广播。
func (r *RemoteRunner) SetRedisClient(client *redis.Client) *RemoteRunner {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	r.redis = client
	r.mu.Unlock()
	return r
}

// WithRedis 链式注入多实例共享 Redis 客户端（与 SetRedisClient 等价）。
func (r *RemoteRunner) WithRedis(client *redis.Client) *RemoteRunner {
	return r.SetRedisClient(client)
}

// NewRemoteRunner 创建独立 agent-runner 客户端适配器。
func NewRemoteRunner(endpoint, token string, logger *slog.Logger) *RemoteRunner {
	if logger == nil {
		logger = slog.Default()
	}
	return &RemoteRunner{
		endpoint:    strings.TrimRight(strings.TrimSpace(endpoint), "/"),
		token:       strings.TrimSpace(token),
		client:      outbound.NewInternalServiceClient(),
		logger:      logger,
		cancelGrace: defaultRemoteCancelGrace,
		starting:    map[string]context.CancelFunc{},
		active:      map[string]*remoteSession{},
	}
}

type remoteSession struct {
	runID        string
	runner       *RemoteRunner
	cancelGrace  time.Duration
	events       chan runtime.NDJSONLine
	done         chan struct{}
	err          error
	once         sync.Once
	closeOnce    sync.Once
	cancelling   atomic.Bool
	cancelStream context.CancelFunc
}

func (s *remoteSession) closeChannels() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
		close(s.events)
		close(s.done)
	})
}

func (s *remoteSession) Events() <-chan runtime.NDJSONLine { return s.events }
func (s *remoteSession) PID() int                          { return 0 }

func (s *remoteSession) Wait() error {
	<-s.done
	return s.err
}

// Cancel 先调用远端显式取消接口通知子进程优雅 SIGTERM 收尾，等待短窗读取原 NDJSON 流末行快照至 EOF 后再取消 HTTP ctx，
// 与本地 ProcessRunner 的保末行快照契约完全对齐。
func (s *remoteSession) Cancel() {
	if s == nil {
		return
	}
	s.once.Do(func() {
		s.cancelling.Store(true)
		go s.gracefulCancel()
	})
}

func (s *remoteSession) gracefulCancel() {
	select {
	case <-s.done:
		return
	default:
	}
	grace := s.cancelGrace
	if grace <= 0 {
		grace = defaultRemoteCancelGrace
	}
	if s.runner == nil || !s.runner.requestRemoteCancel(s.runID, grace) {
		if s.cancelStream != nil {
			s.cancelStream()
		}
		return
	}
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-s.done:
		return
	case <-timer.C:
		if s.cancelStream != nil {
			s.cancelStream()
		}
	}
}

func (r *RemoteRunner) requestRemoteCancel(runID string, grace time.Duration) bool {
	runID = strings.TrimSpace(runID)
	if r == nil || r.endpoint == "" || runID == "" {
		return false
	}
	rpcTimeout := 2 * time.Second
	if grace > 0 && grace < rpcTimeout {
		rpcTimeout = grace
	}
	ctx, cancel := context.WithTimeout(context.Background(), rpcTimeout)
	defer cancel()
	endpoint := r.endpoint + "/v1/runs/" + url.PathEscape(runID) + "/cancel"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	if err != nil {
		return false
	}
	httpReq.Header.Set("Authorization", "Bearer "+r.token)
	resp, err := r.client.Do(httpReq)
	if err != nil {
		r.logger.Warn("remote agent runner graceful cancel request failed", "run_id", runID, "err", err)
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return false
	}
	var payload struct {
		OK        bool `json:"ok"`
		Cancelled bool `json:"cancelled"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&payload); err != nil {
		return false
	}
	return payload.OK && payload.Cancelled
}

// ActiveSession 返回本实例当前跟踪的远端执行会话。
func (r *RemoteRunner) ActiveSession(runID string) (runtime.Session, bool) {
	runID = strings.TrimSpace(runID)
	if r == nil || runID == "" {
		return nil, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	sess, ok := r.active[runID]
	if !ok {
		return nil, false
	}
	return sess, true
}

// CancelRunRemote 支持多实例场景下立即取消指定 Agent Run：
//  1. 先查本机 active[runID] 或 starting[runID]，命中则立即触发本机取消；
//  2. 若本机未命中（Run 在其他实例运行）：
//     - 若配置了 Redis，向 platformredis.Key("agent", "cancel", "v1") 发布 runID 广播唤醒持有流连接的实例立即取消；
//     - 同时保底直接向 r.endpoint + "/v1/runs/" + runID + "/cancel" 发送优雅取消请求。
func (r *RemoteRunner) CancelRunRemote(runID string) bool {
	if r == nil {
		return false
	}
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return false
	}
	r.mu.Lock()
	sess, ok := r.active[runID]
	cancelStarting := r.starting[runID]
	redisClient := r.redis
	grace := r.cancelGrace
	r.mu.Unlock()
	if ok && sess != nil {
		sess.Cancel()
		return true
	}
	if cancelStarting != nil {
		cancelStarting()
		return true
	}
	triggered := false
	if redisClient != nil {
		pubCtx, cancel := context.WithTimeout(context.Background(), agentCancelPublishTimeout)
		if err := redisClient.Publish(pubCtx, agentCancelChannel(), runID).Err(); err != nil {
			r.logger.Warn("remote agent runner publish cross-instance cancel failed", "run_id", runID, "err", err)
		} else {
			triggered = true
		}
		cancel()
	}
	if r.requestRemoteCancel(runID, grace) {
		triggered = true
	}
	return triggered
}

// RunCancelListener 监听跨实例取消广播频道 platformredis.Key("agent", "cancel", "v1")，
// 收到本机活跃 runID 时立即调用 sess.Cancel()；断线自动退避重连，ctx 取消后退出。
func (r *RemoteRunner) RunCancelListener(ctx context.Context, client *redis.Client) error {
	if r == nil {
		<-ctx.Done()
		return nil
	}
	r.mu.Lock()
	if client == nil {
		client = r.redis
	} else if r.redis == nil {
		r.redis = client
	}
	r.mu.Unlock()
	if client == nil {
		<-ctx.Done()
		return nil
	}
	for {
		if ctx.Err() != nil {
			return nil
		}
		channel := agentCancelChannel()
		pubsub := client.Subscribe(ctx, channel)
		if _, err := pubsub.Receive(ctx); err != nil {
			_ = pubsub.Close()
			if ctx.Err() != nil {
				return nil
			}
			r.logger.Warn("remote agent runner cancel listener subscribe failed", "channel", channel, "err", err)
			if !waitRemoteCancelReconnect(ctx, agentCancelReconnectDelay) {
				return nil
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
				if msg == nil {
					continue
				}
				runID := strings.TrimSpace(msg.Payload)
				if runID == "" {
					continue
				}
				if sess, exists := r.ActiveSession(runID); exists && sess != nil {
					sess.Cancel()
				}
			}
		}
		_ = pubsub.Close()
		if ctx.Err() != nil {
			return nil
		}
		r.logger.Warn("remote agent runner cancel listener channel closed; reconnecting", "channel", channel)
		if !waitRemoteCancelReconnect(ctx, agentCancelReconnectDelay) {
			return nil
		}
	}
}

func waitRemoteCancelReconnect(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// StartSession 向 agent-runner 发起 POST /v1/runs 并持续读取流式 NDJSON。
// 建连阶段仅挂载 starting 占位取消句柄，收到 HTTP 200 并启动读流协程后才挂载 active，
// 避免启动失败暴露半初始化会话或泄漏取消观察协程。
func (r *RemoteRunner) StartSession(ctx context.Context, req runtime.Request) (runtime.Session, error) {
	runID := strings.TrimSpace(req.RunID)
	if runID == "" {
		return nil, errors.New("runId 不能为空")
	}
	if r.endpoint == "" {
		return nil, errors.New("AGENT_RUNNER_URL 未配置")
	}
	if len(r.token) < 32 {
		return nil, errors.New("AGENT_RUNNER_TOKEN 长度必须不少于 32 个字符")
	}
	req.RunID = runID

	// streamCtx 控制底层 HTTP 响应流：建连阶段取消直接中止请求；建连后取消优先经 POST /v1/runs/:id/cancel 保末行快照，超时或失败再断流。
	streamCtx, cancelStream := context.WithCancel(context.Background())
	r.mu.Lock()
	if r.starting == nil {
		r.starting = map[string]context.CancelFunc{}
	}
	if r.active == nil {
		r.active = map[string]*remoteSession{}
	}
	if _, exists := r.active[runID]; exists {
		r.mu.Unlock()
		cancelStream()
		return nil, errors.New("同一 Run 已存在活跃远端执行会话")
	}
	if _, exists := r.starting[runID]; exists {
		r.mu.Unlock()
		cancelStream()
		return nil, errors.New("同一 Run 正在建立远端执行会话")
	}
	grace := r.cancelGrace
	if grace <= 0 {
		grace = defaultRemoteCancelGrace
	}
	r.starting[runID] = cancelStream
	r.mu.Unlock()

	stopStartingWatch := context.AfterFunc(ctx, cancelStream)
	cleanupStarting := func() {
		stopStartingWatch()
		r.mu.Lock()
		delete(r.starting, runID)
		r.mu.Unlock()
		cancelStream()
	}

	payload, err := json.Marshal(req)
	if err != nil {
		cleanupStarting()
		return nil, fmt.Errorf("编码远端 Agent 请求失败: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(streamCtx, http.MethodPost, r.endpoint+"/v1/runs", bytes.NewReader(payload))
	if err != nil {
		cleanupStarting()
		return nil, fmt.Errorf("构造远端 Agent 请求失败: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+r.token)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := r.client.Do(httpReq)
	if err != nil {
		cleanupStarting()
		return nil, fmt.Errorf("调用 agent-runner 失败: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		cleanupStarting()
		return nil, fmt.Errorf("agent-runner 返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}

	stopStartingWatch()
	sess := &remoteSession{
		runID:        runID,
		runner:       r,
		cancelGrace:  grace,
		events:       make(chan runtime.NDJSONLine, 256),
		done:         make(chan struct{}),
		cancelStream: cancelStream,
	}
	r.mu.Lock()
	delete(r.starting, runID)
	r.active[runID] = sess
	r.mu.Unlock()

	stopActiveWatch := context.AfterFunc(ctx, func() {
		sess.Cancel()
	})
	if ctx.Err() != nil || streamCtx.Err() != nil {
		sess.Cancel()
	}

	go func() {
		defer func() {
			stopActiveWatch()
			_ = resp.Body.Close()
			r.mu.Lock()
			if r.active[runID] == sess {
				delete(r.active, runID)
			}
			r.mu.Unlock()
			cancelStream()
			sess.closeChannels()
		}()
		readErr := runtime.ReadNDJSON(resp.Body, func(line runtime.NDJSONLine) {
			// 优先送入有界通道，避免丢弃远端 SIGTERM 收尾刷出的末行快照/错误。
			select {
			case sess.events <- line:
				return
			default:
			}
			select {
			case sess.events <- line:
			case <-streamCtx.Done():
			}
		})
		if readErr != nil && streamCtx.Err() == nil && !sess.cancelling.Load() {
			sess.err = fmt.Errorf("读取 agent-runner 输出失败: %w", readErr)
			r.logger.Warn("remote agent runner stream read failed", "run_id", runID, "err", readErr)
		}
	}()

	return sess, nil
}

// CheckHealth 探测独立 agent-runner 的 /healthz 就绪状态（由 /readyz 短超时调用）。
func (r *RemoteRunner) CheckHealth(ctx context.Context) error {
	if r == nil || r.endpoint == "" {
		return errors.New("AGENT_RUNNER_URL 未配置")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.endpoint+"/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("agent-runner 健康检查失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("agent-runner 健康检查返回 HTTP %d", resp.StatusCode)
	}
	var payload struct {
		OK bool `json:"ok"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&payload); err != nil {
		return fmt.Errorf("解析 agent-runner 健康检查响应失败: %w", err)
	}
	if !payload.OK {
		return errors.New("agent-runner 未就绪")
	}
	return nil
}

// Shutdown 取消当前全部建连中与活跃远端流，远端 agent-runner 检测到连接关闭后立即终止对应子进程。
func (r *RemoteRunner) Shutdown() {
	r.mu.Lock()
	startingCancels := make([]context.CancelFunc, 0, len(r.starting))
	for _, cancelFn := range r.starting {
		if cancelFn != nil {
			startingCancels = append(startingCancels, cancelFn)
		}
	}
	sessions := make([]*remoteSession, 0, len(r.active))
	for _, sess := range r.active {
		sessions = append(sessions, sess)
	}
	r.mu.Unlock()
	for _, cancelFn := range startingCancels {
		cancelFn()
	}
	for _, sess := range sessions {
		sess.Cancel()
	}
}
