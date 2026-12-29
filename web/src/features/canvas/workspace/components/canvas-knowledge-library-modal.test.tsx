// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { useKnowledgeStore } from "@/shared/stores/use-knowledge-store";
import type { KnowledgeEntryItem, KnowledgeSourceItem } from "@/shared/types/knowledge";
import { CanvasKnowledgeLibraryModal } from "./canvas-knowledge-library-modal";

const SOURCE_A: KnowledgeSourceItem = {
    id: "kb-vi",
    scope: "user",
    name: "声学品牌 VI 手册",
    description: "字体、留白与广告禁词",
    domain: "品牌设计",
    sourceType: "manual",
    status: "active",
    duplicateCount: 0,
    entryCount: 1,
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "2026-01-01T00:00:00Z",
};

const SOURCE_B: KnowledgeSourceItem = {
    id: "kb-sku",
    scope: "user",
    name: "秋季耳机 SKU 参数表",
    description: "材质与实测重量",
    domain: "商品事实",
    sourceType: "manual",
    status: "active",
    duplicateCount: 0,
    entryCount: 1,
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "2026-01-01T00:00:00Z",
};

const ENTRY_A1: KnowledgeEntryItem = {
    id: "ent-1",
    sourceId: "kb-vi",
    scope: "user",
    knowledgeDomain: "品牌设计",
    entryType: "rule",
    title: "排版与留白",
    summary: "单图有效留白 ≥ 35%，禁用霓虹发光。",
    guidance: "单图有效留白 ≥ 35%，禁用霓虹发光。",
    category: "品牌设计",
    platforms: [],
    tags: [],
    languages: ["zh-CN"],
    trustLevel: "user",
    reviewStatus: "approved",
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "2026-01-01T00:00:00Z",
};

describe("CanvasKnowledgeLibraryModal（居中双栏弹窗）", () => {
    const createSourceMock = vi.fn();
    const deleteSourceMock = vi.fn();
    const createEntriesMock = vi.fn();
    const updateEntryMock = vi.fn();
    const deleteEntryMock = vi.fn();

    beforeEach(() => {
        window.localStorage.clear();
        createSourceMock.mockReset();
        deleteSourceMock.mockReset();
        createEntriesMock.mockReset();
        updateEntryMock.mockReset();
        deleteEntryMock.mockReset();

        useKnowledgeStore.setState({
            systemAvailable: true,
            systemCount: 10,
            userSources: [SOURCE_A, SOURCE_B],
            entriesBySource: {
                [SOURCE_A.id]: [ENTRY_A1],
                [SOURCE_B.id]: [],
            },
            mountPrefs: {},
            isLoading: false,
            loadingEntriesSourceId: null,
            loadSources: vi.fn().mockResolvedValue(undefined),
            loadEntries: vi.fn().mockResolvedValue([]),
            createSource: createSourceMock,
            deleteSource: deleteSourceMock,
            createEntries: createEntriesMock,
            updateEntry: updateEntryMock,
            deleteEntry: deleteEntryMock,
        });
    });

    afterEach(() => {
        cleanup();
        vi.restoreAllMocks();
    });

    it("支持左列切换知识集、右列一键挂载同步以及条目编辑与删除", async () => {
        updateEntryMock.mockResolvedValue({ ...ENTRY_A1, title: "排版与留白 v2", guidance: "留白 ≥ 40%" });
        deleteEntryMock.mockResolvedValue(undefined);

        render(<CanvasKnowledgeLibraryModal open projectId="proj-1" onClose={vi.fn()} />);

        const dialog = screen.getByRole("dialog", { name: "我的知识库" });
        expect(dialog).toBeTruthy();
        expect(screen.getByText("排版与留白")).toBeTruthy();

        // 1. 点击「挂载到当前画布」与 store 实时同步
        const mountBtn = screen.getByRole("button", { name: "挂载到当前画布" });
        fireEvent.click(mountBtn);
        expect(useKnowledgeStore.getState().getMountPref("proj-1").pinnedSourceIds).toEqual(["kb-vi"]);
        expect(screen.getByRole("button", { name: "已挂载到画布" })).toBeTruthy();

        // 2. 编辑条目
        fireEvent.click(screen.getByRole("button", { name: "编辑条目 排版与留白" }));
        fireEvent.change(screen.getByLabelText("编辑条目标题"), { target: { value: "排版与留白 v2" } });
        fireEvent.change(screen.getByLabelText("编辑条目内容"), { target: { value: "留白 ≥ 40%" } });
        fireEvent.click(screen.getByRole("button", { name: "保存" }));
        await waitFor(() => {
            expect(updateEntryMock).toHaveBeenCalledWith("kb-vi", "ent-1", {
                title: "排版与留白 v2",
                content: "留白 ≥ 40%",
            });
        });

        // 3. 删除条目
        fireEvent.click(screen.getByRole("button", { name: "删除条目 排版与留白" }));
        await waitFor(() => {
            expect(deleteEntryMock).toHaveBeenCalledWith("kb-vi", "ent-1");
        });
    });

    it("支持新建知识库、单行回车快添规则以及切换粘贴 Markdown 批量拆条", async () => {
        createSourceMock.mockResolvedValue({
            ...SOURCE_A,
            id: "kb-new",
            name: "短剧角色库",
            entryCount: 0,
        });
        createEntriesMock.mockResolvedValue([ENTRY_A1]);

        render(<CanvasKnowledgeLibraryModal open projectId="proj-1" onClose={vi.fn()} />);

        // 1. 单行回车快速添加一条规则
        const quickInput = screen.getByPlaceholderText("快速添加一条规则或商品事实，回车保存...");
        fireEvent.change(quickInput, { target: { value: "禁用绝对化广告词" } });
        fireEvent.keyDown(quickInput, { key: "Enter" });
        await waitFor(() => {
            expect(createEntriesMock).toHaveBeenCalledWith("kb-vi", { content: "禁用绝对化广告词" });
        });

        // 2. 切换至「粘贴 Markdown 批量拆条」模式并导入
        fireEvent.click(screen.getByRole("button", { name: "粘贴 Markdown 批量拆条" }));
        const mdArea = screen.getByPlaceholderText(/粘贴 Markdown 文本/);
        fireEvent.change(mdArea, { target: { value: "## 规则一\n内容一\n## 规则二\n内容二" } });
        fireEvent.click(screen.getByRole("button", { name: "批量拆条导入" }));
        await waitFor(() => {
            expect(createEntriesMock).toHaveBeenCalledWith("kb-vi", {
                markdownText: "## 规则一\n内容一\n## 规则二\n内容二",
            });
        });

        // 3. 点击「新建」创建新知识库
        fireEvent.click(screen.getByRole("button", { name: "新建" }));
        const nameInput = screen.getByPlaceholderText(/知识库名称/);
        fireEvent.change(nameInput, { target: { value: "短剧角色库" } });
        fireEvent.click(screen.getByRole("button", { name: "创建" }));
        await waitFor(() => {
            expect(createSourceMock).toHaveBeenCalledWith({
                name: "短剧角色库",
                description: undefined,
                domain: undefined,
            });
        });
    });
});
