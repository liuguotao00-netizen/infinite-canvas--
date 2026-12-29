// @vitest-environment jsdom
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";

import type { CanvasCollageImageItem } from "../../media/domain/image-collage";
import { CanvasCollageDialog } from "./canvas-collage-dialog";

const SAMPLE_ITEMS: CanvasCollageImageItem[] = [
    { id: "img-1", title: "图 1", src: "data:image/png;base64,iVBORw0KGgo=" },
    { id: "img-2", title: "图 2", src: "data:image/png;base64,iVBORw0KGgo=" },
];

describe("CanvasCollageDialog", () => {
    test("打开状态按 Escape 调用 onClose 并阻断冒泡", () => {
        const onClose = vi.fn();
        const onConfirmCollage = vi.fn();
        render(
            <CanvasCollageDialog
                open={true}
                items={SAMPLE_ITEMS}
                onClose={onClose}
                onConfirmCollage={onConfirmCollage}
            />,
        );

        expect(screen.getByRole("dialog", { name: "多图拼图" })).toBeInTheDocument();
        fireEvent.keyDown(window, { key: "Escape" });
        expect(onClose).toHaveBeenCalledTimes(1);
    });

    test("open 为 true 但有效图片数不足 2 张时同步调用 onClose，杜绝残留僵尸重弹", () => {
        const onClose = vi.fn();
        const onConfirmCollage = vi.fn();
        const { rerender } = render(
            <CanvasCollageDialog
                open={true}
                items={SAMPLE_ITEMS}
                onClose={onClose}
                onConfirmCollage={onConfirmCollage}
            />,
        );
        expect(onClose).not.toHaveBeenCalled();

        rerender(
            <CanvasCollageDialog
                open={true}
                items={[SAMPLE_ITEMS[0]!]}
                onClose={onClose}
                onConfirmCollage={onConfirmCollage}
            />,
        );
        expect(screen.queryByRole("dialog", { name: "多图拼图" })).toBeNull();
        expect(onClose).toHaveBeenCalledTimes(1);
    });
});
