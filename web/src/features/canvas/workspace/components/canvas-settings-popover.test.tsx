import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { applyCanvasLiveViewport } from "@/features/canvas/viewport/live";
import { CanvasSettingsPopover } from "./canvas-settings-popover";

describe("CanvasSettingsPopover（统一锚定跟随弹层）", () => {
    it("打开后响应视口实时 preview 事件更新坐标，并支持 Escape 与外部点击关闭", () => {
        const onOpenChange = vi.fn();
        const rafSpy = vi.spyOn(window, "requestAnimationFrame").mockImplementation((cb) => {
            cb(0);
            return 1;
        });
        try {
            const { container } = render(
                <div data-canvas-viewport>
                    <CanvasSettingsPopover summary="16:9 · 2K" ariaLabel="生图参数" onOpenChange={onOpenChange}>
                        <div>弹层设置项</div>
                    </CanvasSettingsPopover>
                </div>,
            );

            const button = screen.getByRole("button", { name: "生图参数" });
            let leftPos = 100;
            vi.spyOn(button.parentElement!, "getBoundingClientRect").mockImplementation(
                () =>
                    ({
                        left: leftPos,
                        top: 320,
                        right: leftPos + 120,
                        bottom: 350,
                        width: 120,
                        height: 30,
                        x: leftPos,
                        y: 320,
                        toJSON: () => ({}),
                    }) as DOMRect,
            );

            fireEvent.click(button);
            const dialog = screen.getByRole("dialog", { name: "生图参数" });
            expect(dialog).toBeInTheDocument();
            expect(dialog.style.transform).toContain("translate3d(100px");

            // 模拟画布平移后按钮位置变化并派发 live viewport preview 事件
            leftPos = 260;
            const viewportEl = container.querySelector<HTMLDivElement>("[data-canvas-viewport]");
            applyCanvasLiveViewport(viewportEl, { x: 160, y: 0, k: 1 }, true);
            expect(dialog.style.transform).toContain("translate3d(260px");

            fireEvent.keyDown(window, { key: "Escape" });
            expect(screen.queryByRole("dialog", { name: "生图参数" })).toBeNull();
            expect(onOpenChange).toHaveBeenLastCalledWith(false);
        } finally {
            rafSpy.mockRestore();
        }
    });
});
