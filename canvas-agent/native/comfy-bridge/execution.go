package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxWorkflowFileBytes int64 = 16 << 20

var comfyHistoryPollInterval = 1500 * time.Millisecond

func inspectWorkflow(ctx context.Context, options bridgeOptions, payload jsonMap) (jsonMap, error) {
	source, err := loadWorkflowSource(options, payload)
	if err != nil {
		return nil, err
	}
	workflow, err := normalizeWorkflow(ctx, options.Comfy, source)
	if err != nil {
		return nil, err
	}
	if !isComfyAPIWorkflow(workflow) {
		return nil, errors.New("未找到可执行的 ComfyUI API 节点")
	}
	result := jsonMap{
		"workflowJson": workflow,
		"fields":       discoverWorkflowFields(workflow, stringValue(payload["capability"])),
	}
	if graph := discoverWorkflowGraph(source); len(graph) > 0 {
		result["workflowGraph"] = graph
	}
	return result, nil
}

func runComfyRequestFromCheckpoint(
	ctx context.Context,
	options bridgeOptions,
	store *recoveryStore,
	payload jsonMap,
	requestID string,
	promptID string,
	beforeSubmit func() error,
	onPromptID func(string) error,
) (jsonMap, error) {
	mode := stringValue(payload["mode"])
	if mode == "" {
		mode = "image"
	}
	if promptID == "" {
		workflow, err := loadWorkflow(ctx, options, payload)
		if err != nil {
			return nil, err
		}
		fields := sliceValue(payload["workflowFields"])
		if len(fields) == 0 {
			fields = discoverWorkflowFields(workflow, mode)
			payload["workflowFields"] = fields
		}
		if err := validateWorkflowMediaInputs(fields, payload); err != nil {
			return nil, err
		}
		files, err := uploadReferences(ctx, options.Comfy, payload)
		if err != nil {
			return nil, err
		}
		if err := applyWorkflowFields(workflow, payload, files); err != nil {
			return nil, err
		}
		stripCanvasAnnotationNodes(workflow)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if beforeSubmit != nil {
			if err := beforeSubmit(); err != nil {
				return nil, fmt.Errorf("保存 ComfyUI 提交状态失败：%w", err)
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		promptID, err = submitPrompt(ctx, options.Comfy, requestID, workflow)
		if err != nil {
			if comfySubmissionResultUnknown(err) {
				return nil, &submissionUnknownError{cause: err}
			}
			return nil, &submissionRejectedError{cause: err}
		}
		if onPromptID != nil {
			if err := onPromptID(promptID); err != nil {
				return nil, fmt.Errorf("保存 ComfyUI prompt_id 失败：%w", err)
			}
		}
	}
	history, err := waitForHistoryContext(ctx, options.Comfy, promptID)
	if err != nil {
		return nil, err
	}
	return collectResult(store, mode, history)
}

func workflowRoot(options bridgeOptions) string {
	if options.WorkflowDir != "" {
		absolute, _ := filepath.Abs(options.WorkflowDir)
		return absolute
	}
	current, _ := os.Getwd()
	return filepath.Join(current, "workflows")
}

func listWorkflowFiles(options bridgeOptions) ([]jsonMap, error) {
	root := workflowRoot(options)
	output := make([]jsonMap, 0)
	err := filepath.WalkDir(root, func(filePath string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, os.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		if len(output) >= 500 || entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".json") || strings.HasSuffix(strings.ToLower(entry.Name()), ".config.json") {
			return nil
		}
		relative, _ := filepath.Rel(root, filePath)
		workflowID := filepath.ToSlash(relative)
		output = append(output, jsonMap{"workflowId": workflowID, "title": strings.TrimSuffix(workflowID, filepath.Ext(workflowID))})
		return nil
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	sortWorkflowList(output)
	return output, nil
}

func isComfyAPIWorkflow(workflow jsonMap) bool {
	if len(workflow) == 0 {
		return false
	}
	for _, rawNode := range workflow {
		node, ok := mapValue(rawNode)
		if !ok || strings.TrimSpace(stringValue(node["class_type"])) == "" {
			continue
		}
		if _, ok := mapValue(node["inputs"]); ok {
			return true
		}
	}
	return false
}

func loadWorkflow(ctx context.Context, options bridgeOptions, payload jsonMap) (jsonMap, error) {
	source, err := loadWorkflowSource(options, payload)
	if err != nil {
		return nil, err
	}
	return normalizeWorkflow(ctx, options.Comfy, source)
}

func loadWorkflowSource(options bridgeOptions, payload jsonMap) (jsonMap, error) {
	if raw, ok := mapValue(payload["workflowJson"]); ok && len(raw) > 0 {
		return cloneMap(unwrapWorkflow(raw))
	}
	workflowID := strings.TrimSpace(stringValue(payload["workflowId"]))
	if workflowID == "" {
		return nil, errors.New("任务没有 workflowJson 或 workflowId")
	}
	if !strings.HasSuffix(strings.ToLower(workflowID), ".json") {
		workflowID += ".json"
	}
	root := workflowRoot(options)
	filePath, err := filepath.Abs(filepath.Join(root, filepath.FromSlash(workflowID)))
	if err != nil {
		return nil, err
	}
	rootAbs, _ := filepath.Abs(root)
	relative, err := filepath.Rel(rootAbs, filePath)
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
		return nil, errors.New("workflowId 路径不合法")
	}
	realRoot, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return nil, err
	}
	realFile, err := filepath.EvalSymlinks(filePath)
	if err != nil {
		return nil, err
	}
	realRelative, err := filepath.Rel(realRoot, realFile)
	if err != nil || realRelative == "." || realRelative == ".." || strings.HasPrefix(realRelative, ".."+string(filepath.Separator)) || filepath.IsAbs(realRelative) {
		return nil, errors.New("workflowId 不能指向 workflows 目录之外")
	}
	return readWorkflowFile(realFile)
}

func normalizeWorkflow(ctx context.Context, comfy string, source jsonMap) (jsonMap, error) {
	source = unwrapWorkflow(source)
	if len(sliceValue(source["nodes"])) == 0 {
		return cloneMap(source)
	}
	var objectInfo jsonMap
	if err := requestComfyJSONContext(ctx, http.MethodGet, strings.TrimRight(comfy, "/")+"/object_info", nil, &objectInfo); err != nil {
		return nil, fmt.Errorf("读取 ComfyUI 节点定义失败：%w", err)
	}
	converted, err := convertComfyCanvasWorkflow(source, objectInfo)
	if err != nil {
		return nil, err
	}
	return cloneMap(converted)
}

// readWorkflowFile 读取并解析本地工作流 JSON，硬上限 16MiB 防止大文件引发 OOM。
func readWorkflowFile(filePath string) (jsonMap, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if info, statErr := file.Stat(); statErr == nil && info.Size() > maxWorkflowFileBytes {
		return nil, errors.New("工作流文件超过 16MB 上限")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxWorkflowFileBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxWorkflowFileBytes {
		return nil, errors.New("工作流文件超过 16MB 上限")
	}
	var value jsonMap
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, err
	}
	return unwrapWorkflow(value), nil
}

func unwrapWorkflow(value jsonMap) jsonMap {
	current := value
	for index := 0; index < 3; index++ {
		if nested, ok := mapValue(firstValue(current["prompt"], current["workflow"])); ok {
			current = nested
			continue
		}
		if text := stringValue(firstValue(current["prompt"], current["workflow"])); text != "" {
			var nested jsonMap
			if json.Unmarshal([]byte(text), &nested) == nil {
				current = nested
				continue
			}
		}
		if raw, ok := mapValue(current["raw"]); ok {
			current = raw
			continue
		}
		break
	}
	return current
}

func submitPrompt(
	ctx context.Context,
	comfy string,
	requestID string,
	workflow jsonMap,
) (string, error) {
	// 使用服务端任务请求 ID 派生的稳定 client_id 作为 ComfyUI 提交幂等键，并在 extra_data 留痕；
	// 恢复中断提交时按同一幂等键查询 ComfyUI queue/history 核对，绝不换键重发。
	clientID := strings.TrimSpace(requestID)
	if clientID == "" {
		clientID = randomID()
	}
	body := jsonMap{
		"prompt":     workflow,
		"client_id":  clientID,
		"extra_data": jsonMap{"client_id": clientID, "mfncanvas_request_id": clientID},
	}
	var response jsonMap
	if err := requestComfyJSONContext(
		ctx,
		http.MethodPost,
		comfy+"/prompt",
		body,
		&response,
	); err != nil {
		return "", fmt.Errorf("ComfyUI 提交工作流失败：%w", err)
	}
	promptID := stringValue(response["prompt_id"])
	if promptID == "" {
		// 2xx 但缺 prompt_id：上游可能已创建任务，按结果未知处理。
		return "", &submissionUnknownError{cause: errors.New("ComfyUI 未返回 prompt_id")}
	}
	return promptID, nil
}

func waitForHistoryContext(
	ctx context.Context,
	comfy, promptID string,
) (jsonMap, error) {
	deadline := time.Now().Add(time.Hour)
	emptyOutputPolls := 0
	for time.Now().Before(deadline) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var payload jsonMap
		if err := requestComfyJSONContext(
			ctx,
			http.MethodGet,
			comfy+"/history/"+url.PathEscape(promptID),
			nil,
			&payload,
		); err == nil {
			if history, ok := mapValue(payload[promptID]); ok {
				completed, err := completedHistory(history)
				if err != nil {
					return nil, err
				}
				if completed {
					return history, nil
				}
				if historyCompletedWithoutOutputs(history) {
					emptyOutputPolls++
					if emptyOutputPolls >= 10 {
						// ComfyUI 已完成执行但无产物输出：已产生上游执行，必须按 unknown 交人工核对，不得自动退款。
						return nil, &submissionUnknownError{cause: errors.New("ComfyUI 工作流已完成，但没有返回可下载产物；请检查启用的输出节点")}
					}
				} else {
					emptyOutputPolls = 0
				}
			}
		}
		if !sleepContext(ctx, comfyHistoryPollInterval) {
			return nil, ctx.Err()
		}
	}
	// 已拿 promptID 后等待超时：无法证明上游未执行成功，必须按 unknown 收敛，不得自动退款。
	return nil, &submissionUnknownError{cause: errors.New("ComfyUI 任务超时")}
}

func historyCompletedWithoutOutputs(history jsonMap) bool {
	status, _ := mapValue(history["status"])
	statusText := strings.ToLower(firstNonEmpty(stringValue(status["status_str"]), stringValue(status["status"])))
	completed := boolValue(status["completed"]) || statusText == "success"
	outputs, _ := mapValue(history["outputs"])
	return completed && statusText == "success" && len(outputs) == 0
}

func completedHistory(history jsonMap) (bool, error) {
	status, _ := mapValue(history["status"])
	statusText := strings.ToLower(firstNonEmpty(stringValue(status["status_str"]), stringValue(status["status"])))
	completed := boolValue(status["completed"]) || statusText == "success" || statusText == "error" || statusText == "failed"
	outputs, _ := mapValue(history["outputs"])
	if len(outputs) > 0 && statusText == "" {
		return true, nil
	}
	if !completed {
		return false, nil
	}
	if statusText == "error" || statusText == "failed" {
		return false, &upstreamFailedError{cause: fmt.Errorf("ComfyUI 工作流执行失败：%.500s", stringValue(firstValue(status["messages"], statusText)))}
	}
	// ComfyUI can publish status=success before persisting the output map.
	// Keep polling so a transient empty output is not reported as a failed task.
	if len(outputs) == 0 {
		return false, nil
	}
	return true, nil
}
