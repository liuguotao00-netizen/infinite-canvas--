package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logssvc "mfncanvas/internal/modules/logs/service"
	storagesvc "mfncanvas/internal/modules/storage/service"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/protocol"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// AdminQueryFailedVideoTask 管理员人工查询失败视频任务的上游状态，完成时落结果并结算。
func (svc Service) AdminQueryFailedVideoTask(ctx context.Context, actor Actor, logID string, requestedProviderID string, charge bool) (*generationsvc.ProviderTaskQueryResult, error) {
	store := svc.store
	if err := svc.requireAdmin(actor); err != nil {
		return nil, err
	}
	if svc.deps.Logs.LookupLogMeta == nil {
		return nil, kernel.BadRequest("日志查询能力未配置")
	}
	logMeta, found, err := svc.deps.Logs.LookupLogMeta(store, strings.TrimSpace(logID))
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, kernel.BadRequest("请求日志不存在")
	}
	if svc.deps.Admin.AppendAdminAudit != nil {
		defer func() {
			svc.deps.Admin.AppendAdminAudit(store, actor.ID, "api_log.query_provider_task", "api_call_log", logMeta.ID, "人工查询失败视频任务", map[string]any{
				"apiCallLogId": logMeta.ID, "taskId": logMeta.TaskID, "suppliedProviderRequestId": strings.TrimSpace(requestedProviderID), "charge": charge,
			})
		}()
	}
	if logMeta.Capability != "video" || strings.TrimSpace(logMeta.TaskID) == "" {
		return nil, kernel.BadRequest("该请求没有可查询的视频任务")
	}
	task, err := generationrepository.NewStore(store).GetTask(logMeta.TaskID)
	if err != nil {
		return nil, err
	}
	if task == nil {
		return nil, kernel.BadRequest("任务不存在")
	}
	if task.UserID != logMeta.UserID {
		return nil, kernel.BadRequest("请求与任务归属不一致")
	}
	if task.Status == taskstate.TaskStatusSucceeded {
		settled := svc.recoveredTaskBillingSettled(task)
		return &generationsvc.ProviderTaskQueryResult{Task: svc.summaryForProviderTask(task), ProviderStatus: "succeeded", Recovered: true, BillingSettled: settled}, nil
	}
	if task.Status != taskstate.TaskStatusFailed {
		return nil, kernel.BadRequest("只能恢复失败的任务")
	}
	// 恢复只使用管理员显式提供或任务已持久化的真实上游 ID，不从日志回填。
	providerID := kernel.FirstNonBlankRaw(strings.TrimSpace(requestedProviderID), task.ProviderRequestID)
	if providerID == "" {
		return nil, kernel.BadRequest("缺少供应商任务 ID")
	}
	if task.ProviderRequestID != providerID {
		if err := generationsvc.BindAcceptedProviderRequest(store, task.ID, providerID); err != nil {
			return nil, err
		}
		task.ProviderRequestID = providerID
	} else if err := generationsvc.BindAcceptedProviderRequest(store, task.ID, providerID); err != nil {
		return nil, err
	}
	return svc.queryFailedVideoTaskOnce(ctx, actor, task, charge)
}

func (svc Service) queryFailedVideoTaskOnce(ctx context.Context, actor Actor, task *generationdto.Task, charge bool) (*generationsvc.ProviderTaskQueryResult, error) {
	store := svc.store
	execCtx, input, adapter, protocolID, err := svc.rebuildTaskProtocolExecution(ctx, task)
	if err != nil {
		return nil, err
	}
	mode := task.Type
	if mode == "video" || mode == "canvas_video" {
		mode = "video"
	}
	if adapter != nil {
		request := protocolRequestFromInput(input)
		state, pollErr := svc.pollDeclarativeProtocolTask(store, execCtx, input, adapter, request, task.ProviderRequestID)
		if pollErr != nil {
			return nil, pollErr
		}
		status := string(state.Status)
		if state.Status == protocol.StatusSucceeded {
			finished, finishErr := svc.finishProtocolAdapterResult(store, execCtx, input, adapter, request, mode, task.ProviderRequestID, state.Result)
			if finishErr != nil {
				return nil, finishErr
			}
			settled, completeErr := svc.completeRecoveredTask(ctx, actor, task, finished, charge)
			if completeErr != nil {
				return nil, completeErr
			}
			return &generationsvc.ProviderTaskQueryResult{Task: svc.summaryForProviderTask(task), ProviderStatus: "succeeded", Recovered: true, BillingSettled: settled}, nil
		}
		if state.Status == protocol.StatusFailed || state.Status == protocol.StatusCancelled {
			return nil, errors.New(kernel.FirstNonBlankRaw(strings.TrimSpace(state.Message), "上游任务失败"))
		}
		return &generationsvc.ProviderTaskQueryResult{Task: svc.summaryForProviderTask(task), ProviderStatus: kernel.FirstNonBlankRaw(status, "processing"), Recovered: false}, nil
	}
	return nil, kernel.BadRequest("请求协议 " + kernel.FirstNonBlankRaw(protocolID, "未知") + " 未安装，无法查询上游任务")
}

func (svc Service) completeRecoveredTask(ctx context.Context, actor Actor, task *generationdto.Task, result map[string]any, charge bool) (bool, error) {
	store := svc.store
	if task == nil || strings.TrimSpace(task.ID) == "" {
		return false, kernel.BadRequest("缺少任务")
	}
	if task.Status != taskstate.TaskStatusFailed {
		return false, kernel.BadRequest("只能恢复失败的任务")
	}
	evidence := svc.baseSettlementEvidence(store, task)
	if task.Type == "canvas_audio" {
		ms, source, errMsg := audioEvidenceFromResult(result)
		evidence.AudioDurationMs, evidence.AudioEvidenceSource, evidence.AudioEvidenceError = ms, source, errMsg
	}
	durable, err := taskResultReferencesOnly(ctx, task, result, func(taskCtx context.Context, v0 *generationdto.Task, v1 string, v2 []byte, v3 generationsvc.ResultMediaMeta) (generationsvc.StoredResultRef, error) {
		return svc.storeTaskResultMedia(taskCtx, store, v0, v1, v2, v3)
	})
	if err != nil {
		return false, err
	}
	durable, err = svc.normalizeGenerationResult(store, task, durable)
	if err != nil {
		return false, err
	}
	raw, err := json.Marshal(durable)
	if err != nil {
		return false, err
	}
	evidence.SubmissionOutcome = billingdto.SubmissionOutcomeAccepted
	evidence.UpstreamSucceeded = true
	evidence.Delivered = true
	evidenceJSON := billingdto.EncodeSettlementEvidence(evidence)
	orderID := strings.TrimSpace(task.BillingOrderID)
	now := time.Now()
	var conflict bool
	var hasOrder bool
	txErr := store.Transaction(func(tx *gorm.DB) error {
		if lockErr := svc.lockTaskSettlementAccountTx(tx, orderID); lockErr != nil {
			return lockErr
		}
		var order *generationdto.BillingOrderView
		if orderID != "" {
			var orderErr error
			order, orderErr = svc.getBillingOrder(tx, orderID)
			if orderErr != nil {
				return orderErr
			}
			if order != nil && order.UserID != "" && order.UserID != task.UserID {
				return kernel.BadRequest("任务与计费订单归属不一致")
			}
		}
		updated, updateErr := generationrepository.NewStore(tx).MarkTaskRecoveredFromFailedWithEvidence(task.ID, task.UserID, string(raw), evidenceJSON, now)
		if updateErr != nil {
			return updateErr
		}
		if !updated {
			conflict = true
			return nil
		}
		if order == nil {
			return nil
		}
		hasOrder = true
		if order.Status == billingStatusRefunded {
			if !charge {
				// 已退款账单仅管理员显式补扣才收费；免除时保持已退款。
				return nil
			}
			restoreReq := buildRestoreRefundedChargeRequest(order, task, evidence, "管理员恢复已退款任务并补扣")
			if _, err := billingsvc.RestoreRefundedOrderChargeInTx(tx, actor, order.ID, restoreReq); err != nil {
				return err
			}
			return nil
		}
		return svc.finalizeTaskOutcomeInTx(tx, order.ID, billingdto.TaskSettlementOutcome{
			Status: billingdto.TaskOutcomeSucceeded, ProviderRequestID: task.ProviderRequestID, Evidence: evidence,
		})
	})
	if txErr != nil {
		return false, txErr
	}
	if conflict {
		latest, latestErr := generationrepository.NewStore(store).GetTask(task.ID)
		if latestErr != nil {
			return false, latestErr
		}
		if latest != nil && latest.Status == taskstate.TaskStatusSucceeded {
			return svc.recoveredTaskBillingSettled(latest), nil
		}
		return false, kernel.BadRequest("任务状态已变化，无法恢复")
	}
	task.Status = taskstate.TaskStatusSucceeded
	task.ResultJSON = string(raw)
	task.SettlementEvidenceJSON = evidenceJSON
	task.Error = ""
	task.Progress = 100
	task.CompletedAt = &now
	task.UpdatedAt = now
	svc.afterTaskTerminalCommit(task.ID, task.Type, taskstate.TaskStatusFailed, taskstate.TaskStatusSucceeded)
	if !hasOrder {
		return true, nil
	}
	return svc.recoveredTaskBillingSettled(task), nil
}

func (svc Service) recoveredTaskBillingSettled(task *generationdto.Task) bool {
	if task == nil || strings.TrimSpace(task.BillingOrderID) == "" {
		return true
	}
	order, err := svc.getBillingOrder(svc.store, task.BillingOrderID)
	if err != nil || order == nil {
		return false
	}
	return order.Status == billingStatusSettled
}

func (svc Service) summaryForProviderTask(task *generationdto.Task) *generationsvc.TaskSummary {
	summary := svc.TaskSummaryForOutput(task)
	return &summary
}

type proxyHTTPProvider interface {
	OutboundHTTPClientWithProxy(timeout time.Duration, proxyURL string) *http.Client
}

func (svc Service) outboundClientWithProxy(timeout time.Duration, proxyURL string) HTTPDoer {
	if provider, ok := svc.deps.Runtime.Pool.(proxyHTTPProvider); ok {
		return provider.OutboundHTTPClientWithProxy(timeout, proxyURL)
	}
	return svc.httpClient(timeout)
}

// AdminRecoverVideoByURL 下载公网视频、落资源并回写失败任务。
func (svc Service) AdminRecoverVideoByURL(ctx context.Context, actor Actor, logID string, rawURL string, providerRequestID string, charge bool) (*generationsvc.ProviderTaskQueryResult, error) {
	store := svc.store
	if err := svc.requireAdmin(actor); err != nil {
		return nil, err
	}
	if svc.deps.Logs.LookupLogMeta == nil {
		return nil, kernel.BadRequest("日志查询能力未配置")
	}
	logMeta, found, err := svc.deps.Logs.LookupLogMeta(store, strings.TrimSpace(logID))
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, kernel.BadRequest("请求日志不存在")
	}
	if logMeta.Capability != "video" {
		return nil, kernel.BadRequest("只能恢复视频请求")
	}
	if strings.TrimSpace(logMeta.TaskID) == "" {
		return nil, kernel.BadRequest("该请求没有关联任务")
	}
	task, err := generationrepository.NewStore(store).GetTask(logMeta.TaskID)
	if err != nil {
		return nil, err
	}
	if task == nil || task.UserID != logMeta.UserID {
		return nil, kernel.BadRequest("请求与任务归属不一致")
	}
	if svc.deps.Admin.AppendAdminAudit != nil {
		defer func() {
			svc.deps.Admin.AppendAdminAudit(store, actor.ID, "api_log.recover_video_url", "api_call_log", logMeta.ID, "人工转存上游视频并回写", map[string]any{
				"apiCallLogId": logMeta.ID, "taskId": task.ID, "charge": charge,
			})
		}()
	}
	if task.Status == taskstate.TaskStatusSucceeded {
		settled := svc.recoveredTaskBillingSettled(task)
		return &generationsvc.ProviderTaskQueryResult{Task: svc.summaryForProviderTask(task), ProviderStatus: "succeeded", Recovered: true, BillingSettled: settled}, nil
	}
	if task.Status != taskstate.TaskStatusFailed {
		return nil, kernel.BadRequest("只能恢复失败的任务")
	}
	if trimmedProviderID := strings.TrimSpace(providerRequestID); trimmedProviderID != "" && task.ProviderRequestID != trimmedProviderID {
		if err := generationrepository.NewStore(store).UpdateTaskProviderRequestID(task.ID, trimmedProviderID); err != nil {
			return nil, err
		}
		task.ProviderRequestID = trimmedProviderID
	}
	rawURL = strings.TrimSpace(rawURL)
	proxyURL := outbound.ProxyURLFor(rawURL)
	validated, err := outbound.ValidateOutboundURLWithProxy(rawURL, proxyURL)
	if err != nil {
		return nil, err
	}
	limit := int64(64 << 20)
	if svc.deps.Storage.GeneratedFileByteLimit != nil {
		configured, err := svc.deps.Storage.GeneratedFileByteLimit(store)
		if err != nil {
			return nil, err
		}
		if configured > 0 {
			limit = configured
		}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, validated.String(), nil)
	if err != nil {
		return nil, err
	}
	response, err := svc.outboundClientWithProxy(10*time.Minute, proxyURL).Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, kernel.BadRequest("视频地址下载失败")
	}
	streamFile, streamErr := storagesvc.StreamToTempFile(response.Body, limit, "recover-video")
	if streamErr != nil {
		return nil, kernel.BadRequest("视频文件过大或读取失败")
	}
	defer streamFile.CloseAndRemove()
	mime, ok := generationsvc.DetectRecoveredVideoMime(response.Header.Get("Content-Type"), streamFile.Head)
	if !ok {
		return nil, kernel.BadRequest("上游地址返回的不是有效视频文件")
	}
	resultItem := map[string]any{"mediaType": "video"}
	ref, err := svc.storeTaskResultMediaFile(ctx, store, task, mime, streamFile, generationsvc.ResultMediaMeta{})
	if err != nil {
		return nil, err
	}
	resultItem["url"] = ref.Url
	if ref.StorageKey != "" {
		resultItem["storageKey"] = ref.StorageKey
	}
	resultItem["mimeType"] = kernel.FirstNonBlankRaw(ref.MimeType, mime)
	resultItem["bytes"] = ref.Bytes
	generationsvc.ApplyStoredMediaMeta(resultItem, ref)
	resultPayload := map[string]any{"mode": "video", "media": []any{resultItem}}
	settled, err := svc.completeRecoveredTask(ctx, actor, task, resultPayload, charge)
	if err != nil {
		return nil, err
	}
	return &generationsvc.ProviderTaskQueryResult{Task: svc.summaryForProviderTask(task), ProviderStatus: "succeeded", Recovered: true, BillingSettled: settled}, nil
}

// AdminBatchQueryFailedVideoTasks 批量恢复失败视频任务。
func (svc Service) AdminBatchQueryFailedVideoTasks(ctx context.Context, actor Actor, logIDs []string) (*generationsvc.ProviderTaskRecoveryBatchResult, error) {
	store := svc.store
	if err := svc.requireAdmin(actor); err != nil {
		return nil, err
	}
	ids := logssvc.UniqueStrings(logIDs)
	result := &generationsvc.ProviderTaskRecoveryBatchResult{Items: make([]generationsvc.ProviderTaskRecoveryItem, len(ids))}
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	var mu sync.Mutex
	seenTasks := map[string]bool{}
	if svc.deps.Logs.LookupLogMeta == nil {
		return nil, kernel.BadRequest("日志查询能力未配置")
	}
	for index, id := range ids {
		index, id := index, id
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			defer observability.RecoverGoroutine("generation_runtime", func(recovered any) {
				slog.Error("admin batch recover video task goroutine panicked", "logId", id, "panic", observability.RedactString(fmt.Sprint(recovered)))
				mu.Lock()
				result.Items[index] = generationsvc.ProviderTaskRecoveryItem{
					LogID: id,
					Error: "恢复任务内部异常",
				}
				mu.Unlock()
			})
			item := generationsvc.ProviderTaskRecoveryItem{LogID: id}
			logMeta, found, logErr := svc.deps.Logs.LookupLogMeta(store, strings.TrimSpace(id))
			if logErr != nil {
				item.Error = "读取日志失败：" + logErr.Error()
			} else if !found {
				item.Error = "跳过：请求日志不存在"
			} else if logMeta.Capability != "video" || strings.TrimSpace(logMeta.TaskID) == "" {
				item.Error = "跳过：不是视频请求"
			} else {
				mu.Lock()
				duplicate := seenTasks[logMeta.TaskID]
				if !duplicate {
					seenTasks[logMeta.TaskID] = true
				}
				mu.Unlock()
				if duplicate {
					item.Error = "跳过：同一任务已在本批次处理"
				} else {
					queryResult, queryErr := svc.AdminQueryFailedVideoTask(ctx, actor, id, "", false)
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
