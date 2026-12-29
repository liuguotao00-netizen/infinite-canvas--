// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { defaultConfig } from "@/shared/lib/model-config-pure";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { CanvasVideoSegmentDialog } from "./canvas-video-segment-dialog";

vi.mock("@/shared/hooks/use-resource-access-url", () => ({
    useResourceAccessUrl: (_key: string | undefined, fallback: string | undefined) => fallback || "",
}));

afterEach(() => {
    cleanup();
});

function makeVideoNode(durationMs = 8000): CanvasNodeData {
    return {
        id: "vid-1",
        type: CanvasNodeType.Video,
        title: "样片镜头",
        position: { x: 0, y: 0 },
        width: 480,
        height: 270,
        metadata: {
            content: "https://cdn.example/sample.mp4",
            durationMs,
        },
    };
}

describe("CanvasVideoSegmentDialog（mode=audio 按时段提取声音样本）", () => {
    it("音频样本模式无需视频生成模型，不足 0.5 秒前置阻断，合法区间提交精确 startMs/endMs/durationMs", () => {
        const onConfirmAudio = vi.fn();
        render(
            <CanvasVideoSegmentDialog
                node={makeVideoNode(8000)}
                open
                mode="audio"
                config={{ ...defaultConfig, publicChannels: [] }}
                onClose={vi.fn()}
                onConfirmAudio={onConfirmAudio}
            />,
        );

        expect(screen.getByText(/提取声音样本 · 样片镜头/)).toBeInTheDocument();
        expect(screen.queryByLabelText("参考片段生成模型")).toBeNull();

        const startInput = screen.getByLabelText("参考片段起点（秒）");
        const endInput = screen.getByLabelText("参考片段终点（秒）");
        const submitBtn = screen.getByRole("button", { name: "提取声音样本" });

        // 0.2 秒过短应前置阻断并禁用提交按钮
        fireEvent.change(startInput, { target: { value: "1" } });
        fireEvent.change(endInput, { target: { value: "1.2" } });
        expect(screen.getByText("声音样本时长至少 0.5 秒")).toBeInTheDocument();
        expect(submitBtn).toBeDisabled();

        // 合法区间 1.5s ~ 4.5s 允许提交并回调 onConfirmAudio
        fireEvent.change(startInput, { target: { value: "1.5" } });
        fireEvent.change(endInput, { target: { value: "4.5" } });
        expect(submitBtn).not.toBeDisabled();

        fireEvent.click(submitBtn);
        expect(onConfirmAudio).toHaveBeenCalledWith({ startMs: 1500, endMs: 4500, durationMs: 8000 });
    });
});
