import type { CanvasOperation, CanvasOperationsRequest, CanvasOperationsResult } from "@/services/api/user-data";

const batchLimit = 500;

export type CanvasMutationBatchState = {
    request: CanvasOperationsRequest;
    remainingOperations?: CanvasOperation[];
};

/** 每批发送前持久化；超过 500 条按影策规则切批，后批带上批 revision。 */
export async function submitCanvasMutationBatches(
    state: CanvasMutationBatchState,
    deps: {
        persist: () => Promise<void>;
        assertSession: () => void;
        send: (request: CanvasOperationsRequest) => Promise<CanvasOperationsResult>;
        newId: () => string;
    },
) {
    deps.assertSession();
    if (state.request.operations.length > batchLimit) {
        state.remainingOperations = [...state.request.operations.slice(batchLimit), ...(state.remainingOperations || [])];
        state.request = { ...state.request, operations: state.request.operations.slice(0, batchLimit) };
    }
    for (;;) {
        await deps.persist();
        deps.assertSession();
        const response = await deps.send(state.request);
        deps.assertSession();
        if (!Number.isSafeInteger(response.revision) && !Number.isSafeInteger(response.project?.revision)) {
            throw new Error("服务端未返回有效画布版本");
        }
        if (!state.remainingOperations?.length) return response;
        const revision = response.revision || response.project.revision;
        state.request = {
            ...state.request,
            mutationId: deps.newId(),
            baseRevision: revision,
            operations: state.remainingOperations.slice(0, batchLimit),
        };
        state.remainingOperations = state.remainingOperations.slice(batchLimit);
    }
}
