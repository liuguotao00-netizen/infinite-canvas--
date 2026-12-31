// @vitest-environment jsdom
import { act, renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { CanvasAssistantSession } from "@/shared/types/canvas";

const mocks = vi.hoisted(() => ({
    startRun: vi.fn(),
    cancel: vi.fn(),
    isActive: vi.fn(() => false),
    resumeSession: vi.fn(),
    stopLocal: vi.fn(),
    dispose: vi.fn(),
    flushCanvasStorePersistence: vi.fn(),
    saveRemoteCanvasIfDirty: vi.fn(),
    fetchAgentWork: vi.fn(),
    deleteCanvasAgentConversation: vi.fn(),
}));

vi.mock("../agent/core/canvas-agent-run-controller", () => ({
    CanvasAgentRunController: class {
        startRun = mocks.startRun;
        cancel = mocks.cancel;
        isActive = mocks.isActive;
        resumeSession = mocks.resumeSession;
        stopLocal = mocks.stopLocal;
        dispose = mocks.dispose;
    },
}));

vi.mock("@/features/canvas", () => ({
    flushCanvasStorePersistence: () => mocks.flushCanvasStorePersistence(),
    useCanvasStore: {
        getState: () => ({ projects: [{ id: "canvas-1", revision: 2 }] }),
    },
}));

vi.mock("@/shared/runtime-bridge", () => ({
    applyRemoteAgentCanvasChange: vi.fn(),
    hasRemoteUserDataSyncSession: () => true,
    saveRemoteCanvasIfDirty: (id: string) => mocks.saveRemoteCanvasIfDirty(id),
}));

vi.mock("@/features/canvas/services/api/agent-run", () => ({
    deleteCanvasAgentConversation: (...args: unknown[]) => mocks.deleteCanvasAgentConversation(...args),
}));

vi.mock("../agent/core/canvas-agent-work", async (importOriginal) => {
    const actual = await importOriginal<typeof import("../agent/core/canvas-agent-work")>();
    return {
        ...actual,
        fetchAgentWork: (...args: unknown[]) => mocks.fetchAgentWork(...args),
    };
});

vi.mock("@/shared/stores/use-user-store", () => ({
    useUserStore: Object.assign(
        (selector: (s: { user: { id: string } }) => unknown) => selector({ user: { id: "u1" } }),
        { getState: () => ({ user: { id: "u1" } }) },
    ),
}));

import { useAgentSkillStore } from "@/shared/stores/use-agent-skill-store";
import { createAssistantPanelStore } from "../agent/hooks/assistant-panel-store";
import { createApiCanvasAgentSession } from "../agent/core/canvas-agent-session";
import { useAssistantApiRunner } from "./use-assistant-api-runner";
import { useCanvasAssistantAgent } from "./use-canvas-assistant-agent";

function makeWrapper() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return function Wrapper({ children }: { children: ReactNode }) {
        return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    };
}

describe("前端回归专项：画布同步停止与会话固定技能纯净透传", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        mocks.flushCanvasStorePersistence.mockResolvedValue(undefined);
        mocks.saveRemoteCanvasIfDirty.mockResolvedValue(true);
        mocks.deleteCanvasAgentConversation.mockResolvedValue(undefined);
    });

    it("P1-15：画布同步飞行中点击停止立即中断，绝不静默启动 Run 且不写假错误", async () => {
        let resolveSync!: (value: boolean) => void;
        mocks.saveRemoteCanvasIfDirty.mockImplementationOnce(
            () =>
                new Promise<boolean>((resolve) => {
                    resolveSync = resolve;
                }),
        );

        const panelStore = createAssistantPanelStore();
        const session = createApiCanvasAgentSession("sess-api");
        session.messages = [
            { id: "u1", role: "user", text: "生成海报" },
            { id: "a1", role: "assistant", text: "", status: "thinking" },
        ];
        const sessionsRef = { current: [session] as CanvasAssistantSession[] };
        const activeSessionIdRef = { current: "sess-api" as string | null };
        const sessionAbortsRef = { current: new Map<string, AbortController>() };
        const sendingSessionIdsRef = { current: new Set<string>() };
        const setSessionAbort = (id: string, controller: AbortController | null) => {
            if (controller) sessionAbortsRef.current.set(id, controller);
            else sessionAbortsRef.current.delete(id);
        };
        const updateMessage = vi.fn((sessionId: string, messageId: string, patch: unknown) => {
            sessionsRef.current = sessionsRef.current.map((s) =>
                s.id === sessionId
                    ? {
                          ...s,
                          messages: s.messages.map((m) =>
                              m.id === messageId ? { ...m, ...(typeof patch === "function" ? patch(m) : patch) } : m,
                          ),
                      }
                    : s,
            );
        });

        const { result } = renderHook(
            () =>
                useAssistantApiRunner({
                    canvasId: "canvas-1",
                    activeSession: session,
                    resolvedActiveSessionId: "sess-api",
                    panelStore,
                    sessionsRef,
                    activeSessionIdRef,
                    sessionAbortsRef,
                    sendingSessionIdsRef,
                    setSessionAbort,
                    updateSession: vi.fn(),
                    updateMessage,
                    nodeById: new Map(),
                    selectedNodeIds: new Set(),
                    resolveReferences: () => [],
                    effectiveConfig: {
                        model: "gpt-4o",
                        textChannelId: "ch-1",
                        imageModel: "",
                        videoModel: "",
                        audioModel: "",
                        videoSeconds: "5",
                        videoGenerateAudio: "false",
                        audioSpeed: 1,
                        publicChannels: [],
                    } as never,
                    isAiConfigReady: () => true,
                    agentConfig: { imageQuality: "high", imageSize: "1:1", vquality: "720p", videoSize: "16:9" },
                    appMessage: { error: vi.fn() },
                }),
            { wrapper: makeWrapper() },
        );

        let sendPromise!: Promise<boolean>;
        act(() => {
            sendPromise = result.current.sendMessage({
                targetCanvasId: "canvas-1",
                session,
                assistantId: "a1",
                text: "生成海报",
                references: [],
                pinnedSkillIds: [],
                activeSkillContents: [],
            });
        });

        await waitFor(() => expect(mocks.saveRemoteCanvasIfDirty).toHaveBeenCalledWith("canvas-1"));
        expect(sessionAbortsRef.current.has("sess-api")).toBe(true);

        await act(async () => {
            await result.current.stop(session);
        });

        resolveSync(true);
        const started = await sendPromise;
        expect(started).toBe(false);
        expect(mocks.startRun).not.toHaveBeenCalled();
        expect(sessionsRef.current[0]!.messages[1]!.status).toBe("success");
        expect(sessionsRef.current[0]!.messages[1]!.activity).toBeUndefined();
    });

    it("固定技能 pinnedSkillIds 发送普通消息时不污染用户气泡正文，且请求体独立携带 pinnedSkillIds", async () => {
        useAgentSkillStore.setState({
            systemSkills: [
                {
                    id: "skill-pin-1",
                    ownerUserId: "",
                    source: "system",
                    name: "电商镜头规范",
                    description: "电商主图与镜头规范",
                    coverUrl: "",
                    coverStorageKey: "",
                    content: "# 电商镜头规范",
                    enabled: true,
                    sort: 0,
                    createdAt: "",
                    updatedAt: "",
                },
            ],
            userSkills: [],
            isLoading: false,
        });
        mocks.saveRemoteCanvasIfDirty.mockResolvedValue(true);
        mocks.startRun.mockResolvedValue(undefined);

        const panelStore = createAssistantPanelStore();
        const session = { ...createApiCanvasAgentSession("sess-pinned"), pinnedSkillIds: ["skill-pin-1"] };
        const sessionsRef = { current: [session] as CanvasAssistantSession[] };
        const activeSessionIdRef = { current: "sess-pinned" as string | null };
        const sessionAbortsRef = { current: new Map<string, AbortController>() };

        const commitSessions = vi.fn((nextSessions: CanvasAssistantSession[], nextId = activeSessionIdRef.current) => {
            sessionsRef.current = nextSessions;
            activeSessionIdRef.current = nextId;
        });
        const updateSession = vi.fn((sessionId: string, updater: (s: CanvasAssistantSession) => CanvasAssistantSession) => {
            sessionsRef.current = sessionsRef.current.map((item) => (item.id === sessionId ? updater(item) : item));
        });
        const appendMessage = vi.fn((sessionId: string, message: CanvasAssistantSession["messages"][number]) => {
            updateSession(sessionId, (item) => ({ ...item, messages: [...item.messages, message] }));
        });
        const updateMessage = vi.fn((sessionId: string, messageId: string, patch: unknown) => {
            updateSession(sessionId, (item) => ({
                ...item,
                messages: item.messages.map((m) =>
                    m.id === messageId ? { ...m, ...(typeof patch === "function" ? patch(m) : (patch as Record<string, unknown>)) } : m,
                ),
            }));
        });

        const state = {
            panelStore,
            canvasId: "canvas-1",
            isDraftProject: false,
            messages: session.messages,
            activeSession: session,
            resolvedActiveSessionId: "sess-pinned",
            view: "chat" as const,
            sessionAbortsRef,
            isSessionRunning: (id: string | null | undefined) => panelStore.getState().isSessionRunning(id),
            markSessionRunning: (id: string, running: boolean) => panelStore.getState().markSessionRunning(id, running),
            setSessionAbort: (id: string, ctrl: AbortController | null) => {
                if (ctrl) sessionAbortsRef.current.set(id, ctrl);
                else sessionAbortsRef.current.delete(id);
            },
            abortSession: vi.fn(),
            isRunning: false,
            appMessage: { error: vi.fn(), info: vi.fn(), warning: vi.fn() },
            onAgentConfigChange: vi.fn(),
            resolveReferences: () => [],
            initialRequest: null,
            consumedInitialRequestRef: { current: null },
            onInitialRequestConsumed: undefined,
            activeSessionIdRef,
            sessionsRef,
            composerReferences: [],
            selectedNodeIds: new Set<string>(),
            nodeById: new Map(),
            effectiveConfig: {
                model: "gpt-4o",
                textChannelId: "ch-1",
                imageModel: "",
                videoModel: "",
                audioModel: "",
                videoSeconds: "5",
                videoGenerateAudio: "false",
                audioSpeed: 1,
                publicChannels: [],
            },
            isAiConfigReady: () => true,
            agentConfig: { imageQuality: "high", imageSize: "1:1", vquality: "720p", videoSize: "16:9" },
            cleanupImages: vi.fn(),
        };

        const { result } = renderHook(
            () =>
                useCanvasAssistantAgent({
                    state: state as never,
                    sessionActions: {
                        commitSessions,
                        updateSession,
                        appendMessage,
                        updateMessage,
                        updateSessionAndMessage: vi.fn((sessionId, messageId, messagePatch, sessionUpdater) => {
                            if (messageId) updateMessage(sessionId, messageId, messagePatch);
                            updateSession(sessionId, sessionUpdater);
                        }),
                        renameSession: vi.fn(),
                        startChatSession: vi.fn(),
                        togglePinnedSkill: vi.fn(),
                        removePinnedSkill: vi.fn(),
                    },
                }),
            { wrapper: makeWrapper() },
        );

        await act(async () => {
            await result.current.sendMessage("11 '");
        });

        const userMsg = sessionsRef.current[0]!.messages.find((m) => m.role === "user");
        expect(userMsg?.text).toBe("11 '");
        expect(userMsg?.text).not.toContain("@[skill:");
        expect(sessionsRef.current[0]!.pinnedSkillIds).toEqual(["skill-pin-1"]);
        expect(mocks.startRun).toHaveBeenCalledTimes(1);
        const startArg = mocks.startRun.mock.calls[0]![0] as { request: { prompt: string; pinnedSkillIds?: string[] } };
        expect(startArg.request.prompt).toBe("11 '");
        expect(startArg.request.pinnedSkillIds).toEqual(["skill-pin-1"]);
    });
});
