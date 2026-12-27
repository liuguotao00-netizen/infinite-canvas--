package dto

const (
	UserStorageGrantSourceAdmin   = "admin"
	UserStorageGrantSourcePayment = "payment"

	UploadReservationWhole = "whole"
	UploadReservationChunk = "chunk"

	UploadReservationStatusActive   = "active"
	UploadReservationStatusConsumed = "consumed"
	UploadReservationStatusReleased = "released"
)

// UserStorageGrant 账号文件扩容（管理员赠送或购买）。
type UserStorageGrant struct {
	ID             string `json:"id"`
	UserID         string `json:"userId"`
	Source         string `json:"source"`
	Bytes          int64  `json:"bytes"`
	DurationDays   int    `json:"durationDays"`
	StartsAt       string `json:"startsAt"`
	ExpiresAt      string `json:"expiresAt"`
	Note           string `json:"note"`
	CreatedBy      string `json:"createdBy"`
	CreatedAt      string `json:"createdAt"`
	RevokedAt      string `json:"revokedAt"`
	RevokedBy      string `json:"revokedBy"`
	RevokeReason   string `json:"revokeReason"`
	PaymentOrderID string `json:"paymentOrderId"`
	ProductID      string `json:"productId"`
	ProductName    string `json:"productName"`
	ReferenceKey   string `json:"referenceKey"`
}
