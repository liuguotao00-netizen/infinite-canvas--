import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { MediaConversionNodeContent } from "./canvas-media-conversion-node-content";

function makeConversionNode(): CanvasNodeData {
    return {
        id: "conv-1",
        type: CanvasNodeType.MediaConversion,
        title: "图像预处理",
        position: { x: 0, y: 0 },
        width: 340,
        height: 320,
        metadata: {
            content: "https://cdn.example/out.png",
            status: "success",
            mediaConversion: {
                operation: "edge-canny",
                status: "idle",
                edgeSensitivity: 50,
                maxDimension: 1024,
            },
        },
    };
}

describe("MediaConversionNodeContent", () => {
    test("支持切换 2K 输出分辨率并回调 onUpdateNodeMetadata", () => {
        const onUpdateNodeMetadata = vi.fn();
        const sourceImage: CanvasNodeData = {
            id: "img-1",
            type: CanvasNodeType.Image,
            title: "原图",
            position: { x: 0, y: 0 },
            width: 300,
            height: 200,
            metadata: { content: "https://cdn.example/src.png", status: "success" },
        };
        const props = {
            node: makeConversionNode(),
            theme: canvasThemes.light,
            connectedNodes: [sourceImage],
            onUpdateNodeMetadata,
        } as unknown as Parameters<typeof MediaConversionNodeContent>[0];
        render(<MediaConversionNodeContent {...props} />);

        expect(screen.getByText("边缘细节")).toBeTruthy();
        fireEvent.click(screen.getByRole("button", { name: "2K" }));

        expect(onUpdateNodeMetadata).toHaveBeenCalledWith(
            "conv-1",
            expect.objectContaining({
                mediaConversion: expect.objectContaining({ maxDimension: 2048 }),
            }),
        );
    });
});
