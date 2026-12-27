import { describe, expect, it } from "vitest";

import { createCanvasImageTask, getClientRuntime, installClientRuntime, resetClientRuntimeForTests, type ClientRuntimePorts } from "./runtime-bridge";

function stubRuntime(): ClientRuntimePorts {
    return {
        session: {
            hasRemoteUserDataSyncSession: () => false,
            saveRemoteUserDataNow: async () => undefined,
            saveRemoteCanvasIfDirty: async () => false,
            subscribeRemoteUserDataReady: () => () => undefined,
        },
        canvas: {
            deleteCanvasProjectsWithRemoteSync: async () => undefined,
            localPendingCanvasProjects: () => [],
            listPendingCanvasDeletes: () => [],
            retryPendingCanvasDeletes: async () => undefined,
            cancelPendingCanvasDeletes: async () => undefined,
            loadCanvasProjectForEditing: async () => undefined,
            refreshRemoteCanvasProject: async () => undefined,
            applyRemoteAgentCanvasChange: async () => "skipped" as const,
            ensureCanvasNodeAsset: async () => ({ assetId: "asset-1" }),
            consumeGenerationTaskNode: async () => undefined,
            createCanvasGenerationLiveProjectAdapter: () => ({ read: () => ({ nodes: [], connections: [], chatSessions: [], activeChatId: null }), write: () => undefined }),
            registerCanvasGenerationLiveProject: () => () => undefined,
            applyCanvasGenerationTaskNodeEffect: async () => undefined,
            canvasGenerationEffectKey: (taskId, nodeId) => `${taskId}:${nodeId}`,
            isCanvasGenerationDurableAckError: () => false,
        },
        assets: {
            deleteAssetsWithRemoteSync: async () => undefined,
            rememberAssetsForUse: () => undefined,
            localUnsyncedAssets: (assets) => assets,
            loadAssetsForUse: async () => undefined,
            loadAssetLibraryPage: async () => ({ assets: [], kindCounts: {}, categoryCounts: {}, folderCounts: {}, page: 1, pageSize: 20, total: 0, hasMore: false }),
            materializeGenerationTask: async () => undefined,
            materializeImageOutputs: async () => [],
            insertOrReturnAsset: async () => "asset-1",
        },
        generation: {
            createCanvasImageTask: async () => ({ id: "task-1", status: "queued" }),
            pollCanvasImageTaskStatus: async () => ({ id: "task-1", status: "queued" }),
            batchCanvasImageTaskStatus: async () => [],
        },
    };
}

describe("shared/runtime-bridge 具名端口", () => {
    it("未安装时读取失败，安装后可按具名端口调用", () => {
        resetClientRuntimeForTests();
        expect(() => getClientRuntime()).toThrow(/尚未初始化/);
        const runtime = stubRuntime();
        installClientRuntime(runtime);
        expect(getClientRuntime().session.hasRemoteUserDataSyncSession()).toBe(false);
        expect(() => installClientRuntime(stubRuntime())).toThrow(/禁止重复注册/);
    });

    it("具名转发走强类型端口，不提供字符串动态 call", async () => {
        resetClientRuntimeForTests();
        installClientRuntime(stubRuntime());
        const task = await createCanvasImageTask({} as never, "prompt", [], { clientTaskId: "client-1" });
        expect(task.id).toBe("task-1");
        expect("call" in (await import("./runtime-bridge"))).toBe(false);
        expect("registerRuntimeBridge" in (await import("./runtime-bridge"))).toBe(false);
    });
});
