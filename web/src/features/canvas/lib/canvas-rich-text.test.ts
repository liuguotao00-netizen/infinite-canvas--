import { describe, expect, test } from "vitest";

import { canvasRichTextHTML, isSafeCanvasRichTextLink, sanitizeCanvasRichTextHTML } from "./canvas-rich-text";

describe("isSafeCanvasRichTextLink", () => {
    test("允许 http/https/mailto/tel 链接", () => {
        expect(isSafeCanvasRichTextLink("https://example.com")).toBe(true);
        expect(isSafeCanvasRichTextLink("http://example.com")).toBe(true);
        expect(isSafeCanvasRichTextLink("mailto:a@example.com")).toBe(true);
        expect(isSafeCanvasRichTextLink("tel:10086")).toBe(true);
    });

    test("拒绝脚本与非法协议", () => {
        expect(isSafeCanvasRichTextLink("javascript:alert(1)")).toBe(false);
        expect(isSafeCanvasRichTextLink("data:text/html,hi")).toBe(false);
        expect(isSafeCanvasRichTextLink("vbscript:msgbox(1)")).toBe(false);
        expect(isSafeCanvasRichTextLink("")).toBe(false);
    });
});

describe("sanitizeCanvasRichTextHTML（DOMPurify 消毒）", () => {
    test("剥离 script、img onerror、事件处理器、javascript 协议与危险内联样式", () => {
        const dirty = [
            `<p onclick="alert(1)" style="text-align: center; background: url(javascript:alert(1)); position: fixed">安全正文</p>`,
            `<script>alert('xss')</script>`,
            `<img src="x" onerror="alert(2)" />`,
            `<a href="javascript:alert(3)" onmouseover="alert(4)">恶意外链</a>`,
            `<a href="https://example.com/guide">正常外链</a>`,
            `<span style="color: #2563eb; expression(alert(5))">高亮</span>`,
        ].join("");

        const clean = sanitizeCanvasRichTextHTML(dirty);
        expect(clean).not.toContain("<script");
        expect(clean).not.toContain("onerror");
        expect(clean).not.toContain("onclick");
        expect(clean).not.toContain("onmouseover");
        expect(clean).not.toContain("javascript:");
        expect(clean).not.toContain("expression(");
        expect(clean).not.toContain("position:");
        expect(clean).toContain("text-align: center");
        expect(clean).toContain("color: #2563eb");
        expect(clean).toContain('href="https://example.com/guide"');
        expect(clean).toContain('rel="noopener noreferrer"');
        expect(clean).toContain('target="_blank"');
    });

    test("Tiptap JSON 渲染结果强制带 noopener noreferrer 且剥离危险链接", () => {
        const html = canvasRichTextHTML({
            type: "doc",
            content: [
                {
                    type: "paragraph",
                    content: [
                        {
                            type: "text",
                            text: "安全链接",
                            marks: [{ type: "link", attrs: { href: "https://example.com" } }],
                        },
                        {
                            type: "text",
                            text: "恶意链接",
                            marks: [{ type: "link", attrs: { href: "javascript:alert(1)" } }],
                        },
                    ],
                },
            ],
        });
        expect(html).toContain('href="https://example.com"');
        expect(html).toContain('rel="noopener noreferrer"');
        expect(html).not.toContain("javascript:");
    });
});
