import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { App as AntdApp, ConfigProvider } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, test, vi } from "vitest";

import type {
    AdminKnowledgeCategoryPageResponse,
    AdminKnowledgeEntryPage,
    AdminKnowledgeImportResponse,
    AdminKnowledgeStats,
} from "@/features/admin";

const mocks = vi.hoisted(() => ({
    fetchStats: vi.fn(),
    toggleSource: vi.fn(),
    resyncSources: vi.fn(),
    fetchEntries: vi.fn(),
    createEntry: vi.fn(),
    updateEntry: vi.fn(),
    deleteEntry: vi.fn(),
    importEntries: vi.fn(),
    reviewEntry: vi.fn(),
    fetchCategories: vi.fn(),
}));

vi.mock("@/features/admin", async () => {
    const actual = await vi.importActual<typeof import("@/features/admin")>("@/features/admin");
    return {
        ...actual,
        fetchAdminKnowledgeStats: (...args: unknown[]) => mocks.fetchStats(...args),
        toggleAdminKnowledgeSource: (...args: unknown[]) => mocks.toggleSource(...args),
        resyncAdminKnowledgeSources: (...args: unknown[]) => mocks.resyncSources(...args),
        fetchAdminKnowledgeEntries: (...args: unknown[]) => mocks.fetchEntries(...args),
        createAdminKnowledgeEntry: (...args: unknown[]) => mocks.createEntry(...args),
        updateAdminKnowledgeEntry: (...args: unknown[]) => mocks.updateEntry(...args),
        deleteAdminKnowledgeEntry: (...args: unknown[]) => mocks.deleteEntry(...args),
        importAdminKnowledgeEntries: (...args: unknown[]) => mocks.importEntries(...args),
        reviewAdminKnowledgeEntry: (...args: unknown[]) => mocks.reviewEntry(...args),
        fetchAdminKnowledgeCategories: (...args: unknown[]) => mocks.fetchCategories(...args),
    };
});

import { useUserStore } from "@/shared/stores/use-user-store";
import AdminKnowledgePage from "./page";

const statsFixture: AdminKnowledgeStats = {
    sourceCount: 2,
    entryCount: 18,
    approvedCount: 12,
    pendingCount: 4,
    rejectedCount: 1,
    expiredCount: 1,
    lastSyncDuplicateCount: 3,
    categoryCoverage: { 美妆个护: 8, "3C 数码": 6 },
    domainCoverage: {
        KB01: 5,
        KB03: 4,
        short_drama: 3,
        brand: 2,
    },
    sources: [
        {
            id: "src-builtin-1",
            scope: "system",
            name: "电商视觉内置知识包",
            description: "覆盖主图、详情页与平台审核规范",
            domain: "KB01",
            sourceType: "builtin",
            repoUrl: "https://github.com/mfncanvas/ecommerce-kb",
            repository: "mfncanvas/ecommerce-kb",
            commitRef: "a1b2c3d4e5f67890",
            license: "MIT",
            licenseText: "MIT License - Permission is hereby granted, free of charge.",
            version: "1.2.0",
            status: "active",
            lastSyncedAt: "2026-12-28T08:00:00Z",
            duplicateCount: 3,
            entryCount: 15,
            createdAt: "2026-12-01T00:00:00Z",
            updatedAt: "2026-12-28T08:00:00Z",
        },
        {
            id: "src-manual-1",
            scope: "system",
            name: "运营手工补充库",
            description: "人工维护的平台避坑清单",
            domain: "KB08",
            sourceType: "manual",
            status: "disabled",
            duplicateCount: 0,
            entryCount: 3,
            createdAt: "2026-12-10T00:00:00Z",
            updatedAt: "2026-12-28T09:00:00Z",
        },
    ],
};

const entriesFixture: AdminKnowledgeEntryPage = {
    items: [
        {
            id: "entry-1",
            sourceId: "src-builtin-1",
            sourceName: "电商视觉内置知识包",
            scope: "system",
            knowledgeDomain: "KB01",
            entryType: "platform_rule",
            title: "美妆主图首屏卖点聚焦规范",
            summary: "主图主体占比 55%-65%，单图不超过 2 个核心卖点",
            guidance: "主图背景保持纯净，产品居中偏下，避免遮挡瓶身 Logo。",
            category: "美妆个护",
            platforms: ["淘宝", "小红书"],
            tags: ["主图", "构图"],
            languages: ["zh-CN"],
            sourceUrl: "https://github.com/mfncanvas/ecommerce-kb/blob/main/kb01.md",
            trustLevel: "first_party",
            reviewStatus: "pending",
            validUntil: "2026-12-31T23:59:59Z",
            createdAt: "2026-12-20T10:00:00Z",
            updatedAt: "2026-12-28T10:00:00Z",
        },
    ],
    total: 1,
    page: 1,
    limit: 20,
};

const categoryCoverageFixture = {
    source: {
        version: "2025-09",
        commit: "7a8b9c0d1e2f",
        url: "https://github.com/Shopify/product-taxonomy",
        license: "MIT",
        nodes: 64292,
        roots: 26,
        leaves: 48120,
        level2: 312,
    },
    industryMethods: 55,
    specializedAncestors: 55,
    coverageBoundary: "覆盖 26 个顶级行业与 64,292 个中英文分类节点，叶级子品类默认继承最近细分祖先方法。",
};

const rootCategoriesFixture: AdminKnowledgeCategoryPageResponse = {
    nodes: [
        {
            node: {
                id: "hb",
                parentId: "",
                rootId: "hb",
                name: "美妆个护",
                nameEn: "Health & Beauty",
                path: "美妆个护",
                pathEn: "Health & Beauty",
                depth: 1,
                children: 12,
                descendants: 480,
            },
            methodAncestorId: "hb",
            methodScope: "specific",
            group: "美妆护肤",
            playbook: {
                id: "pb-hb",
                group: "美妆护肤",
                designKey: "beauty_clean",
                scene: "高透光玻璃器皿与水感质地近景棚拍",
                focus: "突出瓶身轮廓、膏体微距质感与成分信任背书",
                typography: "优雅衬线大标题搭配极细无衬线成分说明",
                layout: "居中留白黄金比例，卖点标签置于右侧三分线",
                story: "先以核心功效抓眼球，再以实测数据与质地特写收口",
            },
        },
        {
            node: {
                id: "el",
                parentId: "",
                rootId: "el",
                name: "消费电子",
                nameEn: "Electronics",
                path: "消费电子",
                pathEn: "Electronics",
                depth: 1,
                children: 18,
                descendants: 1250,
            },
            methodAncestorId: "el-root",
            methodScope: "inherited",
            group: "3C 数码",
            playbook: {
                id: "pb-el",
                group: "3C 数码",
                designKey: "tech_precision",
                scene: "低饱和暗调光影桌面与金属材质高光",
                focus: "突出接口细节、核心参数与多设备协同场景",
                typography: "几何无衬线粗体配等宽参数数字",
                layout: "模块网格对齐，主产品占画面 60% 以上",
                story: "性能参数开篇，场景体验递进，续航与兼容收尾",
            },
        },
    ],
    total: 26,
    page: 1,
    limit: 40,
    lineage: [],
    coverage: categoryCoverageFixture,
};

const childCategoriesFixture: AdminKnowledgeCategoryPageResponse = {
    nodes: [
        {
            node: {
                id: "hb-3-1",
                parentId: "hb-3",
                rootId: "hb",
                name: "精华液",
                nameEn: "Facial Serums",
                path: "美妆个护 > 护肤 > 精华液",
                pathEn: "Health & Beauty > Skin Care > Facial Serums",
                depth: 3,
                children: 0,
                descendants: 0,
            },
            methodAncestorId: "hb-3",
            methodScope: "inherited",
            group: "功效护肤",
            playbook: {
                id: "pb-hb-3",
                group: "功效护肤",
                designKey: "serum_clinical",
                scene: "滴管拉丝微距与通透实验室光效",
                focus: "展示活性成分浓度、吸收度与肤感对比",
                typography: "现代无衬线标题配合清晰数据角标",
                layout: "左瓶身右功效矩阵，保持高信息可读性",
                story: "痛点直击 -> 成分机理 -> 28 天周期实测变化",
            },
        },
    ],
    total: 1,
    page: 1,
    limit: 40,
    // 后端按「当前节点 -> 上级节点 -> 根节点」顺序返回 lineage
    lineage: [
        {
            id: "hb-3",
            parentId: "hb",
            rootId: "hb",
            name: "护肤",
            nameEn: "Skin Care",
            path: "美妆个护 > 护肤",
            pathEn: "Health & Beauty > Skin Care",
            depth: 2,
            children: 8,
            descendants: 42,
        },
        {
            id: "hb",
            parentId: "",
            rootId: "hb",
            name: "美妆个护",
            nameEn: "Health & Beauty",
            path: "美妆个护",
            pathEn: "Health & Beauty",
            depth: 1,
            children: 12,
            descendants: 480,
        },
    ],
    coverage: categoryCoverageFixture,
};

function renderPage() {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={queryClient}>
            <ConfigProvider>
                <AntdApp>
                    <AdminKnowledgePage />
                </AntdApp>
            </ConfigProvider>
        </QueryClientProvider>,
    );
}

describe("AdminKnowledgePage", () => {
    beforeEach(() => {
        Object.defineProperty(window, "matchMedia", {
            writable: true,
            value: (query: string) => ({
                matches: false,
                media: query,
                onchange: null,
                addListener: () => undefined,
                removeListener: () => undefined,
                addEventListener: () => undefined,
                removeEventListener: () => undefined,
                dispatchEvent: () => false,
            }),
        });
        Object.values(mocks).forEach((fn) => fn.mockReset());
        mocks.fetchStats.mockResolvedValue(statsFixture);
        mocks.fetchEntries.mockResolvedValue(entriesFixture);
        mocks.toggleSource.mockResolvedValue({ ...statsFixture.sources[0], status: "disabled" });
        mocks.resyncSources.mockResolvedValue({
            bundleHash: "9f8e7d6c5b4a",
            sourcesInserted: 0,
            sourcesUpdated: 1,
            entriesInserted: 2,
            entriesUpdated: 1,
            skipped: false,
        });
        mocks.reviewEntry.mockResolvedValue({ ...entriesFixture.items[0], reviewStatus: "approved" });
        mocks.createEntry.mockResolvedValue({
            ...entriesFixture.items[0],
            id: "entry-new",
            title: "短剧分镜开场三秒抓钩规则",
            knowledgeDomain: "short_drama",
            reviewStatus: "approved",
        });
        mocks.updateEntry.mockResolvedValue(entriesFixture.items[0]);
        mocks.deleteEntry.mockResolvedValue(true);
        mocks.importEntries.mockResolvedValue({
            sourceId: "src-manual-default",
            sourceName: "平台人工精编知识库",
            imported: 3,
            duplicates: 1,
            skipped: 0,
        } satisfies AdminKnowledgeImportResponse);
        mocks.fetchCategories.mockResolvedValue(rootCategoriesFixture);
        useUserStore.setState({ user: { id: "admin-1", role: "admin" } as never, status: "authenticated", isReady: true });
    });

    test("渲染知识库统计卡片、领域覆盖率、知识源版本与许可证全文", async () => {
        renderPage();

        expect(await screen.findByText("电商视觉内置知识包")).toBeTruthy();
        expect(screen.getByText("知识条目与来源数")).toBeTruthy();
        expect(screen.getByText("有效条数")).toBeTruthy();
        expect(screen.getByText("待审核")).toBeTruthy();
        expect(screen.getByText("已拒绝与已过期")).toBeTruthy();

        // 覆盖率标签区覆盖 KB01–KB10 与通用领域
        expect(screen.getByText("KB01 · 商品行业（5）")).toBeTruthy();
        expect(screen.getByText("短剧分镜（3）")).toBeTruthy();
        expect(screen.getByText("品牌设计（2）")).toBeTruthy();

        // GitHub commit 链接与 7 位短哈希
        expect(screen.getByText("a1b2c3d")).toBeTruthy();
        const repoLink = screen.getByRole("link", { name: /mfncanvas\/ecommerce-kb/ });
        expect(repoLink).toHaveAttribute("href", "https://github.com/mfncanvas/ecommerce-kb/commit/a1b2c3d4e5f67890");
        expect(repoLink).toHaveAttribute("rel", "noopener noreferrer");

        // 展开知识源行查看许可证原文
        const expandBtn = screen.getByRole("button", { name: /Expand row|展开/i });
        fireEvent.click(expandBtn);
        expect(await screen.findByText(/MIT License - Permission is hereby granted/)).toBeTruthy();
    });

    test("支持知识源启停与补齐内置包同步", async () => {
        renderPage();

        const toggleSwitch = await screen.findByRole("switch", { name: "切换知识源 电商视觉内置知识包 状态" });
        fireEvent.click(toggleSwitch);
        await waitFor(() => expect(mocks.toggleSource).toHaveBeenCalledWith("src-builtin-1", false));

        fireEvent.click(screen.getByRole("button", { name: /补齐内置包/ }));
        await waitFor(() => expect(mocks.resyncSources).toHaveBeenCalledTimes(1));
    });

    test("支持切换知识条目 Tab 并执行行内快捷审核通过", async () => {
        renderPage();

        expect(await screen.findByText("电商视觉内置知识包")).toBeTruthy();
        fireEvent.click(screen.getByRole("tab", { name: /知识条目/ }));

        expect(await screen.findByText("美妆主图首屏卖点聚焦规范")).toBeTruthy();
        fireEvent.click(screen.getByRole("button", { name: "通过条目 美妆主图首屏卖点聚焦规范" }));

        await waitFor(() => expect(mocks.reviewEntry).toHaveBeenCalledWith("entry-1", "approved"));
    });

    test("支持弹窗新建系统知识条目并提交规范载荷", async () => {
        renderPage();

        expect(await screen.findByText("电商视觉内置知识包")).toBeTruthy();
        fireEvent.click(screen.getByRole("button", { name: /新建条目/ }));

        const titleInput = await screen.findByLabelText("条目标题");
        const guidanceInput = screen.getByLabelText("指导内容");
        fireEvent.change(titleInput, { target: { value: "短剧分镜开场三秒抓钩规则" } });
        fireEvent.change(guidanceInput, { target: { value: "第 1 镜用特写冲突画面建立悬念，第 2 镜切人物反应。" } });

        fireEvent.click(screen.getByRole("button", { name: "立即创建" }));

        await waitFor(() =>
            expect(mocks.createEntry).toHaveBeenCalledWith(
                expect.objectContaining({
                    title: "短剧分镜开场三秒抓钩规则",
                    knowledgeDomain: "KB01",
                    entryType: "platform_rule",
                    guidance: "第 1 镜用特写冲突画面建立悬念，第 2 镜切人物反应。",
                    reviewStatus: "approved",
                    trustLevel: "first_party",
                }),
            ),
        );
    });

    test("编辑知识条目清空有效期时显式传递 clearValidUntil: true", async () => {
        renderPage();

        expect(await screen.findByText("电商视觉内置知识包")).toBeTruthy();
        fireEvent.click(screen.getByRole("tab", { name: /知识条目/ }));
        expect(await screen.findByText("美妆主图首屏卖点聚焦规范")).toBeTruthy();

        fireEvent.click(screen.getByRole("button", { name: "编辑条目 美妆主图首屏卖点聚焦规范" }));
        expect(await screen.findByText("编辑系统知识条目")).toBeTruthy();

        const validUntilInput = screen.getByLabelText("有效期（可选）");
        const clearBtn = validUntilInput.closest(".ant-picker")?.querySelector(".ant-picker-clear") as HTMLElement | null;
        expect(clearBtn).not.toBeNull();
        fireEvent.mouseDown(clearBtn!);
        fireEvent.mouseUp(clearBtn!);
        fireEvent.click(clearBtn!);

        fireEvent.click(screen.getByRole("button", { name: "保存修改" }));

        await waitFor(() =>
            expect(mocks.updateEntry).toHaveBeenCalledWith(
                "entry-1",
                expect.objectContaining({
                    clearValidUntil: true,
                    validUntil: undefined,
                }),
            ),
        );
    });

    test("支持切换行业品类 Tab，展示覆盖统计、创作方法与展开行详情", async () => {
        renderPage();

        expect(await screen.findByText("电商视觉内置知识包")).toBeTruthy();
        fireEvent.click(screen.getByRole("tab", { name: "行业品类" }));

        expect(await screen.findByRole("button", { name: "美妆个护" })).toBeTruthy();
        expect(screen.getByText("64,292")).toBeTruthy();
        expect(screen.getByText("48,120")).toBeTruthy();
        expect(screen.getByText("分类目录完整覆盖，子品类优先使用最近上级的细分创作方法")).toBeTruthy();

        const shopifyLink = screen.getByRole("link", { name: /Shopify 2025-09 · MIT/ });
        expect(shopifyLink).toHaveAttribute("href", "https://github.com/Shopify/product-taxonomy");
        expect(shopifyLink).toHaveAttribute("rel", "noopener noreferrer");

        expect(screen.getByText("12 个直接下级")).toBeTruthy();
        expect(screen.getByText("共 480 个后代")).toBeTruthy();
        expect(screen.getByText("细分专属")).toBeTruthy();
        expect(screen.getByText("祖先继承")).toBeTruthy();
        expect(screen.getByText("方法祖先：hb")).toBeTruthy();
        expect(screen.getByText("美妆护肤")).toBeTruthy();

        // 展开第一行查看行业场景与创作方法双栏详情
        const beautyRow = screen.getByRole("button", { name: "美妆个护" }).closest("tr");
        expect(beautyRow).not.toBeNull();
        const expandBtn = within(beautyRow as HTMLElement).getByRole("button", { name: /Expand row|展开/i });
        fireEvent.click(expandBtn);

        expect(await screen.findByText("行业场景")).toBeTruthy();
        expect(screen.getByText("高透光玻璃器皿与水感质地近景棚拍")).toBeTruthy();
        expect(screen.getByText("突出瓶身轮廓、膏体微距质感与成分信任背书")).toBeTruthy();
        expect(screen.getByText("优雅衬线大标题搭配极细无衬线成分说明")).toBeTruthy();
        expect(screen.getByText("居中留白黄金比例，卖点标签置于右侧三分线")).toBeTruthy();
        expect(screen.getByText("先以核心功效抓眼球，再以实测数据与质地特写收口")).toBeTruthy();
    });

    test("支持行业品类下钻、反转面包屑回退与中英文/ID 搜索", async () => {
        mocks.fetchCategories.mockImplementation(async (params?: { parent?: string; query?: string }) => {
            if (params?.parent === "hb") {
                return childCategoriesFixture;
            }
            if (params?.query === "精华液") {
                return {
                    ...childCategoriesFixture,
                    lineage: [],
                };
            }
            return rootCategoriesFixture;
        });

        renderPage();
        expect(await screen.findByText("电商视觉内置知识包")).toBeTruthy();
        fireEvent.click(screen.getByRole("tab", { name: "行业品类" }));

        // 点击顶级行业下钻
        const beautyBtn = await screen.findByRole("button", { name: "美妆个护" });
        fireEvent.click(beautyBtn);

        await waitFor(() =>
            expect(mocks.fetchCategories).toHaveBeenCalledWith(
                expect.objectContaining({ parent: "hb", page: 1, limit: 40 }),
                expect.anything(),
            ),
        );
        expect(await screen.findByText("精华液")).toBeTruthy();
        expect(screen.getByText("美妆个护 > 护肤 > 精华液")).toBeTruthy();
        expect(screen.getByText("Health & Beauty > Skin Care > Facial Serums")).toBeTruthy();

        // 验证面包屑顺序已从「护肤 -> 美妆个护」反转为「全部行业 -> 美妆个护 -> 护肤」
        const nav = screen.getByRole("navigation");
        const navButtons = within(nav).getAllByRole("button");
        expect(navButtons.map((btn) => btn.textContent?.trim())).toEqual(["全部行业", "美妆个护", "护肤"]);

        // 点击面包屑「全部行业」回退顶级行业
        fireEvent.click(navButtons[0]);
        await waitFor(() =>
            expect(mocks.fetchCategories).toHaveBeenLastCalledWith(
                expect.objectContaining({ parent: undefined, query: undefined, page: 1, limit: 40 }),
                expect.anything(),
            ),
        );

        // 搜索关键词触发全局查询
        const searchInput = screen.getByLabelText("搜索行业品类");
        fireEvent.change(searchInput, { target: { value: "精华液" } });
        fireEvent.keyDown(searchInput, { key: "Enter", code: "Enter" });

        await waitFor(() =>
            expect(mocks.fetchCategories).toHaveBeenCalledWith(
                expect.objectContaining({ query: "精华液", parent: undefined, page: 1, limit: 40 }),
                expect.anything(),
            ),
        );
    });

    test("支持打开批量导入弹窗、粘贴 JSON 知识包提交并回显新增/去重/异常结果且刷新列表", async () => {
        mocks.importEntries.mockResolvedValueOnce({
            sourceId: "src-manual-default",
            sourceName: "平台人工精编知识库",
            imported: 2,
            duplicates: 1,
            skipped: 1,
            errors: ["第 4 条缺少 guidance 内容，已忽略"],
        } satisfies AdminKnowledgeImportResponse);

        renderPage();
        expect(await screen.findByText("电商视觉内置知识包")).toBeTruthy();

        const statsCallsBefore = mocks.fetchStats.mock.calls.length;
        const entriesCallsBefore = mocks.fetchEntries.mock.calls.length;

        fireEvent.click(screen.getByRole("button", { name: /批量导入/ }));
        expect(await screen.findByText("批量导入系统知识包")).toBeTruthy();

        const jsonContent = JSON.stringify([
            { title: "3C 主图光影层次规范", guidance: "金属边缘保留清晰轮廓高光，暗部不死黑。" },
            { title: "食品主图食欲色彩规范", guidance: "提高暖色调饱和度并保持食材水润微距细节。" },
        ]);
        const contentInput = screen.getByLabelText("导入内容");
        fireEvent.change(contentInput, { target: { value: jsonContent } });

        fireEvent.click(screen.getByRole("button", { name: "开始导入" }));

        await waitFor(() =>
            expect(mocks.importEntries).toHaveBeenCalledWith(
                expect.objectContaining({
                    format: "json",
                    content: jsonContent,
                    defaultDomain: "KB01",
                    defaultEntryType: "platform_rule",
                    defaultReviewStatus: "pending",
                }),
            ),
        );

        expect(await screen.findByText(/目标知识源：平台人工精编知识库/)).toBeTruthy();
        expect(screen.getByText("新增 2 条")).toBeTruthy();
        expect(screen.getByText("去重跳过 1 条")).toBeTruthy();
        expect(screen.getByText("忽略无效 1 条")).toBeTruthy();
        expect(screen.getByText("第 4 条缺少 guidance 内容，已忽略")).toBeTruthy();

        // 导入成功后刷新统计卡片与条目列表
        await waitFor(() => expect(mocks.fetchStats.mock.calls.length).toBeGreaterThan(statsCallsBefore));
        await waitFor(() => expect(mocks.fetchEntries.mock.calls.length).toBeGreaterThan(entriesCallsBefore));
    });

    test("支持切换 Markdown 文档拆条格式、指定新知识源并提交回显结果", async () => {
        mocks.importEntries.mockResolvedValueOnce({
            sourceId: "src-md-1",
            sourceName: "平台运营 SOP",
            imported: 4,
            duplicates: 2,
            skipped: 0,
        } satisfies AdminKnowledgeImportResponse);

        renderPage();
        expect(await screen.findByText("电商视觉内置知识包")).toBeTruthy();

        fireEvent.click(screen.getByRole("button", { name: /批量导入/ }));
        expect(await screen.findByText("批量导入系统知识包")).toBeTruthy();

        fireEvent.click(screen.getByText("Markdown 文档拆条"));

        const sourceNameInput = screen.getByLabelText("新知识源名称（可选）");
        fireEvent.change(sourceNameInput, { target: { value: "平台运营 SOP" } });

        const markdownContent = "## 主图首屏规范\n保持主体占比 60%。\n\n## 详情页结构\n三段式递进讲解核心卖点。";
        const contentInput = screen.getByLabelText("导入内容");
        fireEvent.change(contentInput, { target: { value: markdownContent } });

        fireEvent.click(screen.getByRole("button", { name: "开始导入" }));

        await waitFor(() =>
            expect(mocks.importEntries).toHaveBeenCalledWith(
                expect.objectContaining({
                    format: "markdown",
                    sourceName: "平台运营 SOP",
                    content: markdownContent,
                    defaultDomain: "KB01",
                    defaultEntryType: "platform_rule",
                    defaultReviewStatus: "pending",
                }),
            ),
        );

        expect(await screen.findByText(/目标知识源：平台运营 SOP/)).toBeTruthy();
        expect(screen.getByText("新增 4 条")).toBeTruthy();
        expect(screen.getByText("去重跳过 2 条")).toBeTruthy();
    });
});
