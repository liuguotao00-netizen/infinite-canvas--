import { render, screen } from "@testing-library/react";
import { describe, expect, test } from "vitest";

import { PluginMarkdown } from "./plugin-markdown";

describe("PluginMarkdown", () => {
    test("渲染外链（含 noopener noreferrer）与包裹后的 GFM 表格", () => {
        const source = [
            "访问 [官方文档](https://example.com/docs)",
            "",
            "| 字段 | 说明 |",
            "| --- | --- |",
            "| siteOrigin | 公网地址 |",
        ].join("\n");

        const { container } = render(<PluginMarkdown source={source} className="custom-doc" />);

        const link = screen.getByRole("link", { name: "官方文档" });
        expect(link.getAttribute("href")).toBe("https://example.com/docs");
        expect(link.getAttribute("target")).toBe("_blank");
        expect(link.getAttribute("rel")).toBe("noopener noreferrer");

        const tableWrap = container.querySelector(".plugin-markdown-table-wrap");
        expect(tableWrap).toBeTruthy();
        expect(tableWrap?.querySelector("table")).toBeTruthy();
        expect(screen.getByText("siteOrigin")).toBeTruthy();
    });
});
