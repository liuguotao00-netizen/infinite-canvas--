// @vitest-environment jsdom
import { fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { App } from "antd";
import { beforeEach, describe, expect, test, vi } from "vitest";

vi.mock("@/features/canvas/workspace/agent/canvas-agent-run-controller", () => ({
    CanvasAgentRunController: class {
        isActive = () => false;
        startRun = vi.fn();
        cancel = vi.fn();
        resumeSession = vi.fn();
        stopLocal = vi.fn();
        dispose = vi.fn();
    },
}));

vi.mock("@/features/canvas/workspace/agent/canvas-agent-work", () => ({
    buildCanvasWorkContext: () => "",
    buildCodexResumeText: () => "",
    claimCodexWaiting: vi.fn(),
    completeCodexWaiting: vi.fn(),
    createAgentWork: vi.fn(),
    fetchAgentWork: vi.fn().mockResolvedValue({ version: 1 }),
    proposePlatformAction: vi.fn(),
    queryPlatformAction: vi.fn(),
    releaseCodexWaiting: vi.fn(),
    resumableCodexWaiting: () => null,
    updateAgentWorkState: vi.fn(),
}));

vi.mock("@/features/canvas/workspace/agent/canvas-agent-session", async (importOriginal) => {
    const actual = await importOriginal<typeof import("@/features/canvas/workspace/agent/canvas-agent-session")>();
    return {
        ...actual,
        executePendingSessionCleanups: vi.fn().mockResolvedValue({
            attempted: false,
            result: { removedSessionIds: [], failures: [], results: [] },
        }),
    };
});

vi.mock("@/features/canvas/workspace/agent/use-codex-agent", () => ({
    useCodexAgent: () => ({
        status: "ready",
        models: [],
        run: vi.fn(),
        archive: vi.fn(),
        stopActive: vi.fn(),
    }),
}));

vi.mock("@/shared/runtime-bridge", () => ({
    applyRemoteAgentCanvasChange: vi.fn(),
    hasRemoteUserDataSyncSession: () => true,
    saveRemoteCanvasIfDirty: vi.fn().mockResolvedValue(true),
}));

vi.mock("@/features/canvas", () => ({
    flushCanvasStorePersistence: vi.fn().mockResolvedValue(undefined),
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

vi.mock("@/features/canvas/workspace/agent/assistant-ui-thread", () => ({
    CanvasAssistantApiChat: ({ composer }: { composer: unknown }) => (
        <div data-testid="mock-chat">{composer as React.ReactNode}</div>
    ),
}));

vi.mock("./canvas-assistant-composer", () => ({
    CanvasAssistantComposer: () => <div data-testid="mock-composer" />,
}));

vi.mock("./canvas-permission-control", () => ({
    CanvasPermissionControl: () => null,
}));

vi.mock("@/shared/components/agent-memory/agent-profile-editor", () => ({
    AgentProfileEditor: () => <div data-testid="mock-agent-profile-editor" />,
}));

import { fetchAgentWork } from "@/features/canvas/workspace/agent/canvas-agent-work";

import { createApiCanvasAgentSession, createCodexCanvasAgentSession } from "../agent/canvas-agent-session";
import type { CanvasAssistantPanelProps } from "./canvas-assistant-types";
import { CanvasAssistantPanel } from "./canvas-assistant-panel";

function makeProps(overrides: Partial<CanvasAssistantPanelProps> = {}): CanvasAssistantPanelProps {
    return {
        canvasId: "canvas-1",
        nodes: [],
        selectedNodeIds: new Set(),
        referenceNodeClick: { nodeId: null, version: 0 },
        sessions: [createApiCanvasAgentSession("sess-api")],
        activeSessionId: "sess-api",
        agentConfig: {
            mode: "api",
            imageQuality: "high",
            imageSize: "1:1",
            vquality: "720p",
            videoSize: "16:9",
            maxCredits: 200,
            maxSteps: 0,
            maxGenerationTasks: 0,
            maxVideoSeconds: 0,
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

describe("CanvasAssistantPanel 统一预算设置与头部模式切换", () => {
    beforeEach(() => {
        vi.clearAllMocks();
    });

    test("保留顶部「创作 Agent / 外部 Agent」切换位置，并在设置弹窗完整展示 4 个统一预算约束与文案", () => {
        const queryClient = new QueryClient();
        const onAgentConfigChange = vi.fn();
        render(
            <QueryClientProvider client={queryClient}>
                <App>
                    <CanvasAssistantPanel {...makeProps({ onAgentConfigChange })} />
                </App>
            </QueryClientProvider>,
        );

        // 顶部标题与「外部 Agent」切换按钮保持在原位
        expect(screen.getByText("创作 Agent")).toBeTruthy();
        expect(screen.getByRole("button", { name: /外部 Agent/ })).toBeTruthy();

        // 打开 Agent 设置弹窗
        fireEvent.click(screen.getByRole("button", { name: "Agent 设置" }));

        expect(screen.getByText("本轮积分上限")).toBeTruthy();
        expect(screen.getByText(/必填且大于 0，默认 200，上限 1,000,000/)).toBeTruthy();
        expect(screen.queryByText(/0 预算不自动付费/)).toBeNull();

        expect(screen.getByText("最大步数")).toBeTruthy();
        expect(screen.getByText(/0 表示不限制步数（系统保留 9999 步安全上限防死循环）/)).toBeTruthy();
        expect(screen.queryByText(/默认 50 步/)).toBeNull();

        expect(screen.getByText("最大生成任务数")).toBeTruthy();
        expect(screen.getByText(/图片\/视频\/音频生成数量，0 表示不限制/)).toBeTruthy();

        expect(screen.getByText("最大视频秒数")).toBeTruthy();
        expect(screen.getByText(/分析帧时长不计入），0 表示不限制/)).toBeTruthy();

        const inputs = screen.getAllByRole("spinbutton") as HTMLInputElement[];
        expect(inputs).toHaveLength(4);
        // maxCredits: min=1, max=1_000_000, 默认 200
        expect(inputs[0]?.getAttribute("aria-valuemin")).toBe("1");
        expect(inputs[0]?.getAttribute("aria-valuemax")).toBe("1000000");
        expect(inputs[0]?.value).toBe("200");
        // maxSteps / maxGenerationTasks / maxVideoSeconds: min=0, max=9999, 默认 0
        for (const index of [1, 2, 3]) {
            expect(inputs[index]?.getAttribute("aria-valuemin")).toBe("0");
            expect(inputs[index]?.getAttribute("aria-valuemax")).toBe("9999");
            expect(inputs[index]?.value).toBe("0");
        }

        // 清空 maxCredits 必须回落到默认正数 200，绝不写入 0
        fireEvent.change(inputs[0]!, { target: { value: "" } });
        expect(onAgentConfigChange).toHaveBeenCalledWith({ maxCredits: 200 });
    });

    test("外部 Agent 模式头部仍显示切换回「创作 Agent」按钮且不暴露 API 设置齿轮", () => {
        const queryClient = new QueryClient();
        const codexSession = createCodexCanvasAgentSession("sess-codex");
        render(
            <QueryClientProvider client={queryClient}>
                <App>
                    <CanvasAssistantPanel
                        {...makeProps({
                            sessions: [codexSession],
                            activeSessionId: codexSession.id,
                            agentConfig: {
                                mode: "codex",
                                imageQuality: "high",
                                imageSize: "1:1",
                                vquality: "720p",
                                videoSize: "16:9",
                                maxCredits: 200,
                                maxSteps: 0,
                                maxGenerationTasks: 0,
                                maxVideoSeconds: 0,
                            },
                        })}
                    />
                </App>
            </QueryClientProvider>,
        );

        expect(screen.getByText("外部 Agent")).toBeTruthy();
        expect(screen.getByRole("button", { name: /创作 Agent/ })).toBeTruthy();
        expect(screen.queryByRole("button", { name: "Agent 设置" })).toBeNull();
    });

    test("空白草稿下打开 Agent 设置不挂载 AgentProfileEditor，外部 Codex 模式不轮询 fetchAgentWork", () => {
        const queryClient = new QueryClient();
        const { unmount } = render(
            <QueryClientProvider client={queryClient}>
                <App>
                    <CanvasAssistantPanel {...makeProps({ isDraftProject: true })} />
                </App>
            </QueryClientProvider>,
        );

        fireEvent.click(screen.getByRole("button", { name: "Agent 设置" }));
        expect(screen.queryByTestId("mock-agent-profile-editor")).toBeNull();
        expect(screen.getByText(/添加内容创建画布后，可配置当前画布专属的 API 服务端 Agent 长期偏好/)).toBeTruthy();
        unmount();

        vi.clearAllMocks();
        const codexSession = createCodexCanvasAgentSession("sess-codex-draft");
        render(
            <QueryClientProvider client={queryClient}>
                <App>
                    <CanvasAssistantPanel
                        {...makeProps({
                            isDraftProject: true,
                            sessions: [codexSession],
                            activeSessionId: codexSession.id,
                            agentConfig: {
                                mode: "codex",
                                imageQuality: "high",
                                imageSize: "1:1",
                                vquality: "720p",
                                videoSize: "16:9",
                                maxCredits: 200,
                                maxSteps: 0,
                                maxGenerationTasks: 0,
                                maxVideoSeconds: 0,
                            },
                        })}
                    />
                </App>
            </QueryClientProvider>,
        );

        expect(fetchAgentWork).not.toHaveBeenCalled();
    });
});
