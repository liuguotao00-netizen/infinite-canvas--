package logs

import (
	context "context"
	json "encoding/json"

	logsdto "mfncanvas/internal/modules/logs/dto"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	UserFromContext          func(ctx context.Context) (userprincipal.AuthUser, bool)
	GenerationLogUseCases    GenerationLogUseCases
	ClientDiagnosticUseCases ClientDiagnosticUseCases
}

type GenerationLogUseCases struct {
	CurrentUserVideoGenerationLogs       func(ctx context.Context) ([]json.RawMessage, error)
	SaveCurrentUserVideoGenerationLogs   func(ctx context.Context, raws []json.RawMessage) ([]json.RawMessage, error)
	DeleteCurrentUserVideoGenerationLogs func(ctx context.Context, ids []string) error
	CurrentUserImageGenerationLogs       func(ctx context.Context) ([]json.RawMessage, error)
	SaveCurrentUserImageGenerationLogs   func(ctx context.Context, raws []json.RawMessage) ([]json.RawMessage, error)
	DeleteCurrentUserImageGenerationLogs func(ctx context.Context, ids []string) error
}

type ClientDiagnosticUseCases struct {
	CreateClientDiagnosticReport   func(ctx context.Context, actor userprincipal.Actor, req logsdto.CreateClientDiagnosticReportRequest) (*logsdto.CreateClientDiagnosticReportResult, error)
	ListClientDiagnosticReports    func(ctx context.Context, actor userprincipal.Actor, filter logsdto.ClientDiagnosticReportFilter) (*logsdto.ClientDiagnosticReportPage, error)
	GetClientDiagnosticReport      func(ctx context.Context, actor userprincipal.Actor, id string) (*logsdto.ClientDiagnosticReportDetail, error)
	CleanupClientDiagnosticReports func(ctx context.Context, actor userprincipal.Actor, retentionDays int) (*logsdto.DeleteClientDiagnosticReportsResult, error)
}
