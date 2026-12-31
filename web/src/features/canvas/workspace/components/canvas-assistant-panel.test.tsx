// @vitest-environment jsdom
import { fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { App } from "antd";
import { beforeEach, describe, expect, test, vi } from "vitest";

vi.mock("@/features/canvas/workspace/agent/core/canvas-agent-run-controller", () => ({
    CanvasAgentRunController: class {
        isActive = () => false;
        startRun = vi.fn();
        cancel = vi.fn();
        resumeSession = vi.fn();
        stopLocal = vi.fn();
        dispose = vi.fn();
    },
}));

vi.mock("@/features/canvas/workspace/agent/core/canvas-agent-work", () => ({
    fetchAgentWork: vi.fn().mockResolvedValue({ version: 1 }),
}));

vi.mock("@/features/canvas/workspace/agent/core/canvas-agent-session", async (importOriginal) => {
    const actual = await importOriginal<typeof import("@/features/canvas/workspace/agent/core/canvas-agent-session")>();
    return {
        ...actual,
        executePendingSessionCleanups: vi.fn().mockResolvedValue({
            attempted: false,
            result: { removedSessionIds: [], failures: [], results: [] },
        }),
    };
});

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

vi.mock("@/features/canvas/workspace/agent/ui/assistant-ui-thread", () => ({
    CanvasAssistantApiChat: ({ composer }: { composer: unknown }) => (
        <div data-testid="mock-chat">{composer as React.ReactNode}</div>
    ),
}));

vi.mock("./canvas-assistant-composer", () => ({
    CanvasAssistantComposer: ({ bridgeControl }: { bridgeControl?: React.ReactNode }) => (
        <div data-testid="mock-composer">{bridgeControl}</div>
    ),
}));

vi.mock("./canvas-permission-control", () => ({
    CanvasPermissionControl: () => null,
}));

vi.mock("@/shared/components/agent-memory/agent-profile-editor", () => ({
    AgentProfileEditor: () => <div data-testid="mock-agent-profile-editor" />,
}));

import { createApiCanvasAgentSession } from "../agent/core/canvas-agent-session";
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
        onCollapseStart: vi.fn(),
        onCollapse: vi.fn(),
        ...overrides,
    };
}

describe("CanvasAssistantPanel 单轨预算设置与 L4 插槽注入", () => {
    beforeEach(() => {
        vi.clearAllMocks();
    });

    test("顶栏展示极简当前会话标题、透传 bridgeControl 插槽，并在设置弹窗完整保留 4 项统一预算约束", () => {
        const queryClient = new QueryClient();
        const onAgentConfigChange = vi.fn();
        render(
            <QueryClientProvider client={queryClient}>
                <App>
                    <CanvasAssistantPanel
                        {...makeProps({
                            onAgentConfigChange,
                            bridgeControl: <span data-testid="injected-bridge-pill">本机 · 1</span>,
                        })}
                    />
                </App>
            </QueryClientProvider>,
        );

        expect(screen.getByRole("button", { name: /当前会话：新对话/ })).toBeTruthy();
        expect(screen.getByTestId("injected-bridge-pill").textContent).toBe("本机 · 1");

        fireEvent.click(screen.getByRole("button", { name: "Agent 设置" }));

        expect(screen.getByText("本轮积分上限")).toBeTruthy();
        expect(screen.getByText("最大步数")).toBeTruthy();
        expect(screen.getByText("最大生成任务数")).toBeTruthy();
        expect(screen.getByText("最大视频秒数")).toBeTruthy();

        const inputs = screen.getAllByRole("spinbutton") as HTMLInputElement[];
        expect(inputs).toHaveLength(4);
        expect(inputs[0]?.getAttribute("aria-valuemin")).toBe("1");
        expect(inputs[0]?.getAttribute("aria-valuemax")).toBe("1000000");
        expect(inputs[0]?.value).toBe("200");
        for (const index of [1, 2, 3]) {
            expect(inputs[index]?.getAttribute("aria-valuemin")).toBe("0");
            expect(inputs[index]?.getAttribute("aria-valuemax")).toBe("9999");
            expect(inputs[index]?.value).toBe("0");
        }

        fireEvent.change(inputs[0]!, { target: { value: "" } });
        fireEvent.blur(inputs[0]!);
        expect(onAgentConfigChange).toHaveBeenCalledWith({ maxCredits: 200 });
    });

    test("空白草稿下打开 Agent 设置不挂载 AgentProfileEditor", () => {
        const queryClient = new QueryClient();
        render(
            <QueryClientProvider client={queryClient}>
                <App>
                    <CanvasAssistantPanel {...makeProps({ isDraftProject: true })} />
                </App>
            </QueryClientProvider>,
        );

        fireEvent.click(screen.getByRole("button", { name: "Agent 设置" }));
        fireEvent.click(screen.getByText("画布偏好"));
        expect(screen.queryByTestId("mock-agent-profile-editor")).toBeNull();
        expect(screen.getByText(/保存画布后即可配置本画布专属偏好/)).toBeTruthy();
    });
});
