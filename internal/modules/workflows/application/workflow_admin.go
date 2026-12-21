package application

import (
	workflowsrepository "mfncanvas/internal/modules/workflows/repository"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
)

func (svc Service) ListAdminCreativeWorkflows(catalog string) ([]workflowssvc.CreativeWorkflowPayload, error) {
	store := svc.store
	records, err := workflowsrepository.NewStore(store).ListAdminCreativeWorkflows(catalog)
	if err != nil {
		return nil, err
	}
	return svc.workflowPayloadsFromRecords(store, records, ""), nil
}
