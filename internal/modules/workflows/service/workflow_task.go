package service

import (
	"errors"

	"time"
)

type WorkflowTaskResult struct {
	ID       string   `json:"id"`
	Status   string   `json:"status"`
	Progress int      `json:"progress"`
	URLs     []string `json:"urls,omitempty"`
	Error    string   `json:"error,omitempty"`
}

const (
	WorkflowTaskTimeout = time.Hour
	// RunningHubTaskMaxDuration 是已拿到上游任务 ID 的 RunningHub 工作流有界总超时，
	// 超时后收敛为 failed + unknown + 账单 uncertain，避免上游永久挂起导致无限轮询。
	RunningHubTaskMaxDuration = 6 * time.Hour
)

var ErrWorkflowTaskNotFound = errors.New("工作流任务不存在")
