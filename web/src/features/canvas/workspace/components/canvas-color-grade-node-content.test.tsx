// @vitest-environment jsdom
import { createRef } from "react";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { ColorGradeNodeContent } from "./canvas-color-grade-node-content";
import type { NodeContentRendererProps } from "./canvas-node-types";

afterEach(() => {
    cleanup();
});

function makeImageNode(id: string, url: string): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Image,
        title: `图片-${id}`,
        position: { x: 0, y: 0 },
        width: 300,
        height: 300,
        metadata: { content: url },
    };
}

function makeColorGradeNode(overrides?: Partial<CanvasNodeData["metadata"]>): CanvasNodeData {
    return {
        id: "cg-1",
        type: CanvasNodeType.ColorGrade,
        title: "无损调色",
        position: { x: 400, y: 0 },
        width: 320,
        height: 360,
        metadata: {
            colorGrade: { brightness: 110, contrast: 100, saturate: 100, hueRotate: 0 },
            ...overrides,
        },
    };
}

function makeProps(
    node: CanvasNodeData,
    overrides?: Partial<NodeContentRendererProps>,
): NodeContentRendererProps {
    return {
        node,
        scale: 1,
        theme: canvasThemes.dark,
        readOnly: false,
        connectedNodes: [makeImageNode("img-1", "https://cdn.example/source.png")],
        onUpdateNodeMetadata: vi.fn(),
        isSelected: false,
        isEditingContent: false,
        textareaRef: createRef<HTMLTextAreaElement | null>(),
        isBatchRoot: false,
        batchCount: 0,
        batchExpanded: false,
        batchOpening: false,
        batchRecovering: false,
        onResize: vi.fn(),
        onContentChange: vi.fn(),
        onStopEditing: vi.fn(),
        mentionReferences: [],
        ...overrides,
    };
}

describe("ColorGradeNodeContent（纯受控标准命令流与只读/锁定态守卫）", () => {
    it("正常可编辑态调节滑杆与复位统一走 onUpdateNodeMetadata", () => {
        const onUpdateNodeMetadata = vi.fn();
        render(<ColorGradeNodeContent {...makeProps(makeColorGradeNode(), { onUpdateNodeMetadata })} />);

        const sliders = screen.getAllByRole("slider");
        expect(sliders).toHaveLength(5);
        fireEvent.change(sliders[0]!, { target: { value: "140" } });
        expect(onUpdateNodeMetadata).toHaveBeenCalledWith("cg-1", {
            colorGrade: { brightness: 140, contrast: 100, saturate: 100, hueRotate: 0, presetId: undefined },
        });

        fireEvent.click(screen.getByRole("button", { name: "电影青橙" }));
        expect(onUpdateNodeMetadata).toHaveBeenLastCalledWith("cg-1", {
            colorGrade: { brightness: 102, contrast: 118, saturate: 116, hueRotate: -8, sepia: 12, presetId: "teal-orange" },
        });

        fireEvent.click(screen.getByRole("button", { name: "复位" }));
        expect(onUpdateNodeMetadata).toHaveBeenLastCalledWith("cg-1", {
            colorGrade: { brightness: 100, contrast: 100, saturate: 100, hueRotate: 0, sepia: 0 },
        });
    });

    it("只读分享页与锁定节点自动隐藏滑杆和复位按钮，但正常渲染调色预览图", () => {
        const { rerender } = render(
            <ColorGradeNodeContent {...makeProps(makeColorGradeNode(), { readOnly: true })} />,
        );
        expect(screen.getByRole("img", { name: "无损调色" })).toBeInTheDocument();
        expect(screen.queryAllByRole("slider")).toHaveLength(0);
        expect(screen.queryByRole("button", { name: "复位" })).toBeNull();

        rerender(
            <ColorGradeNodeContent
                {...makeProps(makeColorGradeNode({ locked: true }), { readOnly: false })}
            />,
        );
        expect(screen.getByRole("img", { name: "无损调色" })).toBeInTheDocument();
        expect(screen.queryAllByRole("slider")).toHaveLength(0);
    });
});
