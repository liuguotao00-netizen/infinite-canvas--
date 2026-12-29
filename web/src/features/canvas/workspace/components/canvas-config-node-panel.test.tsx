// @vitest-environment jsdom
import { afterEach, describe, expect, test, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";

import { defaultConfig } from "@/shared/lib/model-config-pure";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { CanvasConfigNodePanel } from "./canvas-config-node-panel";

let capturedModelPickerProps: Record<string, unknown> | null = null;

vi.mock("@/shared/hooks/use-billing-quote", () => ({
    useBillingQuote: () => ({ credits: 10, amountMicrocredits: 10_000_000, estimated: false, tone: "quote", loading: false, error: "" }),
    billingQuoteLabel: () => "预计 10",
    billingQuoteCompactAmount: () => "10",
}));

vi.mock("@/shared/components/workbench/model-picker", () => ({
    ModelPicker: (props: Record<string, unknown>) => {
        capturedModelPickerProps = props;
        const onDraftChange = props.onVideoDraftModeChange as ((enabled: boolean) => void) | undefined;
        return (
            <div data-testid="mock-model-picker" data-draft={String(Boolean(props.videoDraftMode))}>
                {onDraftChange ? (
                    <button type="button" onClick={() => onDraftChange(!props.videoDraftMode)}>
                        切换样片
                    </button>
                ) : null}
            </div>
        );
    },
}));

vi.mock("./canvas-image-settings-popover", () => ({
    CanvasImageSettingsPopover: () => <div data-testid="mock-image-settings" />,
}));

vi.mock("./canvas-video-settings-popover", () => ({
    CanvasVideoSettingsPopover: () => <div data-testid="mock-video-settings" />,
}));

vi.mock("./canvas-audio-settings-popover", () => ({
    CanvasAudioSettingsPopover: () => <div data-testid="mock-audio-settings" />,
}));

afterEach(() => {
    capturedModelPickerProps = null;
    cleanup();
});

function makeConfigNode(mode: "image" | "video" | "audio" | "text", extra: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return {
        id: "cfg-1",
        type: CanvasNodeType.Config,
        title: "配置",
        position: { x: 0, y: 0 },
        width: 420,
        height: 220,
        metadata: { generationMode: mode, ...extra },
    };
}

describe("CanvasConfigNodePanel 布局、样片透传与空转类名清理", () => {
    test("视频模式采用 2 列网格（无 92px 空列），透传样片开关且无空转 CSS 类名", () => {
        const onConfigChange = vi.fn();
        const { container } = render(
            <CanvasConfigNodePanel
                node={makeConfigNode("video", { videoDraft: true, mode: "draft" })}
                inputs={[]}
                inputSummary={{ textCount: 1, imageCount: 0, videoCount: 0, audioCount: 0 }}
                onConfigChange={onConfigChange}
                onGenerate={vi.fn()}
                onComposerToggle={vi.fn()}
            />,
        );

        const picker = screen.getByTestId("mock-model-picker");
        const grid = picker.parentElement!;
        expect(grid.className).toContain("grid-cols-[minmax(0,1fr)_148px]");
        expect(grid.className).not.toContain("_92px");
        expect(screen.queryByRole("button", { name: "摄像机" })).toBeNull();
        expect(capturedModelPickerProps?.videoDraftMode).toBe(true);
        expect(capturedModelPickerProps?.requirements).toEqual({
            capability: "video",
            videoOperation: expect.any(String),
        });

        fireEvent.click(screen.getByRole("button", { name: "切换样片" }));
        expect(onConfigChange).toHaveBeenCalledWith("cfg-1", { videoDraft: false, mode: undefined });

        expect(container.querySelector(".canvas-config-mode")).toBeNull();
        expect(container.querySelector(".canvas-compact-control")).toBeNull();
    });

    test("生图模式保留 3 列网格并渲染摄像机控制入口", () => {
        const { container } = render(
            <CanvasConfigNodePanel
                node={makeConfigNode("image")}
                inputs={[]}
                inputSummary={{ textCount: 1, imageCount: 0, videoCount: 0, audioCount: 0 }}
                onConfigChange={vi.fn()}
                onGenerate={vi.fn()}
                onComposerToggle={vi.fn()}
            />,
        );

        const grid = screen.getByTestId("mock-model-picker").parentElement!;
        expect(grid.className).toContain("grid-cols-[minmax(0,1fr)_148px_92px]");
        expect(screen.getByRole("button", { name: "摄像机" })).toBeTruthy();
        expect(container.querySelector(".canvas-config-mode")).toBeNull();
        expect(container.querySelector(".canvas-compact-control")).toBeNull();
    });

    test("全局 videoMode 为 draft 时，节点显式关闭 videoDraft=false 后面板与配置单源一致为关闭", () => {
        const previousConfig = useConfigStore.getState().config;
        useConfigStore.setState({ config: { ...defaultConfig, videoMode: "draft" } });
        try {
            render(
                <CanvasConfigNodePanel
                    node={makeConfigNode("video", { videoDraft: false })}
                    inputs={[]}
                    inputSummary={{ textCount: 1, imageCount: 0, videoCount: 0, audioCount: 0 }}
                    onConfigChange={vi.fn()}
                    onGenerate={vi.fn()}
                    onComposerToggle={vi.fn()}
                />,
            );
            expect(capturedModelPickerProps?.videoDraftMode).toBe(false);
            expect(screen.getByTestId("mock-model-picker")).toHaveAttribute("data-draft", "false");
        } finally {
            useConfigStore.setState({ config: previousConfig });
        }
    });
});
