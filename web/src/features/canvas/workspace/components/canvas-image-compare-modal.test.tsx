// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasImageCompareModal, type CanvasCompareImageItem } from "./canvas-image-compare-modal";

vi.mock("@/shared/hooks/use-resource-access-url", () => ({
    useResourceAccessUrl: (_key?: string, fallback?: string) => fallback || "",
}));

const SAMPLE_ITEMS: CanvasCompareImageItem[] = [
    { id: "img-1", title: "图 A", src: "data:image/png;base64,iVBORw0KGgo=", width: 1024, height: 1024, model: "flux-pro" },
    { id: "img-2", title: "图 B", src: "data:image/png;base64,iVBORw0KGgo=", width: 1024, height: 1024, model: "gpt-image" },
];

describe("CanvasImageCompareModal", () => {
    beforeEach(() => {
        useThemeStore.setState({ theme: "dark" });
    });

    afterEach(cleanup);

    test("打开状态在捕获阶段拦截 Escape 关闭弹窗并阻断冒泡", () => {
        const onClose = vi.fn();
        const bubbleSpy = vi.fn();
        window.addEventListener("keydown", bubbleSpy);

        try {
            render(<CanvasImageCompareModal open={true} items={SAMPLE_ITEMS} onClose={onClose} />);
            expect(screen.getByRole("dialog", { name: "多图对比" })).toBeInTheDocument();

            const event = new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true });
            document.body.dispatchEvent(event);

            expect(onClose).toHaveBeenCalledTimes(1);
            expect(event.defaultPrevented).toBe(true);
            expect(bubbleSpy).not.toHaveBeenCalled();
        } finally {
            window.removeEventListener("keydown", bubbleSpy);
        }
    });

    test("open 为 true 但有效图片数不足 2 张时主动调用 onClose，杜绝僵尸重弹", () => {
        const onClose = vi.fn();
        const { rerender } = render(
            <CanvasImageCompareModal open={true} items={SAMPLE_ITEMS} onClose={onClose} />,
        );
        expect(onClose).not.toHaveBeenCalled();

        rerender(<CanvasImageCompareModal open={true} items={[SAMPLE_ITEMS[0]!]} onClose={onClose} />);
        expect(screen.queryByRole("dialog", { name: "多图对比" })).toBeNull();
        expect(onClose).toHaveBeenCalledTimes(1);
    });

    test("浅色与深色主题均不残留硬编码 zinc/black/white 类名", () => {
        for (const theme of ["light", "dark"] as const) {
            useThemeStore.setState({ theme });
            const { container, unmount } = render(
                <CanvasImageCompareModal open={true} items={SAMPLE_ITEMS} onClose={vi.fn()} />,
            );
            const html = container.innerHTML;
            expect(html).not.toMatch(/\b(?:bg|text|border)-(?:zinc|black|white)\b/);
            expect(html).not.toContain("rgba(0,0,0");

            // 确认方向键仍可微调对比分割线
            fireEvent.keyDown(window, { key: "ArrowRight" });
            expect(screen.getByText(/当前 52%/)).toBeInTheDocument();
            unmount();
        }
    });
});
