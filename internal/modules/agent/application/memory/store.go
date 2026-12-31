package memory

import (
	"context"
	"errors"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

// ErrDuplicateKey 是仓储适配层在发生唯一约束冲突时可返回的哨兵错误。
var ErrDuplicateKey = errors.New("duplicate key")

// Store 声明 memory 子包所需的极窄持久化接口，彻底隔离 repository 与 gorm。
type Store interface {
	Transaction(ctx context.Context, fn func(tx Store) error) error

	EnsureMemoryDocument(ctx context.Context, userID string, now time.Time) error
	GetMemoryDocument(ctx context.Context, userID string) (*agentmodel.AgentMemoryDocument, bool, error)
	GetMemoryDocumentForUpdate(ctx context.Context, userID string) (*agentmodel.AgentMemoryDocument, bool, error)
	SaveMemoryDocument(ctx context.Context, doc *agentmodel.AgentMemoryDocument) error
	UpdateMemoryDocumentMode(ctx context.Context, userID, mode string, now time.Time) error

	CreateMemoryRevision(ctx context.Context, revision *agentmodel.AgentMemoryRevision) error
	SaveMemoryRevision(ctx context.Context, revision *agentmodel.AgentMemoryRevision) error
	GetMemoryRevision(ctx context.Context, userID, id string) (*agentmodel.AgentMemoryRevision, bool, error)
	FindMemoryRevisionByCall(ctx context.Context, userID, runID, callID string) (*agentmodel.AgentMemoryRevision, bool, error)
	ListMemoryRevisions(ctx context.Context, userID, status string, limit int) ([]agentmodel.AgentMemoryRevision, error)
	CountPendingMemoryRevisions(ctx context.Context, userID string) (int64, error)
	CountMemoryRevisionsForRun(ctx context.Context, userID, runID string) (int64, error)
	TrimMemoryRevisions(ctx context.Context, userID string, keep int) error

	GetProfile(ctx context.Context, userID, scope, canvasID string) (*agentmodel.AgentProfile, bool, error)
	GetProfileForUpdate(ctx context.Context, userID, scope, canvasID string) (*agentmodel.AgentProfile, bool, error)
	CreateProfile(ctx context.Context, profile *agentmodel.AgentProfile) error
	SaveProfile(ctx context.Context, profile *agentmodel.AgentProfile) error
	ListProfiles(ctx context.Context, userID string) ([]agentmodel.AgentProfile, error)

	GetCanvasMemorySettings(ctx context.Context, userID, canvasID string) (*agentmodel.AgentCanvasMemorySettings, bool, error)
	GetCanvasMemorySettingsForUpdate(ctx context.Context, userID, canvasID string) (*agentmodel.AgentCanvasMemorySettings, bool, error)
	CreateCanvasMemorySettings(ctx context.Context, row *agentmodel.AgentCanvasMemorySettings) error
	SaveCanvasMemorySettings(ctx context.Context, row *agentmodel.AgentCanvasMemorySettings) error

	ListMemoryCandidates(ctx context.Context, userID, canvasID, status string, limit int) ([]agentmodel.AgentMemoryCandidate, error)
	ListMemoryCandidatesForUpdateByIDs(ctx context.Context, userID, canvasID string, ids []string) ([]agentmodel.AgentMemoryCandidate, error)
	ListMemoryCandidateFingerprints(ctx context.Context, userID, canvasID string, statuses []string) ([]string, error)
	CreateMemoryCandidates(ctx context.Context, items []agentmodel.AgentMemoryCandidate) error
	UpdateMemoryCandidatesStatus(ctx context.Context, userID, canvasID string, ids []string, status string, decidedAt time.Time) error
	TrimPendingMemoryCandidates(ctx context.Context, userID, canvasID string, keep int) error

	ListRecentCompletedRuns(ctx context.Context, userID, excludeRunID string, limit int) ([]agentdto.AgentRun, error)
	ListMemoryDocuments(ctx context.Context, userID string, page, pageSize int) ([]agentmodel.AgentMemoryDocument, int64, int, int, error)
	DeleteUserMemoryData(ctx context.Context, userID string) error
}
