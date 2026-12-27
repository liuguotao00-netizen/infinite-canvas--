// Code generated for explicit table ownership; DO NOT EDIT manually.
package model

// TableName 显式声明持久化表名，保证模型与 00001 schema 及表归属唯一性检查一致。
func (BillingOrder) TableName() string      { return "billing_orders" }
func (CreditAccount) TableName() string     { return "credit_accounts" }
func (CreditLedgerEntry) TableName() string { return "credit_ledger_entries" }
func (MembershipPeriod) TableName() string  { return "membership_periods" }
func (RedeemBatch) TableName() string       { return "redeem_batches" }
func (RedeemCode) TableName() string        { return "redeem_codes" }
func (TopupProduct) TableName() string      { return "topup_products" }
