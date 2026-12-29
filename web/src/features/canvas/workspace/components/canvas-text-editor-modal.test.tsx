// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

const leaseMocks = vi.hoisted(() => ({
    blocked: false,
    pending: false,
    remote: false,
    acquiring: false,
    typing: false,
    error: undefined as string | undefined,
}));

vi.mock("./use-canvas-text-lease", () => ({
    useCanvasTextLease: () => ({ ...leaseMocks }),
    CanvasTextLeaseIndicator: () => null,
}));

import { CanvasTextEditorModal } from "./canvas-text-editor-modal";

function makeMarkdownNode(): CanvasNodeData {
    return {
        id: "text-1",
        type: CanvasNodeType.Text,
        title: "脚本正文",
        position: { x: 0, y: 0 },
        width: 320,
        height: 240,
        metadata: {
            textFormat: "markdown",
            content: "# 初始标题",
        },
    };
}

beforeEach(() => {
    leaseMocks.blocked = false;
    leaseMocks.error = undefined;
});

afterEach(() => {
    cleanup();
});

describe("CanvasTextEditorModal（租约 blocked 前置门控）", () => {
    it("租约被他人占用（blocked=true）时阻断标题与 Markdown 写回，解除阻塞后恢复正常写回", async () => {
        const onChange = vi.fn();
        leaseMocks.blocked = true;
        leaseMocks.error = "其他成员正在编辑";

        const { rerender } = render(
            <CanvasTextEditorModal node={makeMarkdownNode()} open onClose={vi.fn()} onChange={onChange} />,
        );

        fireEvent.change(screen.getByLabelText("文本节点标题"), { target: { value: "新标题" } });
        fireEvent.change(screen.getByLabelText("Markdown 源码编辑区"), { target: { value: "# 被拦截写入" } });
        await Promise.resolve();
        expect(onChange).not.toHaveBeenCalled();

        leaseMocks.blocked = false;
        leaseMocks.error = undefined;
        rerender(<CanvasTextEditorModal node={makeMarkdownNode()} open onClose={vi.fn()} onChange={onChange} />);

        fireEvent.change(screen.getByLabelText("Markdown 源码编辑区"), { target: { value: "# 合法写入" } });
        await vi.waitFor(() => expect(onChange).toHaveBeenCalledWith("text-1", "脚本正文", "# 合法写入", {}));
    });
});
