// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { useKnowledgeStore } from "@/shared/stores/use-knowledge-store";
import type { KnowledgeSourceItem } from "@/shared/types/knowledge";
import { CanvasAgentKnowledgePopover } from "./canvas-agent-knowledge-popover";

const MOCK_SOURCES: KnowledgeSourceItem[] = [
    {
        id: "kb-vi",
        scope: "user",
        name: "声学品牌 VI 手册",
        description: "字体、留白与广告禁词",
        domain: "品牌设计",
        sourceType: "manual",
        status: "active",
        duplicateCount: 0,
        entryCount: 3,
        createdAt: "2026-01-01T00:00:00Z",
        updatedAt: "2026-01-01T00:00:00Z",
    },
    {
        id: "kb-sku",
        scope: "user",
        name: "秋季耳机 SKU 参数表",
        description: "已核验的材质、尺寸与卖点",
        domain: "商品事实",
        sourceType: "manual",
        status: "active",
        duplicateCount: 0,
        entryCount: 5,
        createdAt: "2026-01-01T00:00:00Z",
        updatedAt: "2026-01-01T00:00:00Z",
    },
];

describe("CanvasAgentKnowledgePopover（方案 C 快捷场景 + Linear 极简单列）", () => {
    beforeEach(() => {
        window.localStorage.clear();
        useKnowledgeStore.setState({
            systemAvailable: true,
            systemCount: 42,
            userSources: MOCK_SOURCES,
            entriesBySource: {},
            mountPrefs: {},
            isLoading: false,
            loadingEntriesSourceId: null,
            loadSources: vi.fn().mockResolvedValue(undefined),
        });
    });

    afterEach(() => {
        cleanup();
        vi.restoreAllMocks();
    });

    it("支持系统知识库开关、快捷场景切换、搜索过滤与复选框固定挂载（不写入正文）", () => {
        const onInsertKnowledge = vi.fn();
        const onOpenLibrary = vi.fn();

        render(
            <CanvasAgentKnowledgePopover
                projectId="proj-1"
                onInsertKnowledge={onInsertKnowledge}
                onOpenLibrary={onOpenLibrary}
            />,
        );

        const trigger = screen.getByRole("button", { name: "知识库" });
        fireEvent.click(trigger);

        const panel = document.querySelector<HTMLElement>('[data-canvas-knowledge-popover="true"]');
        expect(panel).toBeTruthy();

        // 1. 系统知识库默认开启，「智能自动」默认高亮；支持同时多选「电商主图 + 详情长图」
        const sysSwitch = within(panel!).getByRole("switch", { name: "系统知识库" });
        expect(sysSwitch.getAttribute("aria-checked")).toBe("true");
        const autoBtn = within(panel!).getByRole("button", { name: "智能自动" });
        expect(autoBtn.getAttribute("aria-pressed")).toBe("true");

        const mainBtn = within(panel!).getByRole("button", { name: "电商主图" });
        const detailBtn = within(panel!).getByRole("button", { name: "详情长图" });
        fireEvent.click(mainBtn);
        fireEvent.click(detailBtn);
        expect(useKnowledgeStore.getState().getMountPref("proj-1").presets).toEqual([
            "ecommerce_main",
            "ecommerce_detail",
        ]);
        expect(mainBtn.getAttribute("aria-pressed")).toBe("true");
        expect(detailBtn.getAttribute("aria-pressed")).toBe("true");
        expect(autoBtn.getAttribute("aria-pressed")).toBe("false");

        // 2. 勾选固定挂载到当前画布（绝不触发 onInsertKnowledge 写入输入框正文）
        const viRow = within(panel!).getByRole("checkbox", { name: /声学品牌 VI 手册/ });
        expect(viRow.getAttribute("aria-checked")).toBe("false");
        fireEvent.click(viRow);
        expect(useKnowledgeStore.getState().getMountPref("proj-1").pinnedSourceIds).toEqual(["kb-vi"]);
        expect(onInsertKnowledge).not.toHaveBeenCalled();

        // 角标计数 = 2（两个已选场景） + 1（固定知识库） = 3
        expect(trigger.textContent).toContain("3");

        // 点击「智能自动」一键清空 presets 为 []，角标退回 1（仅固定知识库）
        fireEvent.click(autoBtn);
        expect(useKnowledgeStore.getState().getMountPref("proj-1").presets).toEqual([]);
        expect(autoBtn.getAttribute("aria-pressed")).toBe("true");
        expect(trigger.textContent).toContain("1");

        // 3. 搜索过滤单列
        const searchInput = within(panel!).getByPlaceholderText("搜索知识库...");
        fireEvent.change(searchInput, { target: { value: "耳机" } });
        expect(within(panel!).queryByText("声学品牌 VI 手册")).toBeNull();
        expect(within(panel!).getByText("秋季耳机 SKU 参数表")).toBeTruthy();

        // 4. 关闭系统知识库总开关
        fireEvent.click(sysSwitch);
        expect(useKnowledgeStore.getState().getMountPref("proj-1").autoSystem).toBe(false);
    });

    it("支持悬停 # 点名一键插入及底部打开「我的知识库」管理弹窗", () => {
        const onInsertKnowledge = vi.fn();
        const onOpenLibrary = vi.fn();

        render(
            <CanvasAgentKnowledgePopover
                projectId="proj-2"
                onInsertKnowledge={onInsertKnowledge}
                onOpenLibrary={onOpenLibrary}
            />,
        );

        const trigger = screen.getByRole("button", { name: "知识库" });
        fireEvent.click(trigger);

        // 点击 # 点名按钮，触发回调并关闭弹层
        fireEvent.click(screen.getByRole("button", { name: "点名 秋季耳机 SKU 参数表" }));
        expect(onInsertKnowledge).toHaveBeenCalledWith("kb-sku");
        expect(document.querySelector('[data-canvas-knowledge-popover="true"]')).toBeNull();

        // 再次打开，点击底部「管理我的知识库」
        fireEvent.click(trigger);
        fireEvent.click(screen.getByRole("button", { name: /管理我的知识库/ }));
        expect(onOpenLibrary).toHaveBeenCalledTimes(1);
    });
});
