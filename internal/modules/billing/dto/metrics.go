package dto

type OrderMetric struct {
	ID, Status, ModelKey, Capability, SettledAt, CreatedAt string
	ActualAmountMicrocredits, CostMicrocredits             int64
	CostConfigured                                         bool
}
