// Code generated for explicit table ownership; DO NOT EDIT manually.
package model

// TableName 显式声明持久化表名，保证模型与 00001 schema 及表归属唯一性检查一致。
func (ResourceOffloadJob) TableName() string   { return "resource_offload_jobs" }
func (ResourceDeletionJob) TableName() string  { return "resource_deletion_jobs" }
func (Resource) TableName() string             { return "resources" }
func (ResourceReference) TableName() string    { return "resource_references" }
func (StorageLocation) TableName() string      { return "storage_locations" }
func (StorageSetting) TableName() string       { return "storage_settings" }
func (UserStorageGrant) TableName() string     { return "user_storage_grants" }
func (UserStorageState) TableName() string     { return "user_storage_states" }
func (UserDailyUploadUsage) TableName() string { return "user_daily_upload_usages" }
func (UploadReservation) TableName() string    { return "upload_reservations" }
