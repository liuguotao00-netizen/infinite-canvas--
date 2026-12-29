// @vitest-environment jsdom
import { afterEach, describe, expect, test, vi } from "vitest";
import { cleanup, render } from "@testing-library/react";

import { CanvasNodeContextMenu } from "./canvas-context-menu";
import { nodeToolCommand } from "./canvas-tool-commands";

afterEach(cleanup);

describe("canvas-tool-commands 规范命令键收敛（零双轨别名）", () => {
    test("7 组规范命令键命中权威定义，旧同义别名全部移除", () => {
        expect(nodeToolCommand("editText", "放大编辑").definition.id).toBe("node.editText");
        expect(nodeToolCommand("layerDecomposition", "分解图层").definition.id).toBe("node.layerDecomposition");
        expect(nodeToolCommand("frames", "提取画面").definition.id).toBe("node.video.frames");
        expect(nodeToolCommand("segment", "参考片段").definition.id).toBe("node.video.segment");
        expect(nodeToolCommand("enhance", "画质增强").definition.id).toBe("node.video.enhance");
        expect(nodeToolCommand("depth", "相对深度").definition.id).toBe("node.video.depth");
        expect(nodeToolCommand("subtitles", "下载字幕").definition.id).toBe("node.video.subtitles");

        for (const removedAlias of [
            "openTextEditor",
            "decomposeLayers",
            "extractFrames",
            "trimVideo",
            "enhanceVideo",
            "depthVideo",
            "downloadSubtitles",
        ]) {
            expect(nodeToolCommand(removedAlias, removedAlias).layout.group).toBe("more");
        }
    });

    test("右键菜单使用统一规范命令 ID", () => {
        render(
            <CanvasNodeContextMenu
                menu={{ type: "node", x: 10, y: 10, nodeId: "n1" }}
                canCaptureVideoFrame={false}
                onClose={vi.fn()}
                onCaptureVideoFrame={vi.fn()}
                onDuplicate={vi.fn()}
                onDelete={vi.fn()}
                onDecomposeLayers={vi.fn()}
                onOpenTextEditor={vi.fn()}
            />,
        );

        expect(document.body.querySelector('[data-command-id="node.layerDecomposition"]')).not.toBeNull();
        expect(document.body.querySelector('[data-command-id="node.editText"]')).not.toBeNull();
        expect(document.body.querySelector('[data-command-id="node.openTextEditor"]')).toBeNull();
    });
});
