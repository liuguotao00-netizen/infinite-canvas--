import { describe, expect, test } from "vitest";

import { CANVAS_SHORTCUT_CATEGORIES, CANVAS_SHORTCUTS, filterCanvasShortcuts } from "./canvas-shortcuts";

describe("画布快捷键检索纯域", () => {
    test("包含 4 大分类及 Mod+J / Mod+S / ? / Mod+1 高频快捷键", () => {
        expect(CANVAS_SHORTCUT_CATEGORIES.map((c) => c.id)).toEqual(["common", "navigation", "selection", "editing"]);
        const ids = new Set(CANVAS_SHORTCUTS.map((s) => s.id));
        expect(ids.has("agent")).toBe(true);
        expect(ids.has("save")).toBe(true);
        expect(ids.has("shortcuts")).toBe(true);
        expect(ids.has("zoom-presets")).toBe(true);
    });

    test("支持按分类过滤与中英文多关键词检索", () => {
        const navOnly = filterCanvasShortcuts("", "navigation");
        expect(navOnly.length).toBeGreaterThan(0);
        expect(navOnly.every((item) => item.category === "navigation")).toBe(true);

        const agentHits = filterCanvasShortcuts("agent 助手");
        expect(agentHits.map((item) => item.id)).toContain("agent");

        const saveHits = filterCanvasShortcuts("save", "common");
        expect(saveHits.map((item) => item.id)).toEqual(["save"]);

        expect(filterCanvasShortcuts("绝对不存在的词条xyz")).toEqual([]);
    });
});
