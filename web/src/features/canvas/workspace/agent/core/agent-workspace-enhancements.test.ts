import { describe, expect, it } from "vitest";

import {
    AGENT_PREVIEW_WIDTH,
    clampAgentPreviewPosition,
} from "./agent-panel-dock";
import {
    AGENT_LONG_TEXT_PASTE_CHARS,
    composePromptWithTextAttachments,
    createAgentTextAttachment,
    shouldConvertPasteToAttachment,
    updateAgentTextAttachment,
} from "./agent-composer-attachments";

describe("agent-panel-dock（全屏态画布预览窗纯域几何）", () => {
    it("拖拽越界坐标始终夹紧在当前视口安全区内", () => {
        const clamped = clampAgentPreviewPosition({ x: 9999, y: -200 }, 1280, 720);
        expect(clamped.x).toBe(1280 - AGENT_PREVIEW_WIDTH - 24);
        expect(clamped.y).toBe(64);
    });
});

describe("agent-composer-attachments（超长文本粘贴转附件芯片）", () => {
    it("达到字符数或行数阈值时自动转为附件芯片，短文本直输不拦截", () => {
        expect(shouldConvertPasteToAttachment("普通短句")).toBe(false);
        expect(shouldConvertPasteToAttachment("a".repeat(AGENT_LONG_TEXT_PASTE_CHARS))).toBe(true);
        expect(shouldConvertPasteToAttachment(Array.from({ length: 12 }, (_, i) => `行${i + 1}`).join("\n"))).toBe(true);
    });

    it("创建、编辑附件并在提交时与正文稳定拼接", () => {
        const attachment = createAgentTextAttachment("第一幕 咖啡馆\n镜头一特写", "a1", 0);
        expect(attachment.title).toBe("第一幕 咖啡馆");
        expect(attachment.lineCount).toBe(2);

        const edited = updateAgentTextAttachment(attachment, "第二幕 雨夜\n中景跟拍\n旁白");
        expect(edited.title).toBe("第二幕 雨夜");
        expect(edited.lineCount).toBe(3);

        const composed = composePromptWithTextAttachments("请拆成 4 个分镜", [edited]);
        expect(composed).toContain("请拆成 4 个分镜");
        expect(composed).toContain("【附加文本 1：第二幕 雨夜】");
        expect(composed).toContain("中景跟拍");
    });
});

