package service

import (
	"time"
)

type ChannelProtocolSuggestion struct {
	Protocol   string     `json:"protocol,omitempty"`
	Source     string     `json:"source"`
	Reason     string     `json:"reason,omitempty"`
	Candidates []string   `json:"candidates"`
	SelectedAt *time.Time `json:"selectedAt,omitempty"`
}
