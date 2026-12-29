import { describe, expect, it } from "vitest";

import {
    AGENT_DOCK_MIN_VIEWPORT,
    clampAgentFloatingBounds,
    defaultAgentFloatingBounds,
    resolveEffectiveAgentDockMode,
} from "./agent-panel-dock";
import {
    AGENT_LONG_TEXT_PASTE_CHARS,
    composePromptWithTextAttachments,
    createAgentTextAttachment,
    shouldConvertPasteToAttachment,
    updateAgentTextAttachment,
} from "./agent-composer-attachments";

describe("agent-panel-dock（停靠与自由浮动纯域几何）", () => {
    it("窄屏强制浮动，宽屏尊重用户偏好", () => {
        expect(resolveEffectiveAgentDockMode("docked", AGENT_DOCK_MIN_VIEWPORT - 1)).toBe("floating");
        expect(resolveEffectiveAgentDockMode("docked", AGENT_DOCK_MIN_VIEWPORT)).toBe("docked");
        expect(resolveEffectiveAgentDockMode("floating", 1440)).toBe("floating");
    });

    it("默认浮动与拖拽越界坐标始终被夹紧在当前视口可见区", () => {
        const defaults = defaultAgentFloatingBounds(1440, 900, 420);
        expect(defaults.x).toBeGreaterThanOrEqual(16);
        expect(defaults.y).toBeGreaterThanOrEqual(64);
        expect(defaults.x + defaults.width).toBeLessThanOrEqual(1440 - 16);

        const clamped = clampAgentFloatingBounds({ x: 9999, y: -200, width: 1200, height: 1500 }, 1280, 720);
        expect(clamped.x).toBeGreaterThanOrEqual(16);
        expect(clamped.y).toBeGreaterThanOrEqual(16);
        expect(clamped.x + clamped.width).toBeLessThanOrEqual(1280 - 16);
        expect(clamped.y + clamped.height).toBeLessThanOrEqual(720 - 16);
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

