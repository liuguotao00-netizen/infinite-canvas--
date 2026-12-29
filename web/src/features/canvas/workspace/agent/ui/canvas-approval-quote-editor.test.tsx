// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { defaultConfig, PUBLIC_LOGICAL_CHANNEL_ID, type AiConfig } from "@/shared/lib/model-config-pure";
import type { CanvasAgentActionCard as ActionCard } from "@/features/canvas/types/canvas-agent-work";
import { CanvasApprovalQuoteEditor } from "./canvas-approval-quote-editor";

const mockCatalogConfig: AiConfig = {
    ...defaultConfig,
    publicChannels: [
        {
            id: PUBLIC_LOGICAL_CHANNEL_ID,
            name: "逻辑模型",
            enabled: true,
            models: ["img-a", "img-b", "vid-a"],
            modelCosts: [
                {
                    model: "img-a",
                    displayName: "画质模型 A",
                    capability: "image",
                    capabilityConfig: {
                        version: 1,
                        image: {
                            size: { parameter: "aspectRatio", values: ["1:1", "16:9"], default: "1:1", allowCustom: false },
                            resolution: { supported: true, values: ["1K", "2K"], default: "2K" },
                            quality: { supported: true, values: ["standard", "high"], default: "standard" },
                            transparentBackground: { supported: false, default: false },
                            maxOutputs: 4,
                        },
                    },
                },
                {
                    model: "img-b",
                    displayName: "竖版模型 B",
                    capability: "image",
                    capabilityConfig: {
                        version: 1,
                        image: {
                            size: { parameter: "aspectRatio", values: ["9:16"], default: "9:16", allowCustom: false },
                            resolution: { supported: true, values: ["1K"], default: "1K" },
                            quality: { supported: false, values: [], default: "" },
                            transparentBackground: { supported: false, default: false },
                            maxOutputs: 2,
                        },
                    },
                },
                {
                    model: "vid-a",
                    displayName: "视频模型 A",
                    capability: "video",
                    capabilityConfig: {
                        version: 1,
                        video: {
                            operations: ["text_to_video"],
                            defaultOperation: "text_to_video",
                            ratios: ["16:9", "9:16"],
                            defaultRatio: "16:9",
                            resolutions: ["720p", "1080p"],
                            defaultResolution: "720p",
                            duration: { selection: "enum", values: [5, 10], default: 5 },
                            generateAudio: { supported: true, default: false },
                        },
                    },
                },
            ],
        },
    ],
};

vi.mock("@/shared/stores/use-theme-store", () => ({
    useThemeStore: (selector: (s: { theme: "light" }) => unknown) => selector({ theme: "light" }),
}));
vi.mock("@/shared/stores/use-config-store", () => ({
    useConfigStore: (selector: (s: { publicSettings?: unknown; catalogStatus: string; isPublicSettingsLoading: boolean; loadPublicSettings: () => void }) => unknown) =>
        selector({
            publicSettings: { features: { frontendModelsEnabled: true, creditsEnabled: true } },
            catalogStatus: "ready",
            isPublicSettingsLoading: false,
            loadPublicSettings: vi.fn(),
        }),
    useEffectiveConfig: () => mockCatalogConfig,
}));
vi.mock("@/shared/stores/use-plugin-store", () => ({
    usePluginStore: (selector: (s: { runtimeStatuses: Record<string, unknown> }) => unknown) => selector({ runtimeStatuses: {} }),
}));
vi.mock("@/shared/stores/use-user-store", () => ({
    useUserStore: (selector: (s: { user: { id: string } }) => unknown) => selector({ user: { id: "u1" } }),
}));
vi.mock("../hooks/use-stable-canvas-selectable-nodes", () => ({
    useStableCanvasSelectableNodes: () => [{ id: "img-ref-1", title: "主图参考", type: "image" }],
}));

beforeEach(() => {
    Object.defineProperty(window, "matchMedia", {
        writable: true,
        value: (query: string) => ({
            matches: false,
            media: query,
            onchange: null,
            addListener: vi.fn(),
            removeListener: vi.fn(),
            addEventListener: vi.fn(),
            removeEventListener: vi.fn(),
            dispatchEvent: vi.fn(),
        }),
    });
});

afterEach(cleanup);

function buildSingleCard(tool: "generate_image" | "generate_video", command: Record<string, unknown>): ActionCard {
    return {
        intent: {
            projectId: "p1",
            conversationId: "c1",
            runtime: "api",
            runId: "run-1",
            callId: "call-1",
            tool,
            stage: "media",
            version: 1,
            digest: "digest-1",
            revision: 1,
            command: JSON.stringify(command),
        },
        approval: { approvalId: "ap-1", state: "pending", expiresAt: "2030-01-01T00:00:00Z" },
        attempt: { state: "waiting" },
    };
}

describe("CanvasApprovalQuoteEditor (共享权威能力目录联动)", () => {
    it("视频审批完全由 ContractVideoSettingsPanel 渲染真实能力选项并提交规范参数", async () => {
        const onRequote = vi.fn().mockResolvedValue(undefined);
        const card = buildSingleCard("generate_video", {
            request: {
                NodeID: "node-v1",
                Prompt: "海面日出航拍",
                Selection: { logicalModelId: "vid-a" },
                Options: { size: "16:9", vquality: "720p", seconds: 5 },
            },
        });

        render(<CanvasApprovalQuoteEditor card={card} projectId="p1" onRequote={onRequote} />);

        // 仅渲染能力合同声明的 720p / 1080p，不会出现静态写死的 480p
        expect(screen.getByRole("button", { name: "720p" })).toBeTruthy();
        expect(screen.getByRole("button", { name: "1080p" })).toBeTruthy();
        expect(screen.queryByRole("button", { name: "480p" })).toBeNull();

        fireEvent.click(screen.getByRole("button", { name: "1080p" }));
        fireEvent.click(screen.getByRole("button", { name: "9:16" }));
        fireEvent.click(screen.getByRole("button", { name: "更新报价并重新确认" }));

        await vi.waitFor(() => expect(onRequote).toHaveBeenCalledTimes(1));
        expect(onRequote.mock.calls[0]?.[0]).toMatchObject({
            selection: { logicalModelId: "vid-a" },
            args: {
                nodeId: "node-v1",
                prompt: "海面日出航拍",
                size: "9:16",
                vquality: "1080p",
                seconds: 5,
            },
        });
    });

    it("图片审批按能力合同展示分辨率与画幅，并随所选参数更新报价", async () => {
        const onRequote = vi.fn().mockResolvedValue(undefined);
        const card = buildSingleCard("generate_image", {
            request: {
                NodeID: "node-i1",
                Prompt: "极简陶瓷花瓶",
                Selection: { logicalModelId: "img-a" },
                Options: { size: "1:1", imageResolution: "1K", quality: "standard", count: 1 },
            },
        });

        render(<CanvasApprovalQuoteEditor card={card} projectId="p1" onRequote={onRequote} />);

        // 仅展示能力合同声明的 1K / 2K，不展示静态写死的 4K
        expect(screen.queryByText("4K")).toBeNull();
        expect(screen.getByText("2K")).toBeTruthy();

        fireEvent.click(screen.getByText("2K"));
        fireEvent.click(screen.getByRole("button", { name: "更新报价并重新确认" }));

        await vi.waitFor(() => expect(onRequote).toHaveBeenCalledTimes(1));
        expect(onRequote.mock.calls[0]?.[0]).toMatchObject({
            selection: { logicalModelId: "img-a" },
            args: {
                nodeId: "node-i1",
                prompt: "极简陶瓷花瓶",
                imageResolution: "2K",
            },
        });
    });
});
