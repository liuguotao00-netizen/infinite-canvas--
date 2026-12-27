package admin

import (
	adminsvc "mfncanvas/internal/modules/admin/service"
)

// AdminUserView 复用 admin/service 的管理端用户响应视图。
type AdminUserView = adminsvc.AdminUserView

// AdminUserListResponse 管理端用户分页响应。
type AdminUserListResponse struct {
	Items []AdminUserView `json:"items"`
	Total int64           `json:"total"`
}

// AdminUserSaveRequest 是管理端保存用户的严格请求 DTO：只允许 id/username/displayName/phone/role/status/userGroup/password。
type AdminUserSaveRequest struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Phone       string `json:"phone"`
	Role        string `json:"role"`
	Status      string `json:"status"`
	UserGroup   string `json:"userGroup"`
	Password    string `json:"password"`
}

// AdminUserDetailView 复用 admin/service 的用户详情聚合视图。
type AdminUserDetailView = adminsvc.AdminUserDetailView
