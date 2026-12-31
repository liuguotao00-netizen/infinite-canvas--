import { describe, expect, it } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import {
    CANVAS_NOTE_ACCENT_ORDER,
    DEFAULT_NOTE_ACCENT_COLOR,
    DEFAULT_NOTE_FONT_SIZE,
    convertNoteToTextNode,
    normalizeNoteAccentColor,
    normalizeNoteFontSize,
    resolveCanvasNotePalette,
} from "./canvas-note";

describe("canvas-note 纯域规则", () => {
    it("合法化配色与字号并输出浅深双主题色板", () => {
        expect(normalizeNoteAccentColor(undefined)).toBe(DEFAULT_NOTE_ACCENT_COLOR);
        expect(normalizeNoteAccentColor("invalid-color")).toBe(DEFAULT_NOTE_ACCENT_COLOR);
        expect(normalizeNoteAccentColor("teal")).toBe("teal");

        expect(normalizeNoteFontSize(undefined)).toBe(DEFAULT_NOTE_FONT_SIZE);
        expect(normalizeNoteFontSize(4)).toBe(11);
        expect(normalizeNoteFontSize(99)).toBe(64);
        expect(normalizeNoteFontSize(18)).toBe(18);

        for (const color of CANVAS_NOTE_ACCENT_ORDER) {
            const light = resolveCanvasNotePalette(color, "light");
            const dark = resolveCanvasNotePalette(color, "dark");
            expect(light.surface).not.toBe(dark.surface);
            expect(light.text).not.toBe(dark.text);
        }
    });

    it("convertNoteToTextNode 无损升级为文本节点并清理便笺色板", () => {
        const note: CanvasNodeData = {
            id: "note-1",
            type: CanvasNodeType.Note,
            title: "便笺",
            position: { x: 100, y: 200 },
            width: 260,
            height: 220,
            metadata: {
                content: "分镜一：逆光特写",
                accentColor: "amber",
                fontSize: 18,
            },
        };
        const upgraded = convertNoteToTextNode(note);
        expect(upgraded.type).toBe(CanvasNodeType.Text);
        expect(upgraded.id).toBe("note-1");
        expect(upgraded.title).toBe("文本");
        expect(upgraded.width).toBe(340);
        expect(upgraded.height).toBe(240);
        expect(upgraded.metadata?.content).toBe("分镜一：逆光特写");
        expect(upgraded.metadata?.fontSize).toBe(18);
        expect(upgraded.metadata?.accentColor).toBeUndefined();

        const manualNote: CanvasNodeData = {
            ...note,
            title: "审稿意见",
            width: 500,
            height: 360,
            metadata: { ...note.metadata, manualTitle: true },
        };
        const upgradedManual = convertNoteToTextNode(manualNote);
        expect(upgradedManual.title).toBe("审稿意见");
        expect(upgradedManual.width).toBe(500);
        expect(upgradedManual.height).toBe(360);
    });
});
