// @vitest-environment jsdom
import { afterEach, describe, expect, test, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";

import type { CanvasResourceReference } from "../utils/canvas-resource-references";
import { CanvasConfigComposer } from "./canvas-config-composer";

vi.mock("@/shared/hooks/use-resource-access-url", () => ({
    useResourceAccessUrl: (_key?: string, fallback?: string) => fallback || "",
}));

vi.mock("@/shared/api/resource-access", () => ({
    resolveResourceDisplayUrl: async (_key?: string, fallback?: string) => fallback || "",
}));

afterEach(cleanup);

const REFERENCES: CanvasResourceReference[] = [
    {
        id: "img-1",
        nodeId: "img-1",
        kind: "image",
        label: "图片1",
        title: "主角立绘",
        previewUrl: "https://example.com/hero.png",
        active: true,
    },
    {
        id: "vid-1",
        nodeId: "vid-1",
        kind: "video",
        label: "视频1",
        title: "运镜参考",
        previewUrl: "https://example.com/clip.mp4",
        active: true,
    },
];

describe("CanvasConfigComposer 统一复用 CanvasPromptChipInput", () => {
    test("将历史 @[node:id] 规范化为统一缩略图胶囊渲染，支持关闭按钮回调", () => {
        const onChange = vi.fn();
        const onClose = vi.fn();
        const { container } = render(
            <CanvasConfigComposer
                value="参考 @[node:img-1] 生成夜景"
                references={REFERENCES}
                onChange={onChange}
                onClose={onClose}
            >
                <div data-testid="ref-bar" />
            </CanvasConfigComposer>,
        );

        expect(screen.getByTestId("ref-bar")).toBeTruthy();
        const textbox = screen.getByRole("textbox");
        expect(textbox.getAttribute("contenteditable")).toBe("true");
        const chip = container.querySelector<HTMLElement>("[data-canvas-ref-chip='true']");
        expect(chip).not.toBeNull();
        expect(chip?.dataset.refLabel).toBe("@图片1");
        expect(chip?.dataset.refNodeId).toBe("img-1");
        expect(chip?.querySelector("[data-canvas-ref-thumb='true']")).not.toBeNull();

        fireEvent.click(screen.getByRole("button", { name: "关闭组装提示词" }));
        expect(onClose).toHaveBeenCalledTimes(1);
    });

    test("触发 @ 菜单时使用统一 MentionMenu 且不直接挂载 <video> 元素", () => {
        const onChange = vi.fn();
        render(
            <CanvasConfigComposer
                value=""
                references={REFERENCES}
                onChange={onChange}
                onClose={vi.fn()}
            >
                <div />
            </CanvasConfigComposer>,
        );

        const textbox = screen.getByRole("textbox");
        textbox.textContent = "中文后@";
        const range = document.createRange();
        range.setStart(textbox.firstChild!, textbox.firstChild!.textContent!.length);
        range.collapse(true);
        const selection = window.getSelection()!;
        selection.removeAllRanges();
        selection.addRange(range);

        fireEvent.input(textbox);

        const menu = document.querySelector("[data-canvas-resource-mention-menu='true']");
        expect(menu).not.toBeNull();
        expect(menu?.querySelector("video")).toBeNull();
        expect(menu?.textContent).toContain("@图片1");
        expect(menu?.textContent).toContain("@视频1");
    });
});
