package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	settingsdto "mfncanvas/internal/modules/settings/dto"

	workflowsmodel "mfncanvas/internal/modules/workflows/model"
	"time"
)

const ComfyBridgeLeaseDuration = 90 * time.Second

type ComfyBridgeSummary struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Online       bool           `json:"online"`
	Enabled      bool           `json:"enabled"`
	LastSeenAt   *time.Time     `json:"lastSeenAt,omitempty"`
	Capabilities map[string]any `json:"capabilities,omitempty"`
}

type ComfyBridgeRegistration struct {
	Bridge ComfyBridgeSummary `json:"bridge"`
	Token  string             `json:"token"`
}

type ComfyBridgeJob struct {
	ID             string         `json:"id"`
	Kind           string         `json:"kind"`
	TaskID         string         `json:"taskId,omitempty"`
	BridgeID       string         `json:"bridgeId"`
	Payload        map[string]any `json:"payload"`
	Checkpoint     map[string]any `json:"checkpoint,omitempty"`
	LeaseToken     string         `json:"leaseToken"`
	LeaseExpiresAt time.Time      `json:"leaseExpiresAt"`
	CreatedAt      time.Time      `json:"createdAt"`
}

type ComfyBridgeInspectInput struct {
	BridgeID     string         `json:"bridgeId"`
	WorkflowID   string         `json:"workflowId"`
	WorkflowJSON map[string]any `json:"workflowJson,omitempty"`
	Capability   string         `json:"capability"`
}

type ComfyBridgeInspectResult struct {
	WorkflowJSON  map[string]any                     `json:"workflowJson"`
	WorkflowGraph map[string]any                     `json:"workflowGraph,omitempty"`
	Fields        []settingsdto.WorkflowFieldMapping `json:"fields"`
}

func BuildComfyBridgeSummary(bridge workflowsmodel.ComfyBridge) ComfyBridgeSummary {
	summary := ComfyBridgeSummary{ID: bridge.ID, Name: bridge.Name, Enabled: bridge.Enabled, LastSeenAt: bridge.LastSeenAt, Online: bridge.Enabled && bridge.LastSeenAt != nil && time.Since(*bridge.LastSeenAt) < 90*time.Second}
	if bridge.CapabilitiesJSON != "" {
		_ = json.Unmarshal([]byte(bridge.CapabilitiesJSON), &summary.Capabilities)
	}
	return summary
}

func ComfyBridgeTokenHash(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}
