package dto

import "time"

type OrderFilter struct {
	UserID, Model, ChannelID, Capability string
	From, To                             time.Time
}
