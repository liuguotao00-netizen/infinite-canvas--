// @vitest-environment jsdom
import { StrictMode } from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
    startRun: vi.fn(),
    cancelRun: vi.fn(),
    resumeSession: vi.fn(),
    dispose: vi.fn(),
    controllerCreated: 0,
    controllerDisposed: 0,
    proposePlatformAction: vi.fn(),
    queryPlatformAction: vi.fn(),
    fetchAgentWork: vi.fn(),
    executePendingSessionCleanups: vi.fn(),
    saveRemoteCanvasIfDirty: vi.fn(),
    flushCanvasStorePersistence: vi.fn(),
    codexRun: vi.fn(),
    codexArchive: vi.fn(),
    codexStopActive: vi.fn(),
    codexExternalExecutor: null as null | ((action: { id: string; name: string; arguments: Record<string, unknown> }, signal: AbortSignal) => Promise<unknown>),
    codexOnApproval: null as null | ((req: { method: string; params: Record<string, unknown> }, signal: AbortSignal) => Promise<unknown>),
    runUpdateCallback: null as null | ((update: Record<string, unknown>) => void),
}));

vi.mock("@/features/canvas/workspace/agent/core/canvas-agent-run-controller", () => ({
    CanvasAgentRunController: class {
        private disposed = false;
        constructor(options: { onUpdate: (update: Record<string, unknown>) => void }) {
            mocks.controllerCreated += 1;
            mocks.runUpdateCallback = options.onUpdate;
        }
        isActive = () => false;
        startRun = async (...args: unknown[]) => {
            if (this.disposed) throw new DOMException("Agent 控制器已销毁", "AbortError");
            return mocks.startRun(...args);
        };
        cancel = mocks.cancelRun;
        resumeSession = mocks.resumeSession;
        stopLocal = vi.fn();
        dispose = () => {
            this.disposed = true;
            mocks.controllerDisposed += 1;
            mocks.dispose();
        };
    },
}));

vi.mock("@/features/canvas/workspace/agent/core/canvas-agent-work", () => ({
    buildCanvasWorkContext: () => "",
    buildCodexResumeText: () => "",
    claimCodexWaiting: vi.fn(),
    completeCodexWaiting: vi.fn(),
    createAgentWork: vi.fn(),
    fetchAgentWork: mocks.fetchAgentWork,
    proposePlatformAction: mocks.proposePlatformAction,
    queryPlatformAction: mocks.queryPlatformAction,
    releaseCodexWaiting: vi.fn(),
    resumableCodexWaiting: () => null,
    updateAgentWorkState: vi.fn(),
}));

vi.mock("@/features/canvas/workspace/agent/core/canvas-agent-session", async (importOriginal) => {
    const actual = await importOriginal<typeof import("@/features/canvas/workspace/agent/core/canvas-agent-session")>();
    return {
        ...actual,
        executePendingSessionCleanups: mocks.executePendingSessionCleanups,
    };
});

vi.mock("@/features/canvas/workspace/agent/hooks/use-codex-agent", () => ({
    useCodexAgent: (options: {
        executeExternalTool: typeof mocks.codexExternalExecutor;
        onApproval: typeof mocks.codexOnApproval;
    }) => {
        mocks.codexExternalExecutor = options.executeExternalTool;
        mocks.codexOnApproval = options.onApproval;
        return {
            status: "ready",
            models: [],
            run: mocks.codexRun,
            archive: mocks.codexArchive,
            stopActive: mocks.codexStopActive,
        };
    },
}));

vi.mock("@/shared/runtime-bridge", () => ({
    applyRemoteAgentCanvasChange: vi.fn(),
    hasRemoteUserDataSyncSession: () => true,
    saveRemoteCanvasIfDirty: mocks.saveRemoteCanvasIfDirty,
}));

vi.mock("@/features/canvas", () => ({
    flushCanvasStorePersistence: mocks.flushCanvasStorePersistence,
    useCanvasStore: {
        getState: () => ({ projects: [{ id: "canvas-1", revision: 1 }] }),
    },
}));

vi.mock("@/shared/stores/use-user-store", () => ({
    useUserStore: Object.assign(
        (selector: (state: { user: { id: string } }) => unknown) => selector({ user: { id: "user-1" } }),
        { getState: () => ({ user: { id: "user-1" } }) },
    ),
}));

vi.mock("@/shared/stores/use-config-store", () => ({
    useConfigStore: (selector: (state: { isAiConfigReady: () => boolean }) => unknown) => selector({ isAiConfigReady: () => true }),
    useEffectiveConfig: () => ({
        model: "gpt-4o",
        textChannelId: "ch-1",
        imageModel: "",
        videoModel: "",
        audioModel: "",
        videoSeconds: "5",
        videoGenerateAudio: "false",
        audioSpeed: 1,
        catalog: [],
    }),
}));

vi.mock("@/shared/stores/use-theme-store", () => ({
    useThemeStore: (selector: (state: { theme: "light" }) => unknown) => selector({ theme: "light" }),
}));

vi.mock("@/features/asset-state", () => ({
    useAssetStore: (selector: (state: { cleanupImages: () => void }) => unknown) => selector({ cleanupImages: vi.fn() }),
}));

vi.mock("@/features/canvas/workspace/agent/ui/assistant-ui-thread", () => ({
    CanvasAssistantApiChat: ({ isRunning, composer }: { isRunning: boolean; composer: unknown }) => (
        <div data-testid="mock-chat" data-running={String(isRunning)}>{composer as React.ReactNode}</div>
    ),
}));

vi.mock("./canvas-assistant-composer", () => ({
    CanvasAssistantComposer: () => <div data-testid="mock-composer" />,
}));

vi.mock("./canvas-permission-control", () => ({
    CanvasPermissionControl: () => null,
}));

import { App } from "antd";
import type { CanvasAssistantPanelProps } from "./canvas-assistant-types";
import { CanvasAssistantPanel } from "./canvas-assistant-panel";
import { useCanvasAssistantState } from "./use-canvas-assistant-state";
import { useCanvasAssistantSessionActions } from "./use-canvas-assistant-session-actions";
import { useCanvasAssistantAgent } from "./use-canvas-assistant-agent";
import { createAssistantPanelStore } from "../agent/hooks/assistant-panel-store";
import { createApiCanvasAgentSession, createCodexCanvasAgentSession } from "../agent/core/canvas-agent-session";

function baseProps(overrides: Partial<CanvasAssistantPanelProps> = {}): CanvasAssistantPanelProps {
    return {
        canvasId: "canvas-1",
        nodes: [],
        selectedNodeIds: new Set(),
        referenceNodeClick: { nodeId: null, version: 0 },
        sessions: [createApiCanvasAgentSession("sess-a"), createApiCanvasAgentSession("sess-b")],
        activeSessionId: "sess-a",
        agentConfig: {
            mode: "api",
            imageQuality: "high",
            imageSize: "1:1",
            vquality: "720p",
            videoSize: "16:9",
            maxCredits: 200,
            maxSteps: 20,
            maxGenerationTasks: 5,
            maxVideoSeconds: 30,
        },
        width: 380,
        onWidthChange: vi.fn(),
        onFocusNode: vi.fn(),
        onSessionsChange: vi.fn(),
        onAgentConfigChange: vi.fn(),
        onPasteImage: vi.fn(),
        onOpenUpload: vi.fn(),
        onOpenAssets: vi.fn(),
        getAgentContext: vi.fn(),
        onCollapseStart: vi.fn(),
        onCollapse: vi.fn(),
        ...overrides,
    };
}

function useSessionActionsFromState(state: ReturnType<typeof useCanvasAssistantState>) {
    return useCanvasAssistantSessionActions({
        panelStore: state.panelStore,
        appMessage: state.appMessage,
        mode: state.mode,
        activeSession: state.activeSession,
        sessionsRef: state.sessionsRef,
        activeSessionIdRef: state.activeSessionIdRef,
        selectedNodeKey: state.selectedNodeKey,
        onSessionsChange: state.onSessionsChange,
    });
}

describe("useCanvasAssistantAgent & CanvasAssistantPanel (W5-03 / R5-02)", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        mocks.controllerCreated = 0;
        mocks.controllerDisposed = 0;
        mocks.codexExternalExecutor = null;
        mocks.codexOnApproval = null;
        mocks.runUpdateCallback = null;
        mocks.flushCanvasStorePersistence.mockResolvedValue(undefined);
        mocks.saveRemoteCanvasIfDirty.mockResolvedValue(true);
        mocks.fetchAgentWork.mockResolvedValue({ version: 1 });
        mocks.executePendingSessionCleanups.mockResolvedValue({
            attempted: false,
            result: { removedSessionIds: [], failures: [], results: [] },
        });
        mocks.proposePlatformAction.mockResolvedValue({
            approval: { approvalId: "ap-1", state: "pending" },
            attempt: { state: "waiting" },
        });
        mocks.queryPlatformAction.mockResolvedValue({ ok: true });
        mocks.startRun.mockResolvedValue({ run: { id: "run-1" }, cursor: 0 });
    });

    test("Codex 模式设置弹窗仅暴露通用镜头跟随与脱敏诊断（隐藏 API 专属限额），且 propose/query 清空三维度预算", async () => {
        const queryClient = new QueryClient();
        const codexSession = createCodexCanvasAgentSession("codex-1");
        render(
            <QueryClientProvider client={queryClient}>
                <App>
                    <CanvasAssistantPanel
                        {...baseProps({
                            sessions: [codexSession],
                            activeSessionId: codexSession.id,
                            agentConfig: {
                                mode: "codex",
                                imageQuality: "high",
                                imageSize: "1:1",
                                vquality: "720p",
                                videoSize: "16:9",
                                maxCredits: 500,
                                maxSteps: 25,
                                maxGenerationTasks: 8,
                                maxVideoSeconds: 45,
                            },
                        })}
                    />
                </App>
            </QueryClientProvider>,
        );

        fireEvent.click(screen.getByRole("button", { name: "Agent 设置" }));
        expect(screen.getByRole("switch", { name: "画布镜头跟随 Agent" })).toBeTruthy();
        expect(screen.getByRole("button", { name: /导出脱敏诊断/ })).toBeTruthy();
        expect(screen.queryByText("本轮积分上限")).toBeNull();
        expect(mocks.codexExternalExecutor).toBeTypeOf("function");

        await act(async () => {
            await mocks.codexExternalExecutor?.(
                { id: "call-1", name: "generate_image", arguments: { prompt: "cat" } },
                new AbortController().signal,
            );
            await mocks.codexExternalExecutor?.(
                { id: "call-2", name: "get_generation_config", arguments: {} },
                new AbortController().signal,
            );
        });

        expect(mocks.proposePlatformAction).toHaveBeenCalledWith(
            expect.objectContaining({
                budget: 0,
                maxSteps: 0,
                maxGenerationTasks: 0,
                maxVideoSeconds: 0,
            }),
            expect.any(AbortSignal),
        );
        expect(mocks.queryPlatformAction).toHaveBeenCalledWith(
            expect.objectContaining({
                budget: 0,
                maxSteps: 0,
                maxGenerationTasks: 0,
                maxVideoSeconds: 0,
            }),
            expect.any(AbortSignal),
        );
    });

    test("按 sessionId 隔离运行态，且 sendMessage 在异步同步期间具备防重入锁", async () => {
        let resolveSave!: () => void;
        mocks.saveRemoteCanvasIfDirty.mockImplementation(() => new Promise<boolean>((resolve) => {
            resolveSave = () => resolve(true);
        }));

        const queryClient = new QueryClient();
        let latestHook!: { isRunning: boolean; sendMessage: (text: string) => Promise<void> };
        const sessions = [createApiCanvasAgentSession("sess-a"), createApiCanvasAgentSession("sess-b")];

        function Harness({ activeSessionId }: { activeSessionId: string }) {
            const state = useCanvasAssistantState(baseProps({ sessions, activeSessionId }));
            const sessionActions = useSessionActionsFromState(state);
            const agentActions = useCanvasAssistantAgent({ state, sessionActions });
            latestHook = { isRunning: state.isRunning, sendMessage: agentActions.sendMessage };
            return <div data-testid="running">{String(state.isRunning)}</div>;
        }

        const { rerender } = render(
            <QueryClientProvider client={queryClient}>
                <App>
                    <Harness activeSessionId="sess-a" />
                </App>
            </QueryClientProvider>,
        );

        let send1!: Promise<void>;
        let send2!: Promise<void>;
        await act(async () => {
            send1 = latestHook.sendMessage("第一条");
            send2 = latestHook.sendMessage("重复双击");
            await Promise.resolve();
        });
        expect(screen.getByTestId("running").textContent).toBe("true");

        rerender(
            <QueryClientProvider client={queryClient}>
                <App>
                    <Harness activeSessionId="sess-b" />
                </App>
            </QueryClientProvider>,
        );
        expect(screen.getByTestId("running").textContent).toBe("false");

        await act(async () => {
            resolveSave();
            await Promise.all([send1, send2]);
        });
        expect(mocks.startRun).toHaveBeenCalledTimes(1);

        rerender(
            <QueryClientProvider client={queryClient}>
                <App>
                    <Harness activeSessionId="sess-a" />
                </App>
            </QueryClientProvider>,
        );
        expect(screen.getByTestId("running").textContent).toBe("true");

        act(() => {
            mocks.runUpdateCallback?.({
                sessionId: "sess-a",
                messageId: "m-a",
                runId: "run-1",
                patch: { status: "success" },
                sessionPatch: { runId: undefined, lastEventSeq: 1 },
                terminal: true,
            });
        });
        expect(screen.getByTestId("running").textContent).toBe("false");
    });

    test("清理台账异步返回在切换画布后丢弃过期结果，防止串画布污染", async () => {
        let resolveCleanup!: (value: { attempted: boolean; result: { removedSessionIds: string[]; failures: unknown[]; results: unknown[] } }) => void;
        mocks.executePendingSessionCleanups.mockImplementationOnce(() => new Promise((resolve) => {
            resolveCleanup = resolve;
        }));
        const onSessionsChange = vi.fn();
        const queryClient = new QueryClient();
        const sessions = [createApiCanvasAgentSession("sess-old")];

        function Harness({ canvasId }: { canvasId: string }) {
            const state = useCanvasAssistantState(baseProps({ canvasId, sessions, activeSessionId: "sess-old", onSessionsChange }));
            const sessionActions = useSessionActionsFromState(state);
            useCanvasAssistantAgent({ state, sessionActions });
            return null;
        }

        const { rerender } = render(
            <QueryClientProvider client={queryClient}>
                <App>
                    <Harness canvasId="canvas-1" />
                </App>
            </QueryClientProvider>,
        );

        rerender(
            <QueryClientProvider client={queryClient}>
                <App>
                    <Harness canvasId="canvas-2" />
                </App>
            </QueryClientProvider>,
        );

        await act(async () => {
            resolveCleanup({
                attempted: true,
                result: { removedSessionIds: ["sess-old"], failures: [{ sessionId: "sess-old", provider: "api", title: "旧", stage: "platform_delete", targetId: "sess-old", message: "err" }], results: [] },
            });
        });

        expect(onSessionsChange).not.toHaveBeenCalled();
    });

    test("React 19 StrictMode 下控制器在 useEffect 中重建而非僵尸实例，sendMessage 正常启动 Run", async () => {
        const queryClient = new QueryClient();
        let sendRef!: (text: string) => Promise<void>;
        const sessions = [createApiCanvasAgentSession("sess-strict")];

        function Harness() {
            const state = useCanvasAssistantState(baseProps({ sessions, activeSessionId: "sess-strict" }));
            const sessionActions = useSessionActionsFromState(state);
            const agentActions = useCanvasAssistantAgent({ state, sessionActions });
            sendRef = agentActions.sendMessage;
            return null;
        }

        render(
            <StrictMode>
                <QueryClientProvider client={queryClient}>
                    <App>
                        <Harness />
                    </App>
                </QueryClientProvider>
            </StrictMode>,
        );

        // StrictMode 双挂载：首次创建+dispose，第二次重新创建全新存活实例
        expect(mocks.controllerCreated).toBe(2);
        expect(mocks.controllerDisposed).toBe(1);

        await act(async () => {
            await sendRef("StrictMode 发送验证");
        });
        expect(mocks.startRun).toHaveBeenCalledTimes(1);
    });

    test("Codex 确认队列纯数据化，由 CodexConfirmationDialog 自持表单态提交答案", async () => {
        const queryClient = new QueryClient();
        const codexSession = createCodexCanvasAgentSession("codex-dialog");
        render(
            <QueryClientProvider client={queryClient}>
                <App>
                    <CanvasAssistantPanel
                        {...baseProps({
                            sessions: [codexSession],
                            activeSessionId: codexSession.id,
                            agentConfig: {
                                mode: "codex",
                                imageQuality: "high",
                                imageSize: "1:1",
                                vquality: "720p",
                                videoSize: "16:9",
                            },
                        })}
                    />
                </App>
            </QueryClientProvider>,
        );

        let approvalPromise!: Promise<unknown>;
        act(() => {
            approvalPromise = mocks.codexOnApproval!(
                {
                    method: "item/tool/requestUserInput",
                    params: {
                        questions: [
                            { id: "style", question: "画面风格", options: [{ label: "电影质感" }] },
                        ],
                    },
                },
                new AbortController().signal,
            );
        });

        const input = await screen.findByLabelText("画面风格");
        fireEvent.change(input, { target: { value: "电影质感" } });
        fireEvent.click(screen.getByRole("button", { name: "提交" }));

        const result = await approvalPromise;
        expect(result).toEqual({ answers: { style: { answers: ["电影质感"] } } });
        await waitFor(() => expect(screen.queryByText("Codex 需要补充信息")).toBeNull());
    });

    test("断点续清返回 failures 时解锁 resumedCleanupKeyRef，不再永久锁死重试", async () => {
        let apiAttempts = 0;
        mocks.executePendingSessionCleanups.mockImplementation(async (options: { provider?: string }) => {
            if (options.provider === "api") {
                apiAttempts += 1;
                if (apiAttempts === 1) {
                    return {
                        attempted: true,
                        result: {
                            removedSessionIds: [],
                            failures: [{ sessionId: "sess-a", provider: "api", title: "待清", stage: "platform_delete", targetId: "sess-a", message: "网络超时" }],
                            results: [],
                        },
                    };
                }
                return {
                    attempted: true,
                    result: { removedSessionIds: ["sess-a"], failures: [], results: [] },
                };
            }
            return { attempted: false, result: { removedSessionIds: [], failures: [], results: [] } };
        });

        const onSessionsChange = vi.fn();
        const queryClient = new QueryClient();
        const sessions = [createApiCanvasAgentSession("sess-a")];

        function Harness({ mode }: { mode: "api" | "codex" }) {
            const state = useCanvasAssistantState(
                baseProps({
                    sessions,
                    activeSessionId: "sess-a",
                    agentConfig: { mode, imageQuality: "high", imageSize: "1:1", vquality: "720p", videoSize: "16:9" },
                    onSessionsChange,
                }),
            );
            const sessionActions = useSessionActionsFromState(state);
            useCanvasAssistantAgent({ state, sessionActions });
            return null;
        }

        const { rerender } = render(
            <QueryClientProvider client={queryClient}>
                <App>
                    <Harness mode="api" />
                </App>
            </QueryClientProvider>,
        );

        await waitFor(() => expect(apiAttempts).toBe(1));

        // 切走再切回 api：因为首次失败已解锁 resumedCleanupKeyRef，应再次重试并收敛成功
        rerender(
            <QueryClientProvider client={queryClient}>
                <App>
                    <Harness mode="codex" />
                </App>
            </QueryClientProvider>,
        );
        rerender(
            <QueryClientProvider client={queryClient}>
                <App>
                    <Harness mode="api" />
                </App>
            </QueryClientProvider>,
        );

        await waitFor(() => expect(apiAttempts).toBe(2));
        await waitFor(() => expect(onSessionsChange).toHaveBeenCalled());
    });

    test("assistant-panel-store 的 switchMode 零依赖 codexRunner 且双向隔离草稿", () => {
        const store = createAssistantPanelStore("api");
        const apiSession = createApiCanvasAgentSession("api-1");
        const codexSession = createCodexCanvasAgentSession("codex-1");
        const commitSessions = vi.fn();
        const onAgentConfigChange = vi.fn();

        store.getState().setPrompt("API 草稿");
        store.getState().setComposerReferenceIds(["n1"]);
        store.getState().switchMode({
            sessions: [apiSession, codexSession],
            activeSessionId: "api-1",
            isRunning: false,
            commitSessions,
            onAgentConfigChange,
        });

        expect(store.getState().mode).toBe("codex");
        expect(store.getState().prompt).toBe("");
        expect(store.getState().composerReferenceIds).toEqual([]);
        expect(commitSessions).toHaveBeenCalledWith([apiSession, codexSession], "codex-1");
        expect(onAgentConfigChange).toHaveBeenCalledWith({ mode: "codex" });

        store.getState().setPrompt("Codex 草稿");
        store.getState().switchMode({
            sessions: [apiSession, codexSession],
            activeSessionId: "codex-1",
            isRunning: false,
            commitSessions,
            onAgentConfigChange,
        });

        expect(store.getState().mode).toBe("api");
        expect(store.getState().prompt).toBe("API 草稿");
        expect(store.getState().composerReferenceIds).toEqual(["n1"]);
        expect(commitSessions).toHaveBeenLastCalledWith([apiSession, codexSession], "api-1");
    });
});
