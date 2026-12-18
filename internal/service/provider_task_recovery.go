package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mfncanvas/internal/service/audit"
	"net/http"
	"strings"
	"sync"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/outbound"
	"mfncanvas/internal/protocol"
	"mfncanvas/internal/repository"
)

type ProviderTaskQueryResult struct {
	Task           *TaskSummary `json:"task"`
	ProviderStatus string       `json:"providerStatus"`
	Recovered      bool         `json:"recovered"`
	BillingSettled bool         `json:"billingSettled"`
	Error          string       `json:"error,omitempty"`
}

type ProviderTaskRecoveryItem struct {
	LogID          string `json:"logId"`
	Recovered      bool   `json:"recovered"`
	ProviderStatus string `json:"providerStatus,omitempty"`
	Error          string `json:"error,omitempty"`
}

type ProviderTaskRecoveryBatchResult struct {
	Items   []ProviderTaskRecoveryItem `json:"items"`
	Success int                        `json:"success"`
	Failed  int                        `json:"failed"`
	Skipped int                        `json:"skipped"`
}

// AdminQueryFailedVideoTask 管理员人工查询失败视频任务的上游状态，完成时落结果并结算。
func AdminQueryFailedVideoTask(ctx context.Context, actor model.AuthUser, logID string, requestedProviderID string, charge bool) (*ProviderTaskQueryResult, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	log, err := repository.APICallLog(strings.TrimSpace(logID))
	if err != nil {
		return nil, err
	}
	if log == nil {
		return nil, BadAuthRequest("请求日志不存在")
	}
	defer func() {
		_ = audit.AppendAdminAudit(actor.ID, "api_log.query_provider_task", "api_call_log", log.ID, "人工查询失败视频任务", map[string]any{
			"apiCallLogId": log.ID, "taskId": log.TaskID, "suppliedProviderRequestId": strings.TrimSpace(requestedProviderID), "charge": charge,
		})
	}()
	if log.Capability != "video" || strings.TrimSpace(log.TaskID) == "" {
		return nil, BadAuthRequest("该请求没有可查询的视频任务")
	}
	task, err := repository.GetTask(log.TaskID)
	if err != nil {
		return nil, err
	}
	if task == nil {
		return nil, BadAuthRequest("任务不存在")
	}
	if task.UserID != log.UserID {
		return nil, BadAuthRequest("请求与任务归属不一致")
	}
	if task.Status == model.TaskStatusSucceeded {
		settled := recoveredTaskBillingSettled(task)
		return &ProviderTaskQueryResult{Task: summaryForProviderTask(task), ProviderStatus: "succeeded", Recovered: true, BillingSettled: settled}, nil
	}
	if task.Status != model.TaskStatusFailed {
		return nil, BadAuthRequest("只能恢复失败的任务")
	}
	providerID := firstNonEmpty(strings.TrimSpace(requestedProviderID), task.ProviderRequestID, log.ProviderRequestID)
	if providerID == "" {
		return nil, BadAuthRequest("缺少供应商任务 ID")
	}
	if task.ProviderRequestID != providerID {
		task.ProviderRequestID = providerID
	}
	return queryFailedVideoTaskOnce(ctx, task, charge)
}

func queryFailedVideoTaskOnce(ctx context.Context, task *model.Task, charge bool) (*ProviderTaskQueryResult, error) {
	execCtx, input, adapter, protocolID, err := rebuildTaskProtocolExecution(ctx, task)
	if err != nil {
		return nil, err
	}
	mode := task.Type
	if mode == "video" || mode == "canvas_video" {
		mode = "video"
	}
	if adapter != nil {
		request := protocolRequestFromInput(input)
		state, pollErr := pollDeclarativeProtocolTask(execCtx, input, adapter, request, task.ProviderRequestID)
		if pollErr != nil {
			return nil, pollErr
		}
		status := string(state.Status)
		if state.Status == protocol.StatusSucceeded {
			finished, finishErr := finishProtocolAdapterResult(execCtx, input, adapter, request, mode, task.ProviderRequestID, state.Result)
			if finishErr != nil {
				return nil, finishErr
			}
			settled, completeErr := completeRecoveredTask(task, finished, charge)
			if completeErr != nil {
				return nil, completeErr
			}
			return &ProviderTaskQueryResult{Task: summaryForProviderTask(task), ProviderStatus: "succeeded", Recovered: true, BillingSettled: settled}, nil
		}
		if state.Status == protocol.StatusFailed || state.Status == protocol.StatusCancelled {
			return nil, errors.New(firstNonEmpty(strings.TrimSpace(state.Message), "上游任务失败"))
		}
		return &ProviderTaskQueryResult{Task: summaryForProviderTask(task), ProviderStatus: firstNonEmpty(status, "processing"), Recovered: false}, nil
	}
	return nil, BadAuthRequest("请求协议 " + firstNonEmpty(protocolID, "未知") + " 未安装，无法查询上游任务")
}

func completeRecoveredTask(task *model.Task, result map[string]any, charge bool) (bool, error) {
	if task == nil || strings.TrimSpace(task.ID) == "" {
		return false, BadAuthRequest("缺少任务")
	}
	if task.Status != model.TaskStatusFailed {
		return false, BadAuthRequest("只能恢复失败的任务")
	}
	durable, err := taskResultReferencesOnly(task, result, storeTaskResultMedia)
	if err != nil {
		return false, err
	}
	durable, err = normalizeGenerationResult(task, durable)
	if err != nil {
		return false, err
	}
	raw, err := json.Marshal(durable)
	if err != nil {
		return false, err
	}
	now := time.Now()
	updated, err := repository.MarkTaskRecoveredFromFailed(task.ID, task.UserID, string(raw), now)
	if err != nil {
		return false, err
	}
	if !updated {
		latest, latestErr := repository.GetTask(task.ID)
		if latestErr != nil {
			return false, latestErr
		}
		if latest != nil && latest.Status == model.TaskStatusSucceeded {
			return recoveredTaskBillingSettled(latest), nil
		}
		return false, BadAuthRequest("任务状态已变化，无法恢复")
	}
	task.Status = model.TaskStatusSucceeded
	task.ResultJSON = string(raw)
	task.Error = ""
	task.Progress = 100
	task.CompletedAt = &now
	task.UpdatedAt = now
	settled, err := settleRecoveredTaskBilling(task, charge)
	if err != nil {
		if revertErr := repository.RevertRecoveredTaskToFailed(task.ID, task.UserID, "人工恢复结算失败："+err.Error(), time.Now()); revertErr != nil {
			return false, errors.Join(err, revertErr)
		}
		task.Status = model.TaskStatusFailed
		task.CompletedAt = nil
		task.Error = "人工恢复结算失败：" + err.Error()
		return false, err
	}
	return settled, nil
}

func settleRecoveredTaskBilling(task *model.Task, charge bool) (bool, error) {
	if task == nil || strings.TrimSpace(task.BillingOrderID) == "" {
		return true, nil
	}
	order, err := repository.GetBillingOrder(task.BillingOrderID)
	if err != nil {
		return false, err
	}
	if order == nil {
		return true, nil
	}
	if order.UserID != "" && order.UserID != task.UserID {
		return false, BadAuthRequest("任务与计费订单归属不一致")
	}
	if order.Status == model.BillingStatusRefunded && !charge {
		return false, nil
	}
	if order.Status == model.BillingStatusRefunded && charge {
		if err := taskBilling().RestoreRefundedBilling(order.ID, task.ProviderRequestID); err != nil {
			_ = taskBilling().MarkBillingUncertain(order.ID, "人工恢复要求补扣，但积分结算失败："+err.Error())
			return false, err
		}
		return true, nil
	}
	if err := settleSuccessfulTaskBilling(task); err != nil {
		_ = taskBilling().MarkBillingUncertain(order.ID, "人工恢复成功，但积分结算失败："+err.Error())
		return false, err
	}
	return true, nil
}

func recoveredTaskBillingSettled(task *model.Task) bool {
	if task == nil || strings.TrimSpace(task.BillingOrderID) == "" {
		return true
	}
	order, err := repository.GetBillingOrder(task.BillingOrderID)
	if err != nil || order == nil {
		return false
	}
	return order.Status == model.BillingStatusSettled
}

func summaryForProviderTask(task *model.Task) *TaskSummary {
	summary := TaskSummaryForOutput(task)
	return &summary
}

// AdminRecoverVideoByURL 下载公网视频、落资源并回写失败任务。
func AdminRecoverVideoByURL(ctx context.Context, actor model.AuthUser, logID string, rawURL string, providerRequestID string, charge bool) (*ProviderTaskQueryResult, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	log, err := repository.APICallLog(strings.TrimSpace(logID))
	if err != nil {
		return nil, err
	}
	if log == nil {
		return nil, BadAuthRequest("请求日志不存在")
	}
	if log.Capability != "video" {
		return nil, BadAuthRequest("只能恢复视频请求")
	}
	if strings.TrimSpace(log.TaskID) == "" {
		return nil, BadAuthRequest("该请求没有关联任务")
	}
	task, err := repository.GetTask(log.TaskID)
	if err != nil {
		return nil, err
	}
	if task == nil || task.UserID != log.UserID {
		return nil, BadAuthRequest("请求与任务归属不一致")
	}
	defer func() {
		_ = audit.AppendAdminAudit(actor.ID, "api_log.recover_video_url", "api_call_log", log.ID, "人工转存上游视频并回写", map[string]any{
			"apiCallLogId": log.ID, "taskId": task.ID, "charge": charge,
		})
	}()
	if task.Status == model.TaskStatusSucceeded {
		settled := recoveredTaskBillingSettled(task)
		return &ProviderTaskQueryResult{Task: summaryForProviderTask(task), ProviderStatus: "succeeded", Recovered: true, BillingSettled: settled}, nil
	}
	if task.Status != model.TaskStatusFailed {
		return nil, BadAuthRequest("只能恢复失败的任务")
	}
	if strings.TrimSpace(providerRequestID) != "" {
		task.ProviderRequestID = strings.TrimSpace(providerRequestID)
	}
	rawURL = strings.TrimSpace(rawURL)
	proxyURL := outbound.ProxyURLFor(rawURL)
	validated, err := outbound.ValidateOutboundURLWithProxy(rawURL, proxyURL)
	if err != nil {
		return nil, err
	}
	policy := requireRuntimePolicy()
	limit := megabytes(policy.Resource.GeneratedFileMB)
	if limit <= 0 {
		limit = megabytes(64)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, validated.String(), nil)
	if err != nil {
		return nil, err
	}
	response, err := outbound.OutboundHTTPClient(10 * time.Minute).Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, BadAuthRequest("视频地址下载失败")
	}
	payload, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || int64(len(payload)) > limit {
		return nil, BadAuthRequest("视频文件过大或读取失败")
	}
	mime, ok := detectRecoveredVideoMime(response.Header.Get("Content-Type"), payload)
	if !ok {
		return nil, BadAuthRequest("上游地址返回的不是有效视频文件")
	}
	resultPayload := map[string]any{"mode": "video", "media": []any{map[string]any{"mediaType": "video", "dataUrl": dataURL(mime, payload), "mimeType": mime}}}
	settled, err := completeRecoveredTask(task, resultPayload, charge)
	if err != nil {
		return nil, err
	}
	return &ProviderTaskQueryResult{Task: summaryForProviderTask(task), ProviderStatus: "succeeded", Recovered: true, BillingSettled: settled}, nil
}

func detectRecoveredVideoMime(declared string, payload []byte) (string, bool) {
	if len(payload) >= 12 {
		switch {
		case bytes.Equal(payload[4:8], []byte("ftyp")):
			return "video/mp4", true
		case bytes.HasPrefix(payload, []byte{0x1a, 0x45, 0xdf, 0xa3}):
			return "video/webm", true
		case bytes.HasPrefix(payload, []byte("OggS")):
			return "video/ogg", true
		case bytes.HasPrefix(payload, []byte("RIFF")) && bytes.Equal(payload[8:12], []byte("AVI ")):
			return "video/x-msvideo", true
		case bytes.HasPrefix(payload, []byte("FLV")):
			return "video/x-flv", true
		case bytes.HasPrefix(payload, []byte{0x47}) && len(payload) > 188 && payload[188] == 0x47:
			return "video/mp2t", true
		}
	}
	headerMime := strings.ToLower(strings.TrimSpace(strings.Split(declared, ";")[0]))
	if strings.HasPrefix(headerMime, "video/") && len(payload) > 0 {
		detected := strings.ToLower(strings.TrimSpace(strings.Split(http.DetectContentType(payload), ";")[0]))
		if detected == "application/octet-stream" || strings.HasPrefix(detected, "video/") {
			return headerMime, true
		}
	}
	return "", false
}

// AdminBatchQueryFailedVideoTasks 批量恢复失败视频任务。
func AdminBatchQueryFailedVideoTasks(ctx context.Context, actor model.AuthUser, logIDs []string) (*ProviderTaskRecoveryBatchResult, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	ids := uniqueStrings(logIDs)
	result := &ProviderTaskRecoveryBatchResult{Items: make([]ProviderTaskRecoveryItem, len(ids))}
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	var mu sync.Mutex
	seenTasks := map[string]bool{}
	for index, id := range ids {
		index, id := index, id
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			item := ProviderTaskRecoveryItem{LogID: id}
			log, logErr := repository.APICallLog(strings.TrimSpace(id))
			if logErr != nil {
				item.Error = "读取日志失败：" + logErr.Error()
			} else if log == nil {
				item.Error = "跳过：请求日志不存在"
			} else if log.Capability != "video" || strings.TrimSpace(log.TaskID) == "" {
				item.Error = "跳过：不是视频请求"
			} else {
				mu.Lock()
				duplicate := seenTasks[log.TaskID]
				if !duplicate {
					seenTasks[log.TaskID] = true
				}
				mu.Unlock()
				if duplicate {
					item.Error = "跳过：同一任务已在本批次处理"
				} else {
					queryResult, queryErr := AdminQueryFailedVideoTask(ctx, actor, id, "", false)
					if queryErr != nil {
						item.Error = queryErr.Error()
					} else if queryResult != nil {
						item.Recovered = queryResult.Recovered
						item.ProviderStatus = queryResult.ProviderStatus
						if !queryResult.Recovered {
							item.Error = "上游仍在生成中"
						}
					}
				}
			}
			mu.Lock()
			result.Items[index] = item
			mu.Unlock()
		}()
	}
	wg.Wait()
	for _, item := range result.Items {
		switch {
		case strings.HasPrefix(strings.TrimSpace(item.Error), "跳过"):
			result.Skipped++
		case item.Recovered:
			result.Success++
		default:
			result.Failed++
		}
	}
	return result, nil
}
