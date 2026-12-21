package service

import "encoding/json"

type UserConfigPayload struct {
	ModelConfig      json.RawMessage `json:"modelConfig,omitempty"`
	SyncCapabilities map[string]bool `json:"syncCapabilities,omitempty"`
}
