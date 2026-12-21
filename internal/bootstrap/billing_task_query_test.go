package bootstrap

import (
	"context"
	"testing"

	billingsvc "mfncanvas/internal/modules/billing/service"
	generationapp "mfncanvas/internal/modules/generation/application"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	workflowsapp "mfncanvas/internal/modules/workflows/application"
	"mfncanvas/internal/platform/database"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func TestBillingTaskQuerierDispatchesByExecutionKind(t *testing.T) {
	store := database.OpenTestDB(t)
	standard := generationdto.Task{
		ID: "task-std-q", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusRunning,
		ExecutionKind: generationdto.ExecutionKindStandard,
	}
	draft := generationdto.Task{
		ID: "task-draft-q", UserID: "u1", Type: "canvas_text", Status: taskstate.TaskStatusRunning,
		ExecutionKind: generationdto.ExecutionKindAgentDraft,
	}
	if err := generationrepository.NewStore(store).CreateTask(&standard); err != nil {
		t.Fatal(err)
	}
	if err := generationrepository.NewStore(store).CreateTask(&draft); err != nil {
		t.Fatal(err)
	}
	querier := newBillingTaskQuerier(generationapp.New(store, generationapp.Deps{}), workflowsapp.New(store, workflowsapp.Deps{}))
	std, err := querier.QueryTask(context.Background(), billingsvc.TaskExecutorQueryRequest{
		TaskID: standard.ID, UserID: "u1", ExecutionKind: generationdto.ExecutionKindStandard,
	})
	if err != nil {
		t.Fatal(err)
	}
	if std.Kind != billingsvc.TaskQueryPending {
		t.Fatalf("standard=%+v", std)
	}
	got, err := querier.QueryTask(context.Background(), billingsvc.TaskExecutorQueryRequest{
		TaskID: draft.ID, UserID: "u1", ExecutionKind: generationdto.ExecutionKindAgentDraft,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != billingsvc.TaskQueryUnsupported {
		t.Fatalf("draft=%+v", got)
	}
}

func TestBindBillingHTTPUsesQuerierReconcile(t *testing.T) {
	store := database.OpenTestDB(t)
	querier := &stubBootstrapQuerier{result: billingsvc.TaskExecutorQueryResult{Kind: billingsvc.TaskQueryUnsupported}}
	endpoints := bindBillingHTTP(store, billingBindings{Querier: querier}, billingsvc.MembershipService{}, billingsvc.TopupService{}, nil)
	if endpoints.CreditOpsUseCases.ReconcileBillingOrder == nil || endpoints.CreditOpsUseCases.BatchReviewOrders == nil {
		t.Fatal("billing endpoints missing")
	}
}

type stubBootstrapQuerier struct {
	result billingsvc.TaskExecutorQueryResult
}

func (s *stubBootstrapQuerier) QueryTask(context.Context, billingsvc.TaskExecutorQueryRequest) (billingsvc.TaskExecutorQueryResult, error) {
	return s.result, nil
}
