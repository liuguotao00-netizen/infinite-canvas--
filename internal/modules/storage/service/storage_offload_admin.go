package service

import (
	storagedto "mfncanvas/internal/modules/storage/dto"
)

// AdminOffloadJobList 补传队列分页结果。
type AdminOffloadJobList struct {
	Items []storagedto.ResourceOffloadJob `json:"items"`
	Total int64                           `json:"total"`
}
