import type { JSONContent } from "@tiptap/core";
import { generateHTML } from "@tiptap/core";
import CharacterCount from "@tiptap/extension-character-count";
import Color from "@tiptap/extension-color";
import Highlight from "@tiptap/extension-highlight";
import Placeholder from "@tiptap/extension-placeholder";
import TextAlign from "@tiptap/extension-text-align";
import { TextStyle } from "@tiptap/extension-text-style";
import StarterKit from "@tiptap/starter-kit";
import DOMPurify from "dompurify";

import { sanitizeExternalHref } from "@/shared/lib/safe-url";

const ALLOWED_RICH_TEXT_TAGS = [
    "p",
    "br",
    "hr",
    "h1",
    "h2",
    "h3",
    "strong",
    "b",
    "em",
    "i",
    "s",
    "del",
    "u",
    "code",
    "pre",
    "blockquote",
    "ul",
    "ol",
    "li",
    "a",
    "span",
    "mark",
];
const ALLOWED_RICH_TEXT_ATTRS = ["href", "class", "style", "data-color"];
const ALLOWED_STYLE_PROPS = new Set(["color", "background-color", "text-align"]);
const DANGEROUS_STYLE_VALUE_PATTERN = /url\s*\(|expression\s*\(|@import|javascript:|vbscript:|data:|behavior\s*:/i;
const SAFE_ALIGN_VALUES = new Set(["left", "center", "right", "justify", "start", "end"]);
const SAFE_COLOR_VALUE_PATTERN = /^(?:#[0-9a-f]{3,8}|(?:rgb|rgba|hsl|hsla)\([0-9.,%\s/+-]+\)|[a-z]{3,24})$/i;

function sanitizeInlineStyle(raw: string): string {
    const declarations: string[] = [];
    for (const part of raw.split(";")) {
        const colonIndex = part.indexOf(":");
        if (colonIndex <= 0) continue;
        const prop = part.slice(0, colonIndex).trim().toLowerCase();
        const value = part.slice(colonIndex + 1).trim();
        if (!ALLOWED_STYLE_PROPS.has(prop) || !value || DANGEROUS_STYLE_VALUE_PATTERN.test(value)) continue;
        if (prop === "text-align") {
            if (!SAFE_ALIGN_VALUES.has(value.toLowerCase())) continue;
        } else if (!SAFE_COLOR_VALUE_PATTERN.test(value)) {
            continue;
        }
        declarations.push(`${prop}: ${value}`);
    }
    return declarations.join("; ");
}

/** 画布文本节点富文本与协同合并共用的唯一 Tiptap 扩展集合。 */
export function createCanvasRichTextExtensions(placeholder?: string) {
    return [
        StarterKit.configure({ heading: { levels: [1, 2, 3] }, link: { openOnClick: false, autolink: true } }),
        TextAlign.configure({ types: ["heading", "paragraph"] }),
        TextStyle,
        Color.configure({ types: ["textStyle"] }),
        Highlight.configure({ multicolor: true }),
        CharacterCount,
        ...(placeholder ? [Placeholder.configure({ placeholder })] : []),
    ];
}

/**
 * 使用 DOMPurify + Tiptap 严格标签/属性/样式/协议白名单消毒富文本 HTML：
 * - 剥离所有脚本、事件处理器（on*）、危险样式值与非法协议链接；
 * - 合法外链统一强制 `target="_blank" rel="noopener noreferrer"`。
 */
export function sanitizeCanvasRichTextHTML(rawHTML: string): string {
    if (!rawHTML || typeof window === "undefined") return "";
    const purified = DOMPurify.sanitize(rawHTML, {
        ALLOWED_TAGS: ALLOWED_RICH_TEXT_TAGS,
        ALLOWED_ATTR: ALLOWED_RICH_TEXT_ATTRS,
        ALLOW_DATA_ATTR: false,
    });
    const template = window.document.createElement("template");
    template.innerHTML = purified;
    template.content.querySelectorAll("*").forEach((element) => {
        if (element.hasAttribute("style")) {
            const safeStyle = sanitizeInlineStyle(element.getAttribute("style") || "");
            if (safeStyle) element.setAttribute("style", safeStyle);
            else element.removeAttribute("style");
        }
        if (element.hasAttribute("data-color")) {
            const color = (element.getAttribute("data-color") || "").trim();
            if (!SAFE_COLOR_VALUE_PATTERN.test(color)) element.removeAttribute("data-color");
        }
    });
    template.content.querySelectorAll("a[href]").forEach((link) => {
        const href = link.getAttribute("href") || "";
        if (!isSafeCanvasRichTextLink(href)) {
            link.removeAttribute("href");
            link.removeAttribute("target");
            link.removeAttribute("rel");
            return;
        }
        link.setAttribute("target", "_blank");
        link.setAttribute("rel", "noopener noreferrer");
    });
    return template.innerHTML;
}

/** 把 Tiptap JSON 渲染为可展示 HTML：只接受结构化 JSON，并经 DOMPurify 严格消毒。 */
export function canvasRichTextHTML(document?: Record<string, unknown>) {
    if (!document || typeof window === "undefined") return "";
    try {
        return sanitizeCanvasRichTextHTML(generateHTML(document as JSONContent, createCanvasRichTextExtensions()));
    } catch {
        return "";
    }
}

export function isSafeCanvasRichTextLink(href: string) {
    if (sanitizeExternalHref(href)) return true;
    const value = href.trim();
    if (!value) return false;
    try {
        const url = new URL(value);
        return url.protocol === "tel:" && Boolean(url.pathname.trim());
    } catch {
        return false;
    }
}
