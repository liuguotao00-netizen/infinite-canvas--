import type { CanvasOperation, CanvasOperationsRequest, CanvasOperationsResult } from "@/shared/api/user-data";

const batchLimit = 500;

export type CanvasMutationBatchState = {
    request: CanvasOperationsRequest;
    remainingOperations?: CanvasOperation[];
    /** 逻辑变更已自动修复重绑次数，跨 ID/重启保留。 */
    repairCount?: number;
};

/** 每批发送前持久化；超过 500 条按影策规则切批，后批带上批 revision。 */
export async function submitCanvasMutationBatches(
    state: CanvasMutationBatchState,
    deps: {
        persist: () => Promise<void>;
        assertSession: () => void;
        send: (request: CanvasOperationsRequest) => Promise<CanvasOperationsResult>;
        prepareBatch?: (request: CanvasOperationsRequest) => Promise<CanvasOperationsRequest>;
        newId: () => string;
    },
) {
    deps.assertSession();
    if (state.request.operations.length > batchLimit) {
        state.remainingOperations = [...state.request.operations.slice(batchLimit), ...(state.remainingOperations || [])];
        state.request = { ...state.request, operations: state.request.operations.slice(0, batchLimit) };
    }
    let merged = false;
    let repaired = false;
    let replayed = false;
    let latestUpdatedAt: string | undefined;
    let latestCreatedAt: string | undefined;
    let lastProject: CanvasOperationsResult["project"];
    for (;;) {
        await deps.persist();
        deps.assertSession();
        const outgoing = deps.prepareBatch ? await deps.prepareBatch(structuredClone(state.request)) : structuredClone(state.request);
        deps.assertSession();
        const response = await deps.send(outgoing);
        deps.assertSession();
        const revision = response.revision ?? response.project?.revision;
        if (!Number.isSafeInteger(revision) || revision <= (state.request.baseRevision ?? 0) || (response.project?.revision !== undefined && response.project.revision !== revision)) {
            throw new Error("服务端未返回有效画布版本");
        }
        merged = merged || Boolean(response.merged);
        repaired = repaired || Boolean(response.repaired);
        replayed = replayed || Boolean(response.replayed);
        if (response.updatedAt ?? response.project?.updatedAt) {
            latestUpdatedAt = response.updatedAt ?? response.project?.updatedAt;
        }
        if (response.createdAt ?? response.project?.createdAt) {
            latestCreatedAt = response.createdAt ?? response.project?.createdAt;
        }
        if (response.project) {
            lastProject = response.project;
        }
        if (!state.remainingOperations?.length) {
            // 仅当最后一次带 project 的响应就是最终版本时才透传 project；
            // 若前序批次发生过 merged/repaired 而尾批省略了 project，必须省略旧版本 project 让上层主动回拉最新完整文档。
            const authoritativeProject = lastProject && lastProject.revision === revision ? lastProject : undefined;
            return {
                ...response,
                revision,
                ...(authoritativeProject ? { project: authoritativeProject } : { project: undefined }),
                ...(latestUpdatedAt !== undefined ? { updatedAt: latestUpdatedAt } : {}),
                ...(latestCreatedAt !== undefined ? { createdAt: latestCreatedAt } : {}),
                ...(merged ? { merged: true } : {}),
                ...(repaired ? { repaired: true } : {}),
                ...(replayed ? { replayed: true } : {}),
            };
        }
        // 后续批次基于上一批返回的 revision 继续提交，保持严格乐观并发校验。
        state.request = {
            ...state.request,
            mutationId: deps.newId(),
            baseRevision: revision,
            editProofs: undefined,
            operations: state.remainingOperations.slice(0, batchLimit),
        };
        state.remainingOperations = state.remainingOperations.slice(batchLimit);
    }
}
