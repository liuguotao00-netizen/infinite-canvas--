import { useCallback, useMemo, useRef, useState } from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { HttpResponse, http } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, beforeEach, expect, test, vi } from "vitest";

import { setAuthUserSnapshot } from "@/shared/auth/session-snapshot";
import { createGenerationRuntime } from "@/shared/generation-runtime";
import { setActiveUserScope } from "@/shared/lib/user-scope";
import { installClientRuntime } from "@/shared/runtime-bridge";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import { batchCanvasImageTaskStatus as requestBatchCanvasImageTaskStatus, createCanvasImageTask as requestCreateCanvasImageTask, pollCanvasImageTaskStatus as requestPollCanvasImageTaskStatus } from "@/shared/api/image";
import type { GenerationTask } from "@/shared/api/generation-task/generation-task";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";
import { adoptMediaVersion } from "../../../lib/canvas-media-versions";
import { synchronizeGenerationSpec } from "../../../lib/generation-contract";
import { stampNodeInputSnapshot } from "../../../generation/domain/node-dependencies";
import { buildContainer } from "../../../media/domain/video-test-fixture";
import { buildImageToolsConfig, PLAIN_IMAGE_MODEL } from "../../../media/domain/image-tools-test-fixture";
import { useCanvasNodeTasks } from "../hooks/use-canvas-node-tasks";
import type { CanvasPageState } from "../hooks/use-canvas-page-state";
import type { CanvasPageModel } from "../canvas-page-model";
import { CanvasDependencyImpact } from "./canvas-dependency-impact";

type LedgerTask = { id: string; nodeId?: string; status: string; billing: { status: string; amountMicrocredits: number } };
type Ledger = {
    createRequests: number;
    taskRequests: number;
    recoverRequests: number;
    stopRequests: number;
    ledgerTasks: LedgerTask[];
    taskById: Map<string, GenerationTask>;
};
type Behavior = {
    failCreate?: boolean;
    createDelayMs?: number;
    holdCreateMs?: number;
    taskStatus?: Record<string, GenerationTask>;
};

const server = setupServer();
const ledger: Ledger = { createRequests: 0, taskRequests: 0, recoverRequests: 0, stopRequests: 0, ledgerTasks: [], taskById: new Map() };
const behavior: Behavior = {};
let taskSequence = 0;

function envelope(data: unknown) {
    return HttpResponse.json({ code: 0, data, msg: "ok" });
}

function taskOnlyEnvelope(task: Record<string, unknown>) {
    return envelope({ type: "canvas_image", task });
}

beforeAll(() => server.listen());
afterAll(() => server.close());
beforeEach(() => {
    ledger.createRequests = 0;
    ledger.taskRequests = 0;
    ledger.recoverRequests = 0;
    ledger.stopRequests = 0;
    ledger.ledgerTasks = [];
    ledger.taskById.clear();
    taskSequence = 0;
    behavior.failCreate = false;
    behavior.createDelayMs = 0;
    behavior.holdCreateMs = 0;
    behavior.taskStatus = {};
    server.use(
        http.post("*/api/v1/tasks", async ({ request }) => {
            ledger.createRequests += 1;
            const body = (await request.json()) as { prompt?: string; source?: string; sourceId?: string; nodeId?: string; input?: { config?: { model?: string } } };
            if (behavior.createDelayMs) await new Promise((resolve) => setTimeout(resolve, behavior.createDelayMs));
            if (behavior.holdCreateMs) {
                await new Promise<void>((resolve) => {
                    const timer = setTimeout(resolve, behavior.holdCreateMs);
                    request.signal.addEventListener("abort", () => {
                        clearTimeout(timer);
                        resolve();
                    }, { once: true });
                });
                if (request.signal.aborted || ledger.stopRequests > 0) return new HttpResponse(null, { status: 499 });
            }
            if (behavior.failCreate) return HttpResponse.json({ code: 1, reason: "insufficient_credits", msg: "算力不足", retryable: false }, { status: 402 });
            const id = `task-${++taskSequence}`;
            const task: GenerationTask = {
                id,
                type: "canvas_image",
                status: "queued",
                prompt: body.prompt,
                model: body.input?.config?.model,
                source: body.source,
                sourceId: body.sourceId,
                clientContext: { nodeId: body.nodeId },
                billing: { amountMicrocredits: 1000, reservedMicrocredits: 1000, refundedMicrocredits: 0, status: "reserved" },
            };
            ledger.taskById.set(id, task);
            ledger.ledgerTasks.push({ id, ...(body.nodeId ? { nodeId: body.nodeId } : {}), status: "reserved", billing: { status: "reserved", amountMicrocredits: 1000 } });
            return taskOnlyEnvelope(task);
        }),
        http.get("*/api/v1/tasks/:id", ({ params }) => {
            ledger.taskRequests += 1;
            const id = String(params.id);
            const terminal = behavior.taskStatus?.[id];
            if (terminal) {
                ledger.taskById.set(id, terminal);
                const entry = ledger.ledgerTasks.find((item) => item.id === id);
                if (entry) {
                    entry.status = terminal.status;
                    entry.billing.status = terminal.status === "succeeded" ? "settled" : terminal.status === "failed" ? "refunded" : entry.billing.status;
                }
                return taskOnlyEnvelope(terminal as unknown as Record<string, unknown>);
            }
            return taskOnlyEnvelope((ledger.taskById.get(id) || { id, type: "canvas_image", status: "queued" }) as unknown as Record<string, unknown>);
        }),
        http.post("*/api/v1/tasks/:id/recover-media", ({ params }) => {
            ledger.recoverRequests += 1;
            const id = String(params.id);
            return taskOnlyEnvelope({ id, type: "canvas_image", status: "processing" });
        }),
        http.post("*/api/v1/canvas/tasks/stop", () => {
            ledger.stopRequests += 1;
            return envelope({ stopped: true });
        }),
        http.get("*/api/auth/me", () => HttpResponse.json({ code: 0, data: { id: "u-test", username: "tester", role: "user" }, msg: "ok" })),
        http.post("*/api/auth/refresh", () => HttpResponse.json({ code: 0, data: {}, msg: "ok" })),
    );
});
afterEach(() => {
    vi.restoreAllMocks();
});

function installTestRuntime() {
    installClientRuntime({
        session: {
            hasRemoteUserDataSyncSession: () => false,
            saveRemoteUserDataNow: async () => {},
            saveRemoteCanvasIfDirty: async () => false,
            subscribeRemoteUserDataReady: () => () => {},
            getCanvasSyncOutboxSnapshot: () => ({
                phase: "inactive",
                syncing: false,
                syncQueued: false,
                retryAttempt: 0,
                pendingMutations: [],
                pendingDeletes: [],
            }),
            subscribeCanvasSyncOutbox: () => () => {},
            resolveCanvasConflictWithRemote: async () => {},
        },
        assets: {} as never,
        canvas: {
            canvasGenerationEffectKey: (taskId: string, nodeId: string) => `${taskId}:${nodeId}`,
            isCanvasGenerationDurableAckError: () => false,
            consumeGenerationTaskNode: async (task: { outputs?: Array<{ outputIndex: number }> }, _nodeId: string, outputIndex: number, apply: (payload: { task: unknown; output: unknown }) => Promise<void>) => {
                const output = task.outputs?.[outputIndex] ?? { outputIndex };
                await apply({ task, output });
            },
            applyCanvasGenerationTaskNodeEffect: async (input: { appliedNodes: CanvasNodeData[]; connections?: CanvasConnection[]; previousConnections?: CanvasConnection[]; nodesRef: { current: CanvasNodeData[] }; setNodes: (update: CanvasNodeData[]) => void; setConnections?: (update: CanvasConnection[]) => void }) => {
                input.nodesRef.current = input.appliedNodes;
                input.setNodes(input.appliedNodes);
                if (input.connections && input.previousConnections && input.setConnections) input.setConnections(input.connections);
            },
        } as never,
        generation: {
            createCanvasImageTask: requestCreateCanvasImageTask,
            pollCanvasImageTaskStatus: requestPollCanvasImageTaskStatus,
            batchCanvasImageTaskStatus: requestBatchCanvasImageTaskStatus,
        },
    });
}

function configureStores() {
    const base = buildImageToolsConfig({ imageModel: PLAIN_IMAGE_MODEL });
    const channels = base.publicChannels || [];
    useConfigStore.setState({
        config: { ...base, publicChannels: [] },
        publicSettings: { modelChannel: { channels } } as never,
        isPublicSettingsLoading: false,
        shouldPromptContinue: false,
    });
    setAuthUserSnapshot({ id: "u-test", role: "user" });
    setActiveUserScope("u-test");
    useUserStore.setState({ user: { id: "u-test", username: "tester", role: "user" } as never, status: "authenticated", isReady: true, isLoading: false });
}

function mediaNode(id: string, metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    const base: CanvasNodeData = {
        id,
        type: CanvasNodeType.Image,
        title: id,
        position: { x: 0, y: 0 },
        width: 400,
        height: 300,
        metadata: {
            content: `https://cdn.example/${id}.png`,
            storageKey: `resource:${id}`,
            status: "success",
            composerContent: `把 ${id} 改为夜景`,
            model: PLAIN_IMAGE_MODEL,
            channelId: "ch",
            naturalWidth: 1024,
            naturalHeight: 768,
            mimeType: "image/png",
            ...metadata,
        },
    };
    return synchronizeGenerationSpec(base, {});
}

type HarnessControls = {
    stop: (nodeId: string) => Promise<void>;
    sync: () => void;
    message: { success: ReturnType<typeof vi.fn>; error: ReturnType<typeof vi.fn>; warning: ReturnType<typeof vi.fn> };
    recompute: (nodeId: string) => Promise<unknown>;
    retry: (nodeId: string) => Promise<unknown>;
    generate: (nodeId: string) => Promise<void>;
    getNodes: () => CanvasNodeData[];
};

function Harness({ nodes: initialNodes, connections, controlsRef }: { nodes: CanvasNodeData[]; connections: CanvasConnection[]; controlsRef: { current: HarnessControls | null } }) {
    const [nodesState, setNodesState] = useState(initialNodes);
    const [connectionsState, setConnectionsState] = useState(connections);
    const nodesRef = useRef(initialNodes);
    const connectionsRef = useRef(connections);
    const generationRuntime = useRef(createGenerationRuntime()).current;
    const runningRequestRef = useRef<number | null>(null);
    const nodeTaskRunsRef = useRef(new Map());
    const historyCommitTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const message = useMemo(() => ({ info: vi.fn(), success: vi.fn(), error: vi.fn(), warning: vi.fn(), loading: vi.fn(() => vi.fn()) }), []);
    const setNodes = useCallback((update: CanvasNodeData[] | ((prev: CanvasNodeData[]) => CanvasNodeData[])) => {
        const next = typeof update === "function" ? update(nodesRef.current) : update;
        if (next === nodesRef.current) return;
        nodesRef.current = next;
        setNodesState(next);
    }, []);
    const setConnections = useCallback((update: CanvasConnection[] | ((prev: CanvasConnection[]) => CanvasConnection[])) => {
        const next = typeof update === "function" ? update(connectionsRef.current) : update;
        if (next === connectionsRef.current) return;
        connectionsRef.current = next;
        setConnectionsState(next);
    }, []);
    const noop = useCallback(() => {}, []);
    const page = {
        projectId: "project-1",
        message,
        historyCommitTimerRef,
        nodesRef,
        nodes: nodesState,
        setNodes,
        setConnections,
        setSelectedNodeIds: noop,
        setSelectedConnectionId: noop,
        setRunningNodeId: noop,
        setDialogNodeId: noop,
        setAngleNodeId: noop,
        setLightingNodeId: noop,
        connectionsRef,
        generationRuntime,
        runningRequestRef,
        nodeTaskRunsRef,
    } as unknown as CanvasPageState;
    const tasks = useCanvasNodeTasks(page);
    const view = {
        state: { nodes: nodesRef.current, connections: connectionsRef.current, nodesRef, connectionsRef, message },
        tasks,
    } as unknown as CanvasPageModel;
    controlsRef.current = {
        stop: (nodeId) => tasks.handleStopNode(nodeId),
        sync: () => tasks.syncRunningCanvasTasks(),
        message,
        recompute: (nodeId) => {
            const node = nodesRef.current.find((item) => item.id === nodeId);
            return node ? tasks.recomputeNode(node) : Promise.resolve([]);
        },
        retry: (nodeId) => {
            const node = nodesRef.current.find((item) => item.id === nodeId);
            return node ? tasks.executeRetry(node) : Promise.resolve([]);
        },
        generate: async (nodeId) => {
            const node = nodesRef.current.find((item) => item.id === nodeId);
            await tasks.executeGeneration(nodeId, "image", node?.metadata?.composerContent || "重新生成");
        },
        getNodes: () => nodesRef.current,
    };
    void nodesState;
    void connectionsState;
    return <CanvasDependencyImpact view={view} />;
}

function setupGraph() {
    const a = mediaNode("a");
    const b = mediaNode("b", { content: "https://cdn.example/b1.png", storageKey: "resource:b1", composerContent: "把 A 改为夜景" });
    const c = mediaNode("c", { content: "https://cdn.example/c1.png", storageKey: "resource:c1", composerContent: "在 B 上添加文字" });
    const d = mediaNode("d", { content: "https://cdn.example/d1.png", storageKey: "resource:d1", composerContent: "合成 B 与 C" });
    const connections: CanvasConnection[] = [
        { id: "ab", fromNodeId: "a", toNodeId: "b" },
        { id: "bc", fromNodeId: "b", toNodeId: "c" },
        { id: "bd", fromNodeId: "b", toNodeId: "d" },
        { id: "cd", fromNodeId: "c", toNodeId: "d" },
    ];
    let stamped = [a, b, c, d];
    for (const node of stamped) stamped = stampNodeInputSnapshot(stamped, [a, b, c, d], connections, node.id);
    const changedA: CanvasNodeData = { ...stamped[0]!, metadata: { ...stamped[0]!.metadata, content: "https://cdn.example/a2.png", storageKey: "resource:a2" } };
    return { nodes: [changedA, ...stamped.slice(1)], connections };
}

function renderHarness(nodes: CanvasNodeData[], connections: CanvasConnection[]) {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const controlsRef: { current: HarnessControls | null } = { current: null };
    const created = render(
        <QueryClientProvider client={queryClient}>
            <App>
                <Harness nodes={nodes} connections={connections} controlsRef={controlsRef} />
            </App>
        </QueryClientProvider>,
    );
    return { created, controlsRef, queryClient };
}

test("真实执行器重算：UI 提交/跳过计数与 HTTP 任务回执和账单预占一致，上游未就绪不虚报下游提交", async () => {
    installTestRuntime();
    configureStores();
    const { nodes, connections } = setupGraph();
    const { created, controlsRef } = renderHarness(nodes, connections);
    fireEvent.click(screen.getByRole("button", { name: /输入影响 3/ }));
    await waitFor(() => expect(screen.getByText("输入影响与受控重算")).toBeInTheDocument());
    const checkboxes = screen.getAllByRole("checkbox");
    fireEvent.click(checkboxes[1]);
    fireEvent.click(checkboxes[2]);
    fireEvent.click(screen.getByRole("button", { name: /重算所选/ }));
    await waitFor(() => expect(ledger.createRequests).toBe(1));
    await waitFor(() => expect(controlsRef.current?.message.warning).toHaveBeenCalledWith("依赖重算结果：提交 1，跳过 2"));
    const bAfter = controlsRef.current!.getNodes().find((node) => node.id === "b")!;
    expect(bAfter.metadata?.status).toBe("loading");
    expect(bAfter.metadata?.content).toBeUndefined();
    expect(bAfter.metadata?.taskId).toBe("task-1");
    expect(bAfter.metadata?.mediaVersions?.some((version) => version.media.storageKey === "resource:b1")).toBe(true);
    // 真实任务与账单预占一一对应：1 次建单请求 = 1 条任务回执 = 1 条预占账单；C/D 未建单。
    expect(ledger.ledgerTasks).toHaveLength(1);
    expect(ledger.ledgerTasks[0]).toMatchObject({ id: "task-1", status: "reserved", billing: { status: "reserved", amountMicrocredits: 1000 } });
    expect(controlsRef.current!.getNodes().find((node) => node.id === "c")?.metadata?.status).toBe("success");
    expect(controlsRef.current!.message.warning).toHaveBeenCalledWith("b：重算任务已提交，新结果尚未就绪，下游节点暂不推进");
    expect(controlsRef.current!.message.success).not.toHaveBeenCalled();

    // 轮询到真实成功回执：新结果落盘并登记新版本，旧版本仍可找回。
    behavior.taskStatus!["task-1"] = {
        id: "task-1",
        type: "canvas_image",
        status: "succeeded",
        resultJson: JSON.stringify({ mode: "image", media: [{ mediaType: "image", dataUrl: "https://cdn.example/b2.png", storageKey: "resource:b2", width: 1024, height: 768, mimeType: "image/png" }] }),
        outputs: [{ outputIndex: 0, mediaType: "image", providerArtifactRef: "resource:b2" }],
    };
    await act(async () => {
        controlsRef.current!.sync();
    });
    await waitFor(() => expect(controlsRef.current!.getNodes().find((node) => node.id === "b")?.metadata?.status).toBe("success"), { timeout: 4000 });
    const bDone = controlsRef.current!.getNodes().find((node) => node.id === "b")!;
    expect(bDone.metadata?.content).toBe("https://cdn.example/b2.png");
    expect(ledger.ledgerTasks[0]?.billing.status).toBe("settled");
    const oldVersion = bDone.metadata?.mediaVersions?.find((version) => version.media.storageKey === "resource:b1");
    expect(oldVersion).toBeTruthy();
    expect(adoptMediaVersion(bDone, oldVersion!.id)?.metadata?.content).toBe("https://cdn.example/b1.png");
    created.unmount();
});

test("真实执行器重算失败：不新增任务/账单，节点保留错误状态且旧媒体恢复可见", async () => {
    installTestRuntime();
    configureStores();
    const a = mediaNode("a");
    const b = mediaNode("b", { content: "https://cdn.example/b1.png", storageKey: "resource:b1", composerContent: "把 A 改为夜景" });
    const connections: CanvasConnection[] = [{ id: "ab", fromNodeId: "a", toNodeId: "b" }];
    let stamped = [a, b];
    for (const node of stamped) stamped = stampNodeInputSnapshot(stamped, [a, b], connections, node.id);
    const changedA: CanvasNodeData = { ...stamped[0]!, metadata: { ...stamped[0]!.metadata, content: "https://cdn.example/a2.png", storageKey: "resource:a2" } };
    behavior.failCreate = true;
    const { created, controlsRef } = renderHarness([changedA, stamped[1]!], connections);
    fireEvent.click(screen.getByRole("button", { name: /输入影响 1/ }));
    await waitFor(() => expect(screen.getByText("输入影响与受控重算")).toBeInTheDocument());
    fireEvent.click(screen.getByRole("button", { name: /重算所选/ }));
    await waitFor(() => expect(ledger.createRequests).toBe(1));
    await waitFor(() => expect(controlsRef.current?.message.warning).toHaveBeenCalledWith("依赖重算结果：失败 1"));
    const failedNode = controlsRef.current!.getNodes().find((node) => node.id === "b")!;
    expect(failedNode.metadata?.status).toBe("error");
    expect(failedNode.metadata?.errorDetails).toContain("算力不足");
    expect(failedNode.metadata?.content).toBe("https://cdn.example/b1.png");
    expect(failedNode.metadata?.storageKey).toBe("resource:b1");
    expect(failedNode.metadata?.mediaVersions?.some((version) => version.media.storageKey === "resource:b1")).toBe(true);
    expect(ledger.ledgerTasks).toHaveLength(0);
    created.unmount();
});

test("真实执行器：失败任务异步终态恢复旧媒体且不重复建单；可恢复任务走恢复接口不计为新提交", async () => {
    installTestRuntime();
    configureStores();
    const b = mediaNode("b", { content: "https://cdn.example/b1.png", storageKey: "resource:b1", taskId: "old-task-1", generationType: "generation", prompt: "把 b 改为夜景" });
    const { created, controlsRef } = renderHarness([b], []);
    // 提交重算（真实 HTTP 建单）后任务异步失败：旧媒体恢复可见，且不产生第二次建单。
    const receipt = await act(async () => controlsRef.current!.recompute("b"));
    expect(Array.isArray(receipt)).toBe(true);
    expect(receipt).toEqual([expect.objectContaining({ nodeId: "b", intent: "recompute", status: "submitted", taskId: "task-1" })]);
    expect(ledger.ledgerTasks).toHaveLength(1);
    behavior.taskStatus!["task-1"] = { id: "task-1", type: "canvas_image", status: "failed", error: "上游失败", taskFacts: { canRetry: true } };
    await act(async () => {
        controlsRef.current!.sync();
    });
    await waitFor(() => expect(controlsRef.current!.getNodes()[0]?.metadata?.status).toBe("error"), { timeout: 4000 });
    const failed = controlsRef.current!.getNodes()[0]!;
    expect(failed.metadata?.content).toBe("https://cdn.example/b1.png");
    expect(failed.metadata?.storageKey).toBe("resource:b1");
    expect(ledger.createRequests).toBe(1);
    expect(ledger.ledgerTasks).toHaveLength(1);
    created.unmount();

    // 可恢复媒体任务：真实 retry 准入 → inspect → recover-media → 回执 recovered，不新建任务也不新增账单。
    const recoverable = mediaNode("r", {
        status: "error",
        content: "https://cdn.example/r-old.png",
        storageKey: "resource:r-old",
        taskId: "server-task-recover",
        generationType: "generation",
        generationFailure: { retryable: true },
        errorDetails: "结果保存失败",
        prompt: "恢复 r",
    });
    behavior.taskStatus!["server-task-recover"] = { id: "server-task-recover", type: "canvas_image", status: "failed", canRecoverMedia: true };
    const createsBefore = ledger.createRequests;
    const recoverableRender = renderHarness([recoverable], []);
    const recoverReceipt = await act(async () => recoverableRender.controlsRef.current!.retry("r"));
    expect(recoverReceipt).toEqual([expect.objectContaining({ nodeId: "r", intent: "retry", status: "recovered", taskId: "server-task-recover" })]);
    expect(ledger.recoverRequests).toBe(1);
    expect(ledger.createRequests).toBe(createsBefore);
    const recovering = recoverableRender.controlsRef.current!.getNodes()[0]!;
    expect(recovering.metadata?.status).toBe("loading");
    expect(recovering.metadata?.errorDetails).toBeUndefined();
    // 恢复路径保留原节点当前/旧媒体版本，不丢失可回看内容。
    expect(recovering.metadata?.content).toBe("https://cdn.example/r-old.png");
    expect(recovering.metadata?.storageKey).toBe("resource:r-old");
    recoverableRender.created.unmount();
});

test("真实执行器取消：停止提交回执为 cancelled，不产生任务/账单，旧媒体恢复可见", async () => {
    installTestRuntime();
    const container = buildContainer();
    const channels = container.publicChannels || [];
    useConfigStore.setState({
        config: { ...container, publicChannels: [] },
        publicSettings: { modelChannel: { channels } } as never,
        isPublicSettingsLoading: false,
        shouldPromptContinue: false,
    });
    setAuthUserSnapshot({ id: "u-test", role: "user" });
    setActiveUserScope("u-test");
    useUserStore.setState({ user: { id: "u-test", username: "tester", role: "user" } as never, status: "authenticated", isReady: true, isLoading: false });
    const base: CanvasNodeData = {
        id: "v",
        type: CanvasNodeType.Video,
        title: "v",
        position: { x: 0, y: 0 },
        width: 420,
        height: 236,
        metadata: {
            content: "https://cdn.example/v-old.mp4",
            storageKey: "resource:v-old",
            status: "success",
            composerContent: "生成海边日落视频",
            model: "gen",
            channelId: "ch",
            mimeType: "video/mp4",
        },
    };
    const node = synchronizeGenerationSpec(base, {});
    behavior.holdCreateMs = 500;
    const { created, controlsRef } = renderHarness([node], []);
    let recomputePromise!: Promise<unknown>;
    act(() => {
        recomputePromise = controlsRef.current!.recompute("v");
    });
    await waitFor(() => expect(ledger.createRequests).toBe(1));
    await act(async () => {
        await controlsRef.current!.stop("v");
    });
    const receipt = await act(async () => recomputePromise);
    expect(receipt).toEqual([expect.objectContaining({ nodeId: "v", intent: "recompute", status: "cancelled" })]);
    expect(ledger.stopRequests).toBe(1);
    expect(ledger.ledgerTasks).toHaveLength(0);
    const stopped = controlsRef.current!.getNodes()[0]!;
    expect(stopped.metadata?.status).toBe("stopped");
    expect(stopped.metadata?.content).toBe("https://cdn.example/v-old.mp4");
    expect(stopped.metadata?.storageKey).toBe("resource:v-old");
    created.unmount();
});

test("原位重新生成失败时旧媒体可见且旧版本仍可回看（不丢当前结果）", async () => {
    installTestRuntime();
    configureStores();
    behavior.failCreate = true;
    const target = mediaNode("g", {
        content: "https://cdn.example/g-old.png",
        storageKey: "resource:g-old",
        taskId: "old-gen-task",
        generationType: "generation",
        prompt: "重新生成 g",
    });
    const { created, controlsRef } = renderHarness([target], []);
    await act(async () => {
        await controlsRef.current!.generate("g");
    });
    expect(ledger.createRequests).toBe(1);
    expect(ledger.ledgerTasks).toHaveLength(0);
    const failed = controlsRef.current!.getNodes().find((node) => node.id === "g")!;
    expect(failed.metadata?.status).toBe("error");
    expect(failed.metadata?.errorDetails).toContain("算力不足");
    expect(failed.metadata?.content).toBe("https://cdn.example/g-old.png");
    expect(failed.metadata?.storageKey).toBe("resource:g-old");
    const oldVersion = failed.metadata?.mediaVersions?.find((version) => version.media.storageKey === "resource:g-old");
    expect(oldVersion).toBeTruthy();
    expect(adoptMediaVersion(failed, oldVersion!.id)?.metadata?.content).toBe("https://cdn.example/g-old.png");
    created.unmount();
});
