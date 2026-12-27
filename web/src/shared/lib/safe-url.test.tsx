import { render, screen } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";

import { ExternalLink } from "@/shared/components/ui/external-link";
import { openExternalUrl, sanitizeExternalHref } from "./safe-url";

describe("sanitizeExternalHref 与 ExternalLink", () => {
    test("仅放行显式 http/https/mailto 协议", () => {
        expect(sanitizeExternalHref("https://example.com/a?b=1")).toBe("https://example.com/a?b=1");
        expect(sanitizeExternalHref("http://example.com")).toBe("http://example.com/");
        expect(sanitizeExternalHref("mailto:hi@example.com")).toBe("mailto:hi@example.com");
    });

    test("拦截 javascript/data/vbscript/file/协议相对与控制字符", () => {
        expect(sanitizeExternalHref("javascript:alert(1)")).toBeUndefined();
        expect(sanitizeExternalHref("  JaVaScRiPt:alert(1)")).toBeUndefined();
        expect(sanitizeExternalHref("data:text/html,<script>alert(1)</script>")).toBeUndefined();
        expect(sanitizeExternalHref("vbscript:msgbox(1)")).toBeUndefined();
        expect(sanitizeExternalHref("file:///etc/passwd")).toBeUndefined();
        expect(sanitizeExternalHref("//evil.example.com")).toBeUndefined();
        expect(sanitizeExternalHref("https://example.com/\u0000bad")).toBeUndefined();
        expect(sanitizeExternalHref("")).toBeUndefined();
    });

    test("ExternalLink 合法外链强制 noopener noreferrer，非法链接降级为 span", () => {
        const { rerender } = render(<ExternalLink href="https://example.com/docs">文档</ExternalLink>);
        const link = screen.getByRole("link", { name: "文档" });
        expect(link).toHaveAttribute("href", "https://example.com/docs");
        expect(link).toHaveAttribute("target", "_blank");
        expect(link).toHaveAttribute("rel", "noopener noreferrer");

        rerender(<ExternalLink href="javascript:alert(1)">危险链接</ExternalLink>);
        expect(screen.queryByRole("link", { name: "危险链接" })).toBeNull();
        expect(screen.getByText("危险链接").tagName).toBe("SPAN");
    });

    test("openExternalUrl 仅对白名单协议调用 window.open", () => {
        const openSpy = vi.spyOn(window, "open").mockImplementation(() => null);
        expect(openExternalUrl("javascript:alert(1)")).toBe(false);
        expect(openSpy).not.toHaveBeenCalled();
        expect(openExternalUrl("https://example.com")).toBe(true);
        expect(openSpy).toHaveBeenCalledWith("https://example.com/", "_blank", "noopener,noreferrer");
        openSpy.mockRestore();
    });
});
