// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("@/shared/stores/use-theme-store", () => ({
    useThemeStore: (selector: (state: { theme: "light" }) => unknown) => selector({ theme: "light" }),
}));

import { ImageSplitCompareStage } from "./image-split-compare-stage";

describe("ImageSplitCompareStage（全仓唯一权威拉杆对比舞台）", () => {
    afterEach(cleanup);

    it("支持键盘 ArrowRight / ArrowLeft / Home / End 微调分割线位置", () => {
        render(
            <ImageSplitCompareStage
                before={<img src="https://example.com/a.png" alt="原图" />}
                after={<img src="https://example.com/b.png" alt="结果图" />}
                beforeLabel="原图"
                afterLabel="结果图"
            />,
        );

        const slider = screen.getByRole("slider", { name: "图片对比分隔线" });
        expect(slider.getAttribute("aria-valuenow")).toBe("50");

        fireEvent.keyDown(slider, { key: "ArrowRight" });
        expect(slider.getAttribute("aria-valuenow")).toBe("52");

        fireEvent.keyDown(slider, { key: "ArrowLeft", shiftKey: true });
        expect(slider.getAttribute("aria-valuenow")).toBe("42");

        fireEvent.keyDown(slider, { key: "Home" });
        expect(slider.getAttribute("aria-valuenow")).toBe("0");

        fireEvent.keyDown(slider, { key: "End" });
        expect(slider.getAttribute("aria-valuenow")).toBe("100");
    });

    it("支持 A/B 一键互换、同步缩放与视图重置", () => {
        render(
            <ImageSplitCompareStage
                before={<img src="https://example.com/a.png" alt="原图 A" />}
                after={<img src="https://example.com/b.png" alt="修图 B" />}
                beforeLabel="原图 A"
                afterLabel="修图 B"
            />,
        );

        expect(screen.getByText("100%")).toBeTruthy();

        fireEvent.click(screen.getByRole("button", { name: "放大对比视图" }));
        expect(screen.getByText("150%")).toBeTruthy();

        fireEvent.click(screen.getByRole("button", { name: "交换对比左右图" }));
        expect(screen.getByText("修图 B")).toBeTruthy();
        expect(screen.getByText("原图 A")).toBeTruthy();

        fireEvent.click(screen.getByRole("button", { name: "重置对比视图" }));
        expect(screen.getByText("100%")).toBeTruthy();
    });
});
