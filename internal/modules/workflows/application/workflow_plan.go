package application

import (
	"encoding/json"
	"errors"
	"strings"

	workflowssvc "mfncanvas/internal/modules/workflows/service"
)

const workflowPlanVersion = 1

// WorkflowPlan 是 Prepare 阶段冻结的不可变工作流执行计划；Submit 只读取计划，不重新解析字段/默认值。
type WorkflowPlan struct {
	Version          int                             `json:"version"`
	Provider         string                          `json:"provider"`
	Protocol         string                          `json:"protocol,omitempty"`
	ProtocolRelease  string                          `json:"protocolRelease,omitempty"`
	ModelKey         string                          `json:"modelKey"`
	ModelName        string                          `json:"modelName"`
	ChannelID        string                          `json:"channelId"`
	ChannelName      string                          `json:"channelName"`
	ChannelKeyID     string                          `json:"channelKeyId,omitempty"`
	ChannelKeyMasked string                          `json:"channelKeyMasked,omitempty"`
	ChannelBaseURL   string                          `json:"channelBaseUrl,omitempty"`
	ChannelAPIFormat string                          `json:"channelApiFormat,omitempty"`
	BridgeID         string                          `json:"bridgeId,omitempty"`
	Kind             string                          `json:"kind"`
	Capability       string                          `json:"capability"`
	Entry            WorkflowEntry                   `json:"entry"`
	Input            workflowssvc.WorkflowRunInput   `json:"input"`
	Overrides        []workflowssvc.WorkflowOverride `json:"overrides,omitempty"`
}

func encodeWorkflowPlan(plan WorkflowPlan) (string, error) {
	plan.Version = workflowPlanVersion
	raw, err := json.Marshal(plan)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func decodeWorkflowPlan(raw string) (WorkflowPlan, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return WorkflowPlan{}, errors.New("工作流任务缺少预建执行计划，无法提交")
	}
	var plan WorkflowPlan
	if err := json.Unmarshal([]byte(raw), &plan); err != nil {
		return WorkflowPlan{}, errors.New("工作流任务执行计划已损坏，无法提交")
	}
	if plan.Version != workflowPlanVersion || strings.TrimSpace(plan.Provider) == "" || strings.TrimSpace(plan.ModelName) == "" || strings.TrimSpace(plan.ChannelID) == "" {
		return WorkflowPlan{}, errors.New("工作流任务执行计划无效，请重新创建任务")
	}
	return plan, nil
}
