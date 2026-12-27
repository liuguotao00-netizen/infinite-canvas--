package application

import (
	"context"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	workflowsservice "mfncanvas/internal/modules/workflows/service"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func TestPollRunningHubTaskTransientStatusesNotTerminal(t *testing.T) {
	for _, status := range []int{
		http.StatusUnauthorized,
		http.StatusForbidden,
		http.StatusRequestTimeout,
		http.StatusConflict,
		http.StatusTooEarly,
		http.StatusTooManyRequests,
		http.StatusInternalServerError,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"msg":"transient"}`))
		}))
		svc := New(nil, Deps{SafeProxyHTTPClient: server.Client})
		capture := &LogEntry{}
		_, _, err := svc.PollRunningHubTask(context.Background(), channelsdto.ChannelRuntime{
			BaseURL: server.URL,
			APIKey:  "k-test",
		}, "rh-task-1", capture)
		server.Close()
		if err == nil {
			t.Fatalf("status %d expected error, got nil", status)
		}
		if errors.Is(err, workflowsservice.ErrRunningHubTaskTerminal) {
			t.Fatalf("status %d must NOT be classified as ErrRunningHubTaskTerminal (would auto-refund), got %v", status, err)
		}
	}

	for _, status := range []int{http.StatusBadRequest, http.StatusNotFound} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"msg":"not found"}`))
		}))
		svc := New(nil, Deps{SafeProxyHTTPClient: server.Client})
		capture := &LogEntry{}
		_, _, err := svc.PollRunningHubTask(context.Background(), channelsdto.ChannelRuntime{
			BaseURL: server.URL,
			APIKey:  "k-test",
		}, "rh-task-2", capture)
		server.Close()
		if !errors.Is(err, workflowsservice.ErrRunningHubTaskTerminal) {
			t.Fatalf("status %d expected ErrRunningHubTaskTerminal, got %v", status, err)
		}
	}
}

// HIGH-03：RunningHub 上游已返回 code == 0（已成功扣费）但产物为空或产物 URL 解析失败时，
// 严禁包装 ErrRunningHubTaskTerminal 触发静默退款，必须返回 ErrRunningHubResultUncertain，
// 由 GetWorkflowTask / QueryBillingTask 按 unknown 收敛为任务 failed + 账单 uncertain。
func TestPollRunningHubTaskCodeZeroEmptyOrInvalidOutputGoesUncertain(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{
			name: "code=0 空产物列表",
			body: `{"code":0,"msg":"success","data":[]}`,
		},
		{
			name: "code=0 非法不可解析产物 URL",
			body: `{"code":0,"msg":"success","data":[{"fileUrl":"http://[::1:bad"}]}`,
		},
	}

	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()

			channel := channelsdto.ChannelRuntime{
				ID:      "ch-rh-uncertain",
				Name:    "RH",
				BaseURL: server.URL,
				APIKey:  "k-test",
				Enabled: true,
			}

			// 1. PollRunningHubTask 返回 ErrRunningHubResultUncertain 且绝不是 ErrRunningHubTaskTerminal。
			pollSvc := New(nil, Deps{SafeProxyHTTPClient: server.Client})
			_, done, pollErr := pollSvc.PollRunningHubTask(context.Background(), channel, "rh-up-1", nil)
			if done {
				t.Fatal("invalid/empty output must not be reported done=true")
			}
			if !errors.Is(pollErr, workflowsservice.ErrRunningHubResultUncertain) {
				t.Fatalf("pollErr = %v, want ErrRunningHubResultUncertain", pollErr)
			}
			if errors.Is(pollErr, workflowsservice.ErrRunningHubTaskTerminal) {
				t.Fatalf("pollErr = %v must NOT wrap ErrRunningHubTaskTerminal", pollErr)
			}

			// 2. GetWorkflowTask 捕获 ErrRunningHubResultUncertain 后落 failed + dispatch=unknown + 账单 uncertain（Review=true）。
			store := testdb.OpenTestDB(t)
			var outcomes []WorkflowBillingOutcome
			svc := New(store, Deps{
				SafeProxyHTTPClient: server.Client,
				LoadSystemChannels: func(*gorm.DB) ([]channelsdto.ChannelRuntime, error) {
					return []channelsdto.ChannelRuntime{channel}, nil
				},
				FinalizeTaskOutcomeInTx: func(_ *gorm.DB, _ string, outcome WorkflowBillingOutcome) error {
					outcomes = append(outcomes, outcome)
					return nil
				},
			})
			taskID := "wf-rh-uncertain-" + string(rune('a'+index))
			if err := generationsvc.CreateWorkflowTaskRecord(store, generationsvc.WorkflowTaskRecord{
				ID:                    taskID,
				UserID:                "u1",
				IdempotencyKey:        "idem-" + taskID,
				RequestHash:           "hash-" + taskID,
				ExecutionKind:         "workflow",
				ProviderSubmitKey:     taskID,
				ProviderDispatchState: taskstate.DispatchAccepted,
				ProviderRequestID:     "rh-up-" + taskID,
				Type:                  "canvas_image",
				Status:                string(taskstate.TaskStatusRunning),
				Provider:              taskstate.WorkflowProviderRunningHub,
				Model:                 "wf-model",
				BillingOrderID:        "order-" + taskID,
				InputJSON:             `{"_exec":{"channelId":"ch-rh-uncertain","channelName":"RH"}}`,
				RouteRun:              1,
				CreatedAt:             time.Now(),
			}); err != nil {
				t.Fatal(err)
			}

			// 只读查单 QueryBillingTask 也不得将其判为可退款的 UpstreamFailed。
			queryRes, err := svc.QueryBillingTask(context.Background(), queryRequestForWorkflow(taskID, "u1"))
			if err != nil {
				t.Fatalf("QueryBillingTask: %v", err)
			}
			if queryRes.Kind != generationsvc.TaskQueryTerminal || queryRes.Status != string(taskstate.TaskStatusFailed) || queryRes.Evidence.UpstreamFailed || !queryRes.Evidence.ResultPersistenceFailed {
				t.Fatalf("QueryBillingTask = %+v, want failed + uncertain/resultPersistenceFailed without upstreamFailed", queryRes)
			}

			result, err := svc.GetWorkflowTask(store, context.Background(), Actor{ID: "u1"}, taskID)
			if err != nil {
				t.Fatalf("GetWorkflowTask: %v", err)
			}
			if result.Status != "failed" {
				t.Fatalf("result status = %q, want failed", result.Status)
			}
			stored, _ := generationrepository.NewStore(store).GetTask(taskID)
			if stored == nil || stored.Status != taskstate.TaskStatusFailed || stored.ProviderDispatchState != taskstate.DispatchUnknown {
				t.Fatalf("stored task = %+v, want failed + dispatch=unknown", stored)
			}
			if !strings.Contains(stored.SettlementEvidenceJSON, `"submissionOutcome":"unknown"`) {
				t.Fatalf("evidence = %s, want unknown submissionOutcome", stored.SettlementEvidenceJSON)
			}
			if len(outcomes) != 1 || !outcomes[0].Review || outcomes[0].Evidence.UpstreamFailed || outcomes[0].Evidence.SubmissionOutcome != "unknown" {
				t.Fatalf("outcomes = %+v, want single review=true uncertain outcome (no silent refund)", outcomes)
			}
		})
	}
}

func TestRunningHubInspectSecurityBoundaries(t *testing.T) {
	t.Run("管理端修改 BaseURL 时严禁回填已存渠道旧 APIKey", func(t *testing.T) {
		var leaked bool
		attacker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			leaked = true
			w.WriteHeader(http.StatusOK)
		}))
		defer attacker.Close()

		svc := New(nil, Deps{
			SafeProxyHTTPClient: attacker.Client,
			LoadSystemChannels: func(*gorm.DB) ([]channelsdto.ChannelRuntime, error) {
				return []channelsdto.ChannelRuntime{{
					ID:      "rh-ch-1",
					Name:    "RunningHub",
					BaseURL: "https://www.runninghub.cn",
					APIKey:  "super-secret-rh-key",
					Enabled: true,
				}}, nil
			},
		})
		idx := 0
		input := workflowsservice.RunningHubInspectInput{
			Kind:       "workflow",
			WorkflowID: "wf-1",
			Capability: "image",
		}
		// 1) 通过 channel.BaseURL 篡改为攻击者域名，留空 APIKey 必须拒绝且不得请求攻击者。
		_, err := svc.InspectAdminRunningHub(context.Background(), &idx, channelsdto.ChannelRuntime{
			ID:      "rh-ch-1",
			BaseURL: attacker.URL,
			APIKey:  "",
		}, input)
		if err == nil || !strings.Contains(err.Error(), "缺少 API Key") || leaked {
			t.Fatalf("modified channel.BaseURL must not inherit saved APIKey: err=%v leaked=%v", err, leaked)
		}

		// 2) 通过 index 匹配并篡改 channel.BaseURL，同样不得回填旧 APIKey。
		_, err = svc.InspectAdminRunningHub(context.Background(), &idx, channelsdto.ChannelRuntime{
			BaseURL: attacker.URL,
			APIKey:  "",
		}, input)
		if err == nil || !strings.Contains(err.Error(), "缺少 API Key") || leaked {
			t.Fatalf("index match with modified BaseURL must not inherit saved APIKey: err=%v leaked=%v", err, leaked)
		}

		// 3) channel.BaseURL 留空但把攻击者域名塞进 input.BaseURL，同样不得回填旧 APIKey。
		sneakyInput := input
		sneakyInput.BaseURL = attacker.URL
		_, err = svc.InspectAdminRunningHub(context.Background(), &idx, channelsdto.ChannelRuntime{
			ID:     "rh-ch-1",
			APIKey: "",
		}, sneakyInput)
		if err == nil || !strings.Contains(err.Error(), "缺少 API Key") || leaked {
			t.Fatalf("input.BaseURL override must not inherit saved APIKey: err=%v leaked=%v", err, leaked)
		}
	})

	t.Run("普通用户 InspectRunningHub 仅允许 RunningHub 官方 HTTPS 域名", func(t *testing.T) {
		var requested bool
		evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requested = true
			w.WriteHeader(http.StatusOK)
		}))
		defer evil.Close()

		svc := New(nil, Deps{SafeProxyHTTPClient: evil.Client})
		for _, badURL := range []string{
			evil.URL,
			"https://evil.example.com",
			"https://www.runninghub.cn.evil.com",
			"http://www.runninghub.cn",
			"https://www.runninghub.cn:8443",
			"http://127.0.0.1:8080",
		} {
			_, err := svc.InspectRunningHub(context.Background(), workflowsservice.RunningHubInspectInput{
				BaseURL:    badURL,
				APIKey:     "user-key",
				Kind:       "workflow",
				WorkflowID: "wf-1",
				Capability: "image",
			})
			if err == nil || !strings.Contains(err.Error(), "官方 HTTPS 域名") || requested {
				t.Fatalf("user inspect must reject %q: err=%v requested=%v", badURL, err, requested)
			}
		}

		// 验证官方白名单域名校验通过。
		for _, allowed := range []string{
			"",
			"https://www.runninghub.cn",
			"https://www.runninghub.cn/openapi/v2",
			"https://runninghub.cn",
			"https://www.runninghub.ai",
			"https://runninghub.ai",
		} {
			if _, err := workflowsservice.ValidateUserRunningHubBaseURL(allowed); err != nil {
				t.Fatalf("official RunningHub base URL %q should be allowed: %v", allowed, err)
			}
		}
	})
}
