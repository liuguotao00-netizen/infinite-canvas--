package generation

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
)

func TestListTasksContractSupportsProjectIdPaginationAndFilters(t *testing.T) {
	captured := struct {
		query generationdto.TaskListQuery
	}{}
	endpoints := Endpoints{
		UserFromContext: func(context.Context) (AuthUser, bool) {
			return AuthUser{ID: "u1", Role: "user"}, true
		},
		TasksUseCases: TasksUseCases{
			ListTasksPublic: func(query generationdto.TaskListQuery) ([]generationsvc.TaskSummary, error) {
				if query.UserID != "u1" {
					t.Fatalf("userID = %q", query.UserID)
				}
				captured.query = query
				return []generationsvc.TaskSummary{{ID: "task-1", ProjectID: query.ProjectID, Type: "canvas_image", Status: "queued"}}, nil
			},
		},
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/tasks?type=canvas_image&type=video&source=canvas&projectId=project-1&page=2&pageSize=3&activeOnly=true", nil)
	recorder := httptest.NewRecorder()
	endpoints.ListTasks(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if captured.query.ProjectID != "project-1" || captured.query.Page != 2 || captured.query.PageSize != 3 || !captured.query.ActiveOnly ||
		len(captured.query.Types) != 2 || len(captured.query.Sources) != 1 || captured.query.Sources[0] != "canvas" {
		t.Fatalf("captured = %#v", captured.query)
	}
	var envelope struct {
		Code int `json:"code"`
		Data []struct {
			ID        string `json:"id"`
			ProjectID string `json:"projectId"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Code != 0 || len(envelope.Data) != 1 || envelope.Data[0].ProjectID != "project-1" {
		t.Fatalf("response = %s", recorder.Body.String())
	}
}

func TestListTasksContractRejectsInvalidStatusFilters(t *testing.T) {
	endpoints := Endpoints{
		UserFromContext: func(context.Context) (AuthUser, bool) {
			return AuthUser{ID: "u1", Role: "user"}, true
		},
		TasksUseCases: TasksUseCases{
			ListTasksPublic: func(generationdto.TaskListQuery) ([]generationsvc.TaskSummary, error) {
				t.Fatal("invalid filters must be rejected before reaching use cases")
				return nil, nil
			},
		},
	}
	for _, target := range []string{
		"/api/v1/tasks?status=unknown",
		"/api/v1/tasks?activeOnly=maybe",
	} {
		recorder := httptest.NewRecorder()
		endpoints.ListTasks(recorder, httptest.NewRequest(http.MethodGet, target, nil))
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("%s status=%d body=%s", target, recorder.Code, recorder.Body.String())
		}
	}
}
