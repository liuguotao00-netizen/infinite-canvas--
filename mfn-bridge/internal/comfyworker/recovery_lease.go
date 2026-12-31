package comfyworker

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	bridgeLeaseRenewInterval              = 30 * time.Second
	bridgeDispatchUnknown                 = "unknown"
	bridgeDispatchRejected                = "rejected"
	bridgeDispatchUpstreamFailed          = "upstream_failed"
	bridgeDispatchResultPersistenceFailed = "result_persistence_failed"
)

var (
	errLeaseRejected = errors.New("Bridge 租约续期未被接受")
	errLeaseExpired  = errors.New("Bridge 租约已到期")
)

type leaseResponse struct {
	Accepted       bool      `json:"accepted"`
	LeaseExpiresAt time.Time `json:"leaseExpiresAt"`
}

type resultResponse struct {
	Acknowledged bool `json:"acknowledged"`
}

type promptCheckpoint struct {
	mu       sync.RWMutex
	state    string
	promptID string
}

func (value *promptCheckpoint) setState(state string) {
	value.mu.Lock()
	value.state = state
	value.mu.Unlock()
}

func (value *promptCheckpoint) set(promptID string) {
	value.mu.Lock()
	value.state = "submitted"
	value.promptID = promptID
	value.mu.Unlock()
}

func (value *promptCheckpoint) get() jsonMap {
	value.mu.RLock()
	state := value.state
	promptID := value.promptID
	value.mu.RUnlock()
	if state == "" && promptID == "" {
		return nil
	}
	checkpoint := jsonMap{}
	if state != "" {
		checkpoint["state"] = state
	}
	if promptID != "" {
		checkpoint["promptId"] = promptID
	}
	return checkpoint
}

func updateLease(
	ctx context.Context,
	options bridgeOptions,
	request bridgeRequest,
	checkpoint jsonMap,
) (leaseResponse, error) {
	body := jsonMap{
		"requestId":  request.ID,
		"leaseToken": request.LeaseToken,
	}
	if len(checkpoint) > 0 {
		body["checkpoint"] = checkpoint
	}
	var response leaseResponse
	err := requestBridgeJSONContext(
		ctx,
		options,
		http.MethodPost,
		options.Server+"/api/bridge/comfy/lease",
		body,
		&response,
	)
	if err != nil {
		return leaseResponse{}, err
	}
	if !response.Accepted {
		return leaseResponse{}, errLeaseRejected
	}
	return response, nil
}

func leaseWasReplaced(err error) bool {
	var responseErr *bridgeResponseError
	return errors.Is(err, errLeaseRejected) ||
		(errors.As(err, &responseErr) &&
			(responseErr.StatusCode == http.StatusConflict ||
				responseErr.StatusCode == http.StatusNotFound ||
				responseErr.StatusCode == http.StatusUnauthorized))
}

func renewLeaseLoop(
	ctx context.Context,
	options bridgeOptions,
	request bridgeRequest,
	checkpoint *promptCheckpoint,
	onReplaced func(error),
	done chan<- struct{},
) {
	defer close(done)
	deadline := request.LeaseExpiresAt
	if deadline.IsZero() || !time.Now().Before(deadline) {
		onReplaced(errLeaseExpired)
		return
	}
	ticker := time.NewTicker(bridgeLeaseRenewInterval)
	defer ticker.Stop()
	leaseTimer := time.NewTimer(time.Until(deadline))
	defer leaseTimer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-leaseTimer.C:
			onReplaced(errLeaseExpired)
			return
		case <-ticker.C:
			renewContext, cancel := context.WithDeadline(ctx, deadline)
			response, err := updateLease(
				renewContext,
				options,
				request,
				checkpoint.get(),
			)
			cancel()
			if err == nil {
				if !response.LeaseExpiresAt.After(time.Now()) {
					onReplaced(errLeaseExpired)
					return
				}
				deadline = response.LeaseExpiresAt
				if !leaseTimer.Stop() {
					select {
					case <-leaseTimer.C:
					default:
					}
				}
				leaseTimer.Reset(time.Until(deadline))
				continue
			}
			if ctx.Err() != nil {
				return
			}
			if leaseWasReplaced(err) {
				onReplaced(err)
				return
			}
			if !time.Now().Before(deadline) {
				onReplaced(errors.Join(errLeaseExpired, err))
				return
			}
			fmt.Fprintf(
				os.Stderr,
				"ComfyUI Worker 租约续期失败（请求 %s）：%v\n",
				request.ID,
				err,
			)
		}
	}
}

func checkpointPromptID(checkpoint jsonMap) string {
	return firstNonEmpty(
		stringValue(checkpoint["promptId"]),
		stringValue(checkpoint["prompt_id"]),
	)
}

// recoverSubmittedPromptID 按原提交幂等键（client_id / mfncanvas_request_id）查询 ComfyUI 队列与历史核对中断提交。
func recoverSubmittedPromptID(ctx context.Context, comfy, requestID string) (string, error) {
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return "", errors.New("缺少提交幂等键")
	}
	root := strings.TrimRight(comfy, "/")
	var queueErr error
	var queue jsonMap
	if err := requestComfyJSONContext(ctx, http.MethodGet, root+"/queue", nil, &queue); err != nil {
		queueErr = err
	} else {
		for _, key := range []string{"queue_running", "queue_pending"} {
			for _, item := range sliceValue(queue[key]) {
				if promptID := promptIDFromQueueItem(item, requestID); promptID != "" {
					return promptID, nil
				}
			}
		}
	}
	var historyErr error
	var history jsonMap
	if err := requestComfyJSONContext(ctx, http.MethodGet, root+"/history", nil, &history); err != nil {
		historyErr = err
	} else if promptID := promptIDFromHistory(history, requestID); promptID != "" {
		return promptID, nil
	}
	if queueErr != nil && historyErr != nil {
		return "", errors.Join(queueErr, historyErr)
	}
	return "", nil
}

func promptIDFromQueueItem(raw any, requestID string) string {
	if !promptSlotMatchesRequest(raw, requestID) {
		return ""
	}
	if slots := sliceValue(raw); len(slots) >= 2 {
		return stringValue(slots[1])
	}
	item, ok := mapValue(raw)
	if !ok {
		return ""
	}
	return firstNonEmpty(stringValue(item["prompt_id"]), stringValue(item["promptId"]))
}

func promptIDFromHistory(history jsonMap, requestID string) string {
	for promptID, raw := range history {
		entry, ok := mapValue(raw)
		if !ok {
			continue
		}
		if prompt, exists := entry["prompt"]; exists && promptSlotMatchesRequest(prompt, requestID) {
			if slots := sliceValue(prompt); len(slots) >= 2 {
				if id := stringValue(slots[1]); id != "" {
					return id
				}
			}
			if strings.TrimSpace(promptID) != "" {
				return strings.TrimSpace(promptID)
			}
		}
		if promptExtraMatches(entry["extra_data"], requestID) || promptExtraMatches(entry, requestID) {
			if strings.TrimSpace(promptID) != "" {
				return strings.TrimSpace(promptID)
			}
		}
	}
	return ""
}

func promptSlotMatchesRequest(raw any, requestID string) bool {
	if slots := sliceValue(raw); len(slots) >= 4 {
		if promptExtraMatches(slots[3], requestID) {
			return true
		}
	}
	item, ok := mapValue(raw)
	if !ok {
		return false
	}
	return promptExtraMatches(item["extra_data"], requestID) || promptExtraMatches(item, requestID)
}

func promptExtraMatches(raw any, requestID string) bool {
	item, ok := mapValue(raw)
	if !ok {
		return false
	}
	for _, key := range []string{"client_id", "clientId", "mfncanvas_request_id", "requestId"} {
		if strings.TrimSpace(stringValue(item[key])) == requestID {
			return true
		}
	}
	return false
}
