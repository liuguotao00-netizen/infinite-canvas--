import { beforeEach, describe, expect, test, vi } from "vitest";

import { setActiveUserScope } from "@/shared/lib/user-scope";
import { useUserStore } from "@/shared/stores/use-user-store";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import {
    canvasDraftNavigationState,
    ensureCanvasDraftProject,
    hasMaterialCanvasProjectContent,
    isCanvasDraftProject,
    selectCanvasProject,
    useCanvasStore,
} from "./use-canvas-store";
import { canvasStatePort } from "./use-canvas-store";
import {
    getCanvasNodeTaskProgress,
    getProjectUploadingProgressSnapshot,
    setCanvasNodeTaskProgress,
    setCanvasNodeUploadProgress,
    subscribeCanvasTransientProgress,
} from "../workspace/[id]/hooks/use-canvas-generation-store";

function sampleNode(id = "n1"): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Text,
        title: "文本",
        position: { x: 0, y: 0 },
        width: 240,
        height: 120,
        metadata: { content: "hello" },
    };
}

describe("useCanvasStore 单入口空白草稿延迟物化与瞬态进度隔离", () => {
    beforeEach(() => {
        setActiveUserScope("user:u1");
        useUserStore.setState({ user: { id: "u1", username: "u1", role: "user" } as never, isReady: true });
        useCanvasStore.setState({
            hydrated: true,
            projects: [],
            draftProjects: {},
            localVersionById: {},
            saveStatusById: {},
            saveDetailById: {},
        });
        useCanvasStore.getState().setSyncEnabled(true);
    });

    test("空白新建不进 projects[]、不递增 localVersion、不置 pending，但通过 selectCanvasProject/openProject 可读取", () => {
        const id = useCanvasStore.getState().createProject("空白草稿");
        const state = useCanvasStore.getState();

        expect(state.projects).toHaveLength(0);
        expect(isCanvasDraftProject(state, id)).toBe(true);
        expect(selectCanvasProject(state, id)?.title).toBe("空白草稿");
        expect(state.openProject(id)?.id).toBe(id);
        expect(state.localVersionById[id]).toBeUndefined();
        expect(state.saveStatusById[id]).toBeUndefined();
        expect(hasMaterialCanvasProjectContent(selectCanvasProject(state, id)!)).toBe(false);
    });

    test("仅修改 viewport 或 sidePanel/空数组不会误物化草稿", () => {
        const id = useCanvasStore.getState().createProject("空白草稿");
        useCanvasStore.getState().updateProject(id, { viewport: { x: 120, y: 80, k: 1.25 } });
        useCanvasStore.getState().updateProject(id, { sidePanel: { open: true, width: 320 } });
        useCanvasStore.getState().updateProject(id, { nodes: [], connections: [], chatSessions: [] });

        const state = useCanvasStore.getState();
        expect(state.projects).toHaveLength(0);
        expect(isCanvasDraftProject(state, id)).toBe(true);
        expect(selectCanvasProject(state, id)?.viewport).toEqual({ x: 120, y: 80, k: 1.25 });
        expect(selectCanvasProject(state, id)?.sidePanel).toEqual({ open: true, width: 320 });
    });

    test("首次实质编辑（新增节点/切线型/切背景/主动重命名）原子物化并置 pending", () => {
        const idByNode = useCanvasStore.getState().createProject("节点物化");
        useCanvasStore.getState().updateProject(idByNode, { nodes: [sampleNode("n1")] });
        let state = useCanvasStore.getState();
        expect(state.projects.map((p) => p.id)).toEqual([idByNode]);
        expect(isCanvasDraftProject(state, idByNode)).toBe(false);
        expect(state.draftProjects[idByNode]).toBeUndefined();
        expect(state.localVersionById[idByNode]).toBe(1);
        expect(state.saveStatusById[idByNode]).toBe("pending");

        const idByStyle = useCanvasStore.getState().createProject("线型物化");
        useCanvasStore.getState().updateProject(idByStyle, { connectionStyle: "step" });
        state = useCanvasStore.getState();
        expect(state.projects[0]?.id).toBe(idByStyle);
        expect(state.projects[0]?.connectionStyle).toBe("step");
        expect(isCanvasDraftProject(state, idByStyle)).toBe(false);

        const idByRename = useCanvasStore.getState().createProject("重命名物化");
        useCanvasStore.getState().renameProject(idByRename, "我的分镜稿");
        state = useCanvasStore.getState();
        expect(state.projects[0]?.id).toBe(idByRename);
        expect(state.projects[0]?.title).toBe("我的分镜稿");
        expect(state.projects[0]?.autoTitlePending).toBe(false);
        expect(isCanvasDraftProject(state, idByRename)).toBe(false);
    });

    test("携带 pendingAgentRequest 或 agentConfig 的创建直接物化进入 projects[]", () => {
        const id = useCanvasStore.getState().createProject("首页发起", {
            pendingAgentRequest: { prompt: "画一只猫", assets: [], pinnedSkillIds: [] },
        });
        const state = useCanvasStore.getState();
        expect(state.projects).toHaveLength(1);
        expect(state.projects[0]?.id).toBe(id);
        expect(isCanvasDraftProject(state, id)).toBe(false);
        expect(state.saveStatusById[id]).toBe("pending");
    });

    test("未物化空白草稿严格遵守 10 条 LRU 上限，按最近访问淘汰最旧条目", () => {
        const ids: string[] = [];
        for (let i = 0; i < 10; i += 1) {
            ids.push(useCanvasStore.getState().createProject(`草稿-${i}`));
        }
        // 访问最早创建的 ids[0]，刷新其 LRU 热度，使 ids[1] 成为最旧未访问草稿。
        expect(useCanvasStore.getState().openProject(ids[0]!)?.title).toBe("草稿-0");

        const eleventh = useCanvasStore.getState().createProject("草稿-10");
        const state = useCanvasStore.getState();
        expect(Object.keys(state.draftProjects)).toHaveLength(10);
        expect(selectCanvasProject(state, ids[0])).toBeDefined();
        expect(selectCanvasProject(state, ids[1])).toBeUndefined();
        expect(selectCanvasProject(state, eleventh)).toBeDefined();
    });

    test("切号自动清理旧 scope 草稿，且 deleteProjects 同步删除未物化草稿", () => {
        const draftId = useCanvasStore.getState().createProject("账号1草稿");
        const navState = canvasDraftNavigationState(draftId);
        expect(navState.canvasDraft).toEqual({ id: draftId, title: "账号1草稿", scope: "user:u1" });

        // 切到账号 2：账号 1 草稿立即被清理且旧凭证不可恢复。
        setActiveUserScope("user:u2");
        useUserStore.setState({ user: { id: "u2", username: "u2", role: "user" } as never });
        expect(Object.keys(useCanvasStore.getState().draftProjects)).toHaveLength(0);
        expect(selectCanvasProject(useCanvasStore.getState(), draftId)).toBeUndefined();
        expect(ensureCanvasDraftProject(navState.canvasDraft)).toBeNull();

        // 切回账号 1 后凭同 scope history.state 无感恢复，并可由 deleteProjects 清理。
        setActiveUserScope("user:u1");
        useUserStore.setState({ user: { id: "u1", username: "u1", role: "user" } as never });
        const restored = ensureCanvasDraftProject(navState.canvasDraft);
        expect(restored?.id).toBe(draftId);
        expect(restored?.title).toBe("账号1草稿");
        expect(isCanvasDraftProject(useCanvasStore.getState(), draftId)).toBe(true);

        useCanvasStore.getState().deleteProjects([draftId]);
        expect(selectCanvasProject(useCanvasStore.getState(), draftId)).toBeUndefined();
    });

    test("纯内存瞬态上传与任务进度按 projectId:nodeId 隔离，并提供稳定项目级上传快照", () => {
        const listener = vi.fn();
        const unsubscribe = subscribeCanvasTransientProgress(listener);
        setCanvasNodeUploadProgress("p1", "n1", 37.6);
        setCanvasNodeUploadProgress("p2", "n1", 80);
        setCanvasNodeTaskProgress("p1", "n2", 64);

        const snap1 = getProjectUploadingProgressSnapshot("p1");
        expect(snap1.get("n1")).toBe(38);
        expect(snap1.size).toBe(1);
        expect(getProjectUploadingProgressSnapshot("p1")).toBe(snap1);
        expect(getProjectUploadingProgressSnapshot("p2").get("n1")).toBe(80);
        expect(getCanvasNodeTaskProgress("p1", "n2")).toBe(64);
        expect(listener).toHaveBeenCalledTimes(3);

        setCanvasNodeUploadProgress("p1", "n1", null);
        setCanvasNodeUploadProgress("p2", "n1", null);
        setCanvasNodeTaskProgress("p1", "n2", null);
        expect(getProjectUploadingProgressSnapshot("p1").size).toBe(0);
        expect(getCanvasNodeTaskProgress("p1", "n2")).toBeUndefined();
        unsubscribe();
    });

    test("openProject 不可变更新草稿顺序；空账号建空白草稿不触发空数组 IDB 落盘；物化/删除同步清理 history.state 草稿标记", () => {
        setActiveUserScope("user:empty-fresh-account");
        useUserStore.setState({ user: { id: "empty-fresh-account", username: "empty", role: "user" } as never, isReady: true });
        useCanvasStore.setState({ projects: [], draftProjects: {}, localVersionById: {}, saveStatusById: {}, saveDetailById: {} });

        const id = useCanvasStore.getState().createProject("空账号草稿");
        const entryBeforeOpen = useCanvasStore.getState().draftProjects[id];
        const orderBeforeOpen = entryBeforeOpen?.order;
        expect(canvasStatePort.pendingCanvasStorePersistence("user:empty-fresh-account")).toBe(false);

        // openProject 不可变刷新 LRU 序号，绝不原地 mutate 旧 entry 对象
        useCanvasStore.getState().openProject(id);
        const entryAfterOpen = useCanvasStore.getState().draftProjects[id];
        expect(entryAfterOpen).not.toBe(entryBeforeOpen);
        expect(entryBeforeOpen?.order).toBe(orderBeforeOpen);
        expect(entryAfterOpen!.order).toBeGreaterThan(orderBeforeOpen!);
        expect(canvasStatePort.pendingCanvasStorePersistence("user:empty-fresh-account")).toBe(false);

        // 模拟 history.state 带有草稿导航凭证；物化入 projects[] 后自动清除，避免跨端删除后 F5 复活
        if (typeof window !== "undefined") {
            window.history.replaceState({ usr: canvasDraftNavigationState(id) }, "");
            useCanvasStore.getState().updateProject(id, { nodes: [sampleNode("n-mat")] });
            const historyStateAfterMaterialize = window.history.state as { usr?: { canvasDraft?: unknown } } | null;
            expect(historyStateAfterMaterialize?.usr?.canvasDraft).toBeUndefined();

            // 删除未物化草稿同样清理 draftProjects[id] 与 history.state 中的草稿凭证
            const draft2 = useCanvasStore.getState().createProject("待删除草稿");
            window.history.replaceState({ usr: canvasDraftNavigationState(draft2) }, "");
            useCanvasStore.getState().deleteProjects([draft2]);
            expect(useCanvasStore.getState().draftProjects[draft2]).toBeUndefined();
            const historyStateAfterDelete = window.history.state as { usr?: { canvasDraft?: unknown } } | null;
            expect(historyStateAfterDelete?.usr?.canvasDraft).toBeUndefined();
            window.history.replaceState(null, "");
        }
    });
});
