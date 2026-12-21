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

const WorkflowTaskTimeout = time.Hour

var ErrWorkflowTaskNotFound = errors.New("工作流任务不存在")
