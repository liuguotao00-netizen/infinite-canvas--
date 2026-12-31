package application

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func TestDirectTextSameChannelKeyFailoverAndAffinity(t *testing.T) {
	var (
		mu             sync.Mutex
		seenAuth       []string
		reportedKeyIDs []string
		boundKeyID     string
		boundAffinity  string
	)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		mu.Lock()
		seenAuth = append(seenAuth, auth)
		mu.Unlock()
		if auth == "Bearer sk-fail-key-1" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"rate limit on key 1"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"chatcmpl-k2","choices":[{"index":0,"message":{"role":"assistant","content":"ok-from-key-2"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`))
	}))
	defer upstream.Close()

	h := newDirectTextTestHarness(t, false, []directTestRouteSpec{
		{
			logicalModelID: "lm-key-1",
			logicalCode:    "gpt-test",
			pricePolicy:    "channel",
			routeID:        "route-k1",
			channelID:      "ch-1",
			channelName:    "multi-key-ch",
			channelModelID: "cm-1",
			modelKey:       "gpt-test",
			baseURL:        upstream.URL,
			enabled:        true,
		},
	}, nil, nil)
	h.svc.deps.Channels.AcquireModelChannel = func(_ context.Context, _ *gorm.DB, id string, opts channelssvc.KeySelectOptions) (channelsdto.ChannelRuntime, bool, error) {
		excluded := map[string]bool{}
		for _, k := range opts.ExcludeKeyIDs {
			excluded[k] = true
		}
		if !excluded["key-1"] {
			return channelsdto.ChannelRuntime{
				ID: id, APIFormat: "openai", Name: "multi-key-ch", BaseURL: upstream.URL,
				APIKey: "sk-fail-key-1", SelectedKeyID: "key-1", SelectedKeyMasked: "sk-fai...ey-1", Enabled: true,
			}, true, nil
		}
		if !excluded["key-2"] {
			return channelsdto.ChannelRuntime{
				ID: id, APIFormat: "openai", Name: "multi-key-ch", BaseURL: upstream.URL,
				APIKey: "sk-ok-key-2", SelectedKeyID: "key-2", SelectedKeyMasked: "sk-ok-...ey-2", Enabled: true,
			}, true, nil
		}
		return channelsdto.ChannelRuntime{}, false, nil
	}
	h.svc.deps.Channels.RecordRouteUpstreamFailureWithKey = func(_ context.Context, _, _, keyID string, _ int, _ string, _ time.Duration) {
		mu.Lock()
		reportedKeyIDs = append(reportedKeyIDs, keyID)
		mu.Unlock()
	}
	h.svc.deps.Channels.RecordChannelKeySuccess = func(_ context.Context, _, affinityKey, keyID string, _ bool) {
		mu.Lock()
		boundAffinity = affinityKey
		boundKeyID = keyID
		mu.Unlock()
	}

	res, err := h.svc.ExecuteDirectTextStep(context.Background(), Actor{ID: "u-direct-1", Role: "user"}, generationdto.DirectTextStepRequest{
		IdempotencyKey: "idem-key-failover-1",
		LogicalModelID: "lm-key-1",
		Model:          "gpt-test",
		Prompt:         "hello",
		PromptCacheKey: "conv-session-42",
	}, nil)
	if err != nil {
		t.Fatalf("ExecuteDirectTextStep failed: %v", err)
	}
	if res == nil || strings.TrimSpace(res.Text) != "ok-from-key-2" {
		t.Fatalf("unexpected direct text result: %+v", res)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(seenAuth) != 2 || seenAuth[0] != "Bearer sk-fail-key-1" || seenAuth[1] != "Bearer sk-ok-key-2" {
		t.Fatalf("expected key-1 then key-2, got %v", seenAuth)
	}
	if len(reportedKeyIDs) != 1 || reportedKeyIDs[0] != "key-1" {
		t.Fatalf("expected key-1 failure reported, got %v", reportedKeyIDs)
	}
	if boundKeyID != "key-2" || boundAffinity != "conv-session-42" {
		t.Fatalf("expected affinity bound to key-2 / conv-session-42, got key=%q affinity=%q", boundKeyID, boundAffinity)
	}
}

func TestAsyncTaskKeySwitchAndRouteSwitchClearsOldChannelKey(t *testing.T) {
	db := openTestStore(t)
	now := time.Now().UTC()
	inputRaw, _ := json.Marshal(map[string]any{
		"_exec": map[string]any{
			"channelId": "ch-a",
			"modelKey":  "m-a",
			"mode":      "image",
		},
		"config": map[string]any{
			"channelId":      "ch-a",
			"model":          "m-a",
			"promptCacheKey": "sess-async-1",
		},
	})
	task := &generationmodel.Task{
		ID:                    "task-key-switch-1",
		UserID:                "u-1",
		IdempotencyKey:        "idem-async-1",
		RequestHash:           "hash-1",
		ExecutionKind:         generationdto.ExecutionKindStandard,
		Type:                  "canvas_image",
		Status:                taskstate.TaskStatusRunning,
		LeaseOwner:            "worker-1",
		RouteID:               "route-a",
		ChannelModelID:        "cm-a",
		ChannelKeyID:          "key-a1",
		ProviderDispatchState: generationdto.ProviderDispatchPending,
		InputJSON:             string(inputRaw),
		CreatedAt:             now,
		UpdatedAt:             now,
	}
	if err := db.Create(task).Error; err != nil {
		t.Fatalf("seed task: %v", err)
	}

	var seenPinned []string
	svc := New(db, Deps{
		Channels: ChannelDeps{
			AcquireModelChannel: func(_ context.Context, _ *gorm.DB, id string, opts channelssvc.KeySelectOptions) (channelsdto.ChannelRuntime, bool, error) {
				if opts.PinnedKeyID != "" {
					seenPinned = append(seenPinned, opts.PinnedKeyID)
					return channelsdto.ChannelRuntime{ID: id, APIKey: "sk-pinned-" + opts.PinnedKeyID, SelectedKeyID: opts.PinnedKeyID, Enabled: true}, true, nil
				}
				excluded := map[string]bool{}
				for _, k := range opts.ExcludeKeyIDs {
					excluded[k] = true
				}
				if !excluded["key-a2"] {
					return channelsdto.ChannelRuntime{ID: id, APIKey: "sk-a2", SelectedKeyID: "key-a2", Enabled: true}, true, nil
				}
				return channelsdto.ChannelRuntime{}, false, nil
			},
			GetChannelModel: func(_ *gorm.DB, channelID, modelKey string) (ChannelModel, bool, error) {
				return ChannelModel{ID: "cm-a", ChannelID: channelID, ModelKey: modelKey, Enabled: true}, true, nil
			},
		},
	})

	dtoTask := generationdto.Task(*task)

	// 1. 异步任务已有 ChannelKeyID=key-a1 时，resolveUnifiedTaskChannel 严格传 PinnedKeyID=key-a1。
	exec := generationsvc.ParseTaskExecEnvelope(dtoTask.InputJSON)
	pinnedCh, _, err := svc.resolveUnifiedTaskChannel(context.Background(), dtoTask.UserID, generationsvc.ParseTaskInputMap(dtoTask.InputJSON), exec, dtoTask.ChannelKeyID)
	if err != nil || pinnedCh.SelectedKeyID != "key-a1" || len(seenPinned) != 1 || seenPinned[0] != "key-a1" {
		t.Fatalf("expected pinned key-a1, got ch=%+v pinned=%v err=%v", pinnedCh, seenPinned, err)
	}

	// 2. 同渠道无感换 Key：排除 key-a1 后原地更新 tasks.channel_key_id = key-a2。
	if !svc.trySwitchTaskChannelKey(context.Background(), &dtoTask, "worker-1", map[string]bool{"key-a1": true}) {
		t.Fatal("expected same-channel key switch to succeed")
	}
	if dtoTask.ChannelKeyID != "key-a2" {
		t.Fatalf("in-memory task.ChannelKeyID = %q, want key-a2", dtoTask.ChannelKeyID)
	}

	// 3. 跨渠道切线事务：自动清空旧 channel_key_id 并在 route_attempts 记录失败的 key-a2。
	var updated *generationdto.Task
	err = db.Transaction(func(tx *gorm.DB) error {
		var swErr error
		updated, swErr = generationrepository.NewStore(tx).SwitchTaskRouteInTx(tx, dtoTask.ID, generationrepository.TaskRouteSwitch{
			Owner:           "worker-1",
			ExpectedRouteID: "route-a",
			RouteID:         "route-b",
			ChannelModelID:  "cm-b",
			InputJSON:       dtoTask.InputJSON,
			SubmitKey:       "submit-2",
			Attempt: &generationmodel.RouteAttempt{
				RouteID:        "route-a",
				ChannelModelID: "cm-a",
				ChannelID:      "ch-a",
				ChannelKeyID:   dtoTask.ChannelKeyID,
				Status:         "failed",
				DispatchState:  "rejected_no_job",
			},
		})
		return swErr
	})
	if err != nil {
		t.Fatalf("SwitchTaskRouteInTx failed: %v", err)
	}
	if updated.ChannelKeyID != "" {
		t.Fatalf("expected channel_key_id cleared after cross-channel route switch, got %q", updated.ChannelKeyID)
	}
	var attempt generationmodel.RouteAttempt
	if err := db.Where("task_id = ?", dtoTask.ID).First(&attempt).Error; err != nil {
		t.Fatalf("query route_attempts: %v", err)
	}
	if attempt.ChannelKeyID != "key-a2" {
		t.Fatalf("route_attempts.channel_key_id = %q, want key-a2", attempt.ChannelKeyID)
	}
}
