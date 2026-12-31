// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { AGENT_LONG_TEXT_PASTE_CHARS } from "../agent/core/agent-composer-attachments";

vi.mock("@/shared/components/agent-memory/agent-memory-pane", () => ({
    AgentMemoryPane: ({ userId, active }: { userId: string; active?: boolean }) => (
        <div data-testid="mock-agent-memory-pane" data-user-id={userId} data-active={String(Boolean(active))}>
            长期记忆面板
        </div>
    ),
}));

vi.mock("@/shared/components/agent-memory/agent-profile-editor", () => ({
    AgentProfileEditor: () => <div data-testid="mock-agent-profile-editor">画布偏好面板</div>,
}));

import { useKnowledgeStore } from "@/shared/stores/use-knowledge-store";
import { CanvasAssistantComposer } from "./canvas-assistant-composer";
import { CanvasAssistantSettingsModal } from "./canvas-assistant-settings-modal";

afterEach(() => {
    cleanup();
});

describe("CanvasAssistantComposer（超长文本粘贴转附件芯片与拼装发送）", () => {
    it("粘贴超长纯文本自动折叠为附件芯片，可点击编辑并在发送时自动合并提交", () => {
        const onSubmit = vi.fn();
        render(
            <CanvasAssistantComposer
                prompt="请帮我整理"
                isRunning={false}
                references={[]}
                agentConfig={{
                    imageQuality: "high",
                    imageSize: "1:1",
                    vquality: "720p",
                    videoSize: "16:9",
                    maxCredits: 200,
                    maxSteps: 0,
                    maxGenerationTasks: 0,
                    maxVideoSeconds: 0,
                }}
                onAgentConfigChange={vi.fn()}
                onPromptChange={vi.fn()}
                onReferenceIdsChange={vi.fn()}
                onSubmit={onSubmit}
                onOpenUpload={vi.fn()}
                onOpenAssets={vi.fn()}
                onPasteImage={vi.fn()}
            />,
        );

        const longScript = `第一幕 咖啡馆\n${"细节描述".repeat(Math.ceil(AGENT_LONG_TEXT_PASTE_CHARS / 4))}`;
        const textarea = screen.getByRole("textbox");
        fireEvent.paste(textarea, {
            clipboardData: {
                items: [],
                getData: (type: string) => (type === "text/plain" ? longScript : ""),
            },
        });

        expect(screen.getByLabelText("超长文本附件列表")).toBeInTheDocument();
        expect(screen.getByText("第一幕 咖啡馆")).toBeInTheDocument();

        // 点击发送应自动拼装正文 + 附件文本，并清空附件列表
        fireEvent.click(screen.getByRole("button", { name: "发送" }));
        expect(onSubmit).toHaveBeenCalledTimes(1);
        const submittedPrompt = onSubmit.mock.calls[0]?.[0] as string;
        expect(submittedPrompt).toContain("请帮我整理");
        expect(submittedPrompt).toContain("【附加文本 1：第一幕 咖啡馆】");
        expect(screen.queryByLabelText("超长文本附件列表")).toBeNull();
    });

    it("并排渲染多枚已选知识库场景芯片，点击单枚 × 仅移除该场景而不影响其余场景", () => {
        window.localStorage.clear();
        useKnowledgeStore.getState().setPresets("proj-strip", ["ecommerce_main", "ecommerce_detail"]);

        render(
            <CanvasAssistantComposer
                projectId="proj-strip"
                prompt=""
                isRunning={false}
                references={[]}
                agentConfig={{
                    imageQuality: "high",
                    imageSize: "1:1",
                    vquality: "720p",
                    videoSize: "16:9",
                    maxCredits: 200,
                    maxSteps: 0,
                    maxGenerationTasks: 0,
                    maxVideoSeconds: 0,
                }}
                onAgentConfigChange={vi.fn()}
                onPromptChange={vi.fn()}
                onReferenceIdsChange={vi.fn()}
                onSubmit={vi.fn()}
                onOpenUpload={vi.fn()}
                onOpenAssets={vi.fn()}
                onPasteImage={vi.fn()}
            />,
        );

        expect(screen.getByText("电商主图")).toBeInTheDocument();
        expect(screen.getByText("详情长图")).toBeInTheDocument();

        fireEvent.click(screen.getByRole("button", { name: "取消场景 电商主图" }));
        expect(useKnowledgeStore.getState().getMountPref("proj-strip").presets).toEqual(["ecommerce_detail"]);
        expect(screen.queryByText("电商主图")).toBeNull();
        expect(screen.getByText("详情长图")).toBeInTheDocument();
    });
});

describe("CanvasAssistantSettingsModal（三段页签内嵌长期记忆管理）", () => {
    it("切至「长期记忆」页签直接挂载共享 AgentMemoryPane", () => {
        render(
            <CanvasAssistantSettingsModal
                open
                colorTheme="dark"
                canvasId="canvas-1"
                isDraftProject={false}
                profileUserId="user-42"
                cameraFollowEnabled
                agentConfig={{
                    imageQuality: "high",
                    imageSize: "1:1",
                    vquality: "720p",
                    videoSize: "16:9",
                    maxCredits: 200,
                    maxSteps: 0,
                    maxGenerationTasks: 0,
                    maxVideoSeconds: 0,
                }}
                onAgentConfigChange={vi.fn()}
                onExportDiagnostics={vi.fn()}
                onClose={vi.fn()}
            />,
        );

        expect(screen.queryByTestId("mock-agent-memory-pane")).toBeNull();
        fireEvent.click(screen.getByText("长期记忆"));
        const memoryPane = screen.getByTestId("mock-agent-memory-pane");
        expect(memoryPane).toBeInTheDocument();
        expect(memoryPane.getAttribute("data-user-id")).toBe("user-42");
        expect(memoryPane.getAttribute("data-active")).toBe("true");
    });
});
