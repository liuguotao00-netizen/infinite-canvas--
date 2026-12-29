// @vitest-environment jsdom
import { useState } from "react";
import { afterEach, describe, expect, test, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";

import type { CanvasResourceReference } from "../utils/canvas-resource-references";
import { CanvasResourceMentionTextarea } from "./canvas-resource-mention-textarea";

vi.mock("@/shared/hooks/use-resource-access-url", () => ({
    useResourceAccessUrl: (_key?: string, fallback?: string) => fallback || "",
}));

afterEach(cleanup);

const REFERENCES: CanvasResourceReference[] = [
    {
        id: "img-1",
        nodeId: "img-1",
        kind: "image",
        label: "图片1",
        title: "首图",
        previewUrl: "https://example.com/a.png",
        active: true,
    },
    {
        id: "region-1",
        nodeId: "region-1",
        kind: "image",
        label: "区域1",
        mentionToken: "@区域1",
        title: "标记区域",
        previewUrl: "https://example.com/r.png",
        active: true,
    },
];

function Harness({ initial = "", onValue }: { initial?: string; onValue?: (v: string) => void }) {
    const [value, setValue] = useState(initial);
    return (
        <CanvasResourceMentionTextarea
            aria-label="文本节点编辑"
            value={value}
            references={REFERENCES}
            onChange={(next) => {
                setValue(next);
                onValue?.(next);
            }}
        />
    );
}

describe("CanvasResourceMentionTextarea 统一 @ 触发与保留 @ 前缀", () => {
    test("支持行首、中文后与标点后触发 @ 菜单，并阻止邮箱地址误触", () => {
        render(<Harness />);
        const textarea = screen.getByLabelText("文本节点编辑") as HTMLTextAreaElement;

        fireEvent.change(textarea, { target: { value: "user@example", selectionStart: 12 } });
        expect(document.querySelector("[data-canvas-resource-mention-menu='true']")).toBeNull();

        fireEvent.change(textarea, { target: { value: "参考@", selectionStart: 3 } });
        const menu = document.querySelector("[data-canvas-resource-mention-menu='true']");
        expect(menu).not.toBeNull();
        expect(menu?.textContent).toContain("@图片1");
        expect(menu?.textContent).toContain("@区域1");
    });

    test("选中引用后保留单一 @ 前缀，不再抹掉 @ 插入裸文本", () => {
        const onValue = vi.fn();
        render(<Harness onValue={onValue} />);
        const textarea = screen.getByLabelText("文本节点编辑") as HTMLTextAreaElement;

        fireEvent.change(textarea, { target: { value: "把@", selectionStart: 2 } });
        fireEvent.keyDown(textarea, { key: "Enter" });
        expect(textarea.value).toBe("把@图片1 ");
        expect(onValue).toHaveBeenLastCalledWith("把@图片1 ");

        // 继续在中文标点后输入 @ 并选中自带 @ 前缀的 mentionToken，确保不会出现 @@区域1
        const nextDraft = `${textarea.value}，@区域`;
        fireEvent.change(textarea, { target: { value: nextDraft, selectionStart: nextDraft.length } });
        fireEvent.keyDown(textarea, { key: "Enter" });
        expect(textarea.value).toBe("把@图片1 ，@区域1 ");
        expect(textarea.value).not.toContain("@@");
    });
});
