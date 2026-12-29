import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { App as AntdApp, ConfigProvider } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, test, vi } from "vitest";

import type {
    AdminPoseLibraryImportPreview,
    AdminPoseLibraryImportResponse,
    AdminPoseLibraryItem,
    AdminPoseLibraryPageResponse,
    AdminPoseLibrarySyncResponse,
} from "@/shared/types/pose-library";

const mocks = vi.hoisted(() => ({
    fetchList: vi.fn(),
    createItem: vi.fn(),
    updateItem: vi.fn(),
    deleteItem: vi.fn(),
    bulkItems: vi.fn(),
    previewImport: vi.fn(),
    importPack: vi.fn(),
    syncImages: vi.fn(),
}));

vi.mock("@/features/admin", async () => {
    const actual = await vi.importActual<typeof import("@/features/admin")>("@/features/admin");
    return {
        ...actual,
        fetchAdminPoseLibrary: (...args: unknown[]) => mocks.fetchList(...args),
        createAdminPoseLibraryItem: (...args: unknown[]) => mocks.createItem(...args),
        updateAdminPoseLibraryItem: (...args: unknown[]) => mocks.updateItem(...args),
        deleteAdminPoseLibraryItem: (...args: unknown[]) => mocks.deleteItem(...args),
        bulkAdminPoseLibraryItems: (...args: unknown[]) => mocks.bulkItems(...args),
        previewAdminPoseLibraryImport: (...args: unknown[]) => mocks.previewImport(...args),
        importAdminPoseLibrary: (...args: unknown[]) => mocks.importPack(...args),
        syncPoseLibraryImages: (...args: unknown[]) => mocks.syncImages(...args),
    };
});

import { useUserStore } from "@/shared/stores/use-user-store";
import AdminPoseLibraryPage from "./page";

const readyItemFixture: AdminPoseLibraryItem = {
    id: "pose-1",
    sourceKey: "ai-pose-gallery-zh",
    itemKey: "p001",
    groupKey: "g-stand-001",
    code: "S001",
    system: "全身单人・标准系",
    category: "站姿",
    name: "自然站立",
    angle: "正面",
    keywords: "站立, 棚拍",
    sortOrder: 1,
    enabled: true,
    status: "ready",
    errorMessage: "",
    width: 1024,
    height: 1536,
    mimeType: "image/png",
    sizeBytes: 120400,
    version: 3,
    syncedAt: "2026-12-28T08:00:00Z",
    createdAt: "2026-12-28T07:00:00Z",
    updatedAt: "2026-12-28T08:00:00Z",
};

const failedItemFixture: AdminPoseLibraryItem = {
    id: "pose-2",
    sourceKey: "ai-pose-gallery-zh",
    itemKey: "p002",
    groupKey: "g-sit-002",
    code: "S002",
    system: "性感魅惑系",
    category: "坐姿",
    name: "沙发倚坐",
    angle: "侧面",
    keywords: "坐姿",
    sortOrder: 2,
    enabled: false,
    status: "failed",
    errorMessage: "上游图片 404 不存在",
    width: 0,
    height: 0,
    mimeType: "",
    sizeBytes: 0,
    version: 1,
    syncedAt: null,
    createdAt: "2026-12-28T07:10:00Z",
    updatedAt: "2026-12-28T08:10:00Z",
};

const pageFixture: AdminPoseLibraryPageResponse = {
    items: [readyItemFixture, failedItemFixture],
    total: 2,
    page: 1,
    pageSize: 50,
    stats: {
        total: 20,
        ready: 14,
        pending: 4,
        failed: 2,
        enabled: 16,
    },
    sources: [
        {
            key: "ai-pose-gallery-zh",
            name: "AI 姿势参考图库",
            attribution: "anhao/ai-pose-gallery-zh",
            homepage: "https://github.com/anhao/ai-pose-gallery-zh",
            baseUrl: "https://ai-pose-gallery.anhao.app/",
        },
    ],
    systems: [
        {
            sourceKey: "ai-pose-gallery-zh",
            system: "全身单人・标准系",
            total: 15,
            ready: 12,
            pending: 3,
            failed: 0,
            enabled: 15,
        },
        {
            sourceKey: "ai-pose-gallery-zh",
            system: "性感魅惑系",
            total: 5,
            ready: 2,
            pending: 1,
            failed: 2,
            enabled: 1,
        },
    ],
};

function renderPage() {
    const queryClient = new QueryClient({
        defaultOptions: {
            queries: { retry: false },
            mutations: { retry: false },
        },
    });
    return render(
        <QueryClientProvider client={queryClient}>
            <ConfigProvider>
                <AntdApp>
                    <AdminPoseLibraryPage />
                </AntdApp>
            </ConfigProvider>
        </QueryClientProvider>,
    );
}

describe("AdminPoseLibraryPage", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        useUserStore.setState({
            user: {
                id: "admin-1",
                username: "admin",
                role: "admin",
                credits: 0,
                phoneMasked: "",
                avatarUrl: "",
                hasPassword: true,
                createdAt: "2026-12-01T00:00:00Z",
                updatedAt: "2026-12-01T00:00:00Z",
            },
            isReady: true,
        });
        mocks.fetchList.mockResolvedValue(pageFixture);
        mocks.bulkItems.mockResolvedValue({ affected: 15 });
        mocks.updateItem.mockResolvedValue({ ...readyItemFixture, enabled: false });
        mocks.createItem.mockResolvedValue({ ...readyItemFixture, id: "pose-new", name: "双手叉腰" });
        mocks.deleteItem.mockResolvedValue(true);
    });

    test("渲染 4 项统计卡片、列表条目、缩略图受控地址与失败原因", async () => {
        renderPage();

        expect(await screen.findByText("自然站立")).toBeTruthy();
        expect(screen.getByText("沙发倚坐")).toBeTruthy();

        // 4 项统计卡片标题与数值
        expect(screen.getByText("姿势图总数")).toBeTruthy();
        expect(screen.getAllByText("已同步").length).toBeGreaterThanOrEqual(1);
        expect(screen.getByText("待同步")).toBeTruthy();
        expect(screen.getAllByText("同步失败").length).toBeGreaterThanOrEqual(2);
        expect(screen.getByText("20")).toBeTruthy();
        expect(screen.getByText("14")).toBeTruthy();
        expect(screen.getByTestId("pose-sync-panel")).toBeTruthy();

        // 缩略图访问走受控同源地址并带 version 参数
        const thumb = screen.getByAltText("自然站立") as HTMLImageElement;
        expect(thumb.getAttribute("src")).toBe("/api/v1/pose-library/items/pose-1/file?variant=thumb&v=3");

        // 失败条目错误原因可见
        expect(screen.getByText("上游图片 404 不存在")).toBeTruthy();
    });

    test("展开按体系管理面板可展示成人向徽标并触发批量启停", async () => {
        renderPage();
        await screen.findByText("自然站立");

        fireEvent.click(screen.getByText("按体系管理"));

        expect(await screen.findByText("成人向")).toBeTruthy();

        // 「全身单人・标准系」已全启用，点击「全部停用」
        const disableButtons = screen.getAllByRole("button", { name: "全部停用" });
        fireEvent.click(disableButtons[0]);

        await waitFor(() => {
            expect(mocks.bulkItems).toHaveBeenCalledWith({
                action: "disable",
                sourceKey: "ai-pose-gallery-zh",
                system: "全身单人・标准系",
            });
        });
        await waitFor(() => {
            expect(mocks.fetchList).toHaveBeenCalledTimes(2);
        });

        // 「性感魅惑系」仅启用 1/5，点击未禁用的「全部启用」按钮
        const enableButtons = screen
            .getAllByRole("button", { name: "全部启用" })
            .filter((btn) => !(btn as HTMLButtonElement).disabled);
        expect(enableButtons.length).toBe(1);
        fireEvent.click(enableButtons[0]);

        await waitFor(() => {
            expect(mocks.bulkItems).toHaveBeenCalledWith({
                action: "enable",
                sourceKey: "ai-pose-gallery-zh",
                system: "性感魅惑系",
            });
        });
    });

    test("打开导入弹窗预览 JSON 体系并按勾选体系执行导入", async () => {
        const previewFixture: AdminPoseLibraryImportPreview = {
            format: "ai-pose-gallery-zh",
            source: {
                key: "ai-pose-gallery-zh",
                name: "AI 姿势参考图库",
                attribution: "",
                homepage: "",
                baseUrl: "https://ai-pose-gallery.anhao.app/",
            },
            total: 18,
            systems: [
                { name: "全身单人・标准系", count: 12, imported: true },
                { name: "性感魅惑系", count: 6, imported: false },
            ],
        };
        const importFixture: AdminPoseLibraryImportResponse = {
            source: previewFixture.source,
            format: "ai-pose-gallery-zh",
            total: 12,
            created: 10,
            updated: 2,
            skipped: 0,
            systems: [{ name: "全身单人・标准系", count: 12, imported: true }],
        };
        mocks.previewImport.mockResolvedValue(previewFixture);
        mocks.importPack.mockResolvedValue(importFixture);

        renderPage();
        await screen.findByText("自然站立");

        fireEvent.click(screen.getByRole("button", { name: /导入数据/ }));

        const dialog = await screen.findByRole("dialog");
        // 含 GitHub 一步下载指引链接
        const rawLink = within(dialog).getByRole("link", { name: "data/pose-zh.json" }) as HTMLAnchorElement;
        expect(rawLink.href).toContain("anhao/ai-pose-gallery-zh");

        const rawJsonText = JSON.stringify([
            { id: "p1", 体系: "全身单人・标准系", 分类: "站姿", 姿势名称: "自然站立" },
        ]);
        const file = new File([rawJsonText], "pose-zh.json", { type: "application/json" });
        const fileInput = within(dialog).getByTestId("pose-import-file-input") as HTMLInputElement;
        fireEvent.change(fileInput, { target: { files: [file] } });

        // 选文件后自动预览，且 data 严格以原始 JSON 字符串传给后端
        await waitFor(() => {
            expect(mocks.previewImport).toHaveBeenCalledWith({ data: rawJsonText });
        });

        // 预览结果展示：标准系默认勾选，成人向默认不勾选且带成人向徽标
        expect(await within(dialog).findByText("成人向")).toBeTruthy();
        const checkboxes = within(dialog).getAllByRole("checkbox") as HTMLInputElement[];
        expect(checkboxes[0].checked).toBe(true);
        expect(checkboxes[1].checked).toBe(false);

        // 点击底部「导入 12 条」主按钮
        fireEvent.click(within(dialog).getByRole("button", { name: /导入 12 条/ }));

        await waitFor(() => {
            expect(mocks.importPack).toHaveBeenCalledWith({
                data: rawJsonText,
                baseUrl: "https://ai-pose-gallery.anhao.app/",
                systems: ["全身单人・标准系"],
            });
        });

        await waitFor(() => {
            expect(mocks.fetchList).toHaveBeenCalledTimes(2);
        });
    });

    test("触发分批同步按每批 12 条循环调用并回显成功/失败与最近错误摘要", async () => {
        const batch1: AdminPoseLibrarySyncResponse = {
            processed: 2,
            succeeded: 1,
            failed: 1,
            failures: [{ id: "pose-3", name: "跳跃抓拍", message: "上游超时" }],
            stats: { total: 20, ready: 15, pending: 2, failed: 3, enabled: 16 },
        };
        const batch2: AdminPoseLibrarySyncResponse = {
            processed: 2,
            succeeded: 2,
            failed: 0,
            stats: { total: 20, ready: 17, pending: 0, failed: 3, enabled: 16 },
        };
        mocks.syncImages.mockResolvedValueOnce(batch1).mockResolvedValueOnce(batch2);

        renderPage();
        await screen.findByText("自然站立");

        fireEvent.click(screen.getByRole("button", { name: /同步图片/ }));

        await waitFor(() => {
            expect(mocks.syncImages).toHaveBeenCalledTimes(2);
        });
        expect(mocks.syncImages).toHaveBeenNthCalledWith(1, { limit: 12, retryFailed: false }, expect.any(AbortSignal));
        expect(mocks.syncImages).toHaveBeenNthCalledWith(2, { limit: 12, retryFailed: false }, expect.any(AbortSignal));

        const syncPanel = screen.getByTestId("pose-sync-panel");
        expect(within(syncPanel).getByText(/成功 3，失败 1 · 最近错误：跳跃抓拍：上游超时/)).toBeTruthy();
    });

    test("支持单张上传姿势图并预览本地图片", async () => {
        const createObjectUrlSpy = vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:pose-preview");
        const revokeObjectUrlSpy = vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => undefined);
        try {
            renderPage();
            await screen.findByText("自然站立");

            fireEvent.click(screen.getByRole("button", { name: /新增姿势/ }));
            const createDialog = await screen.findByRole("dialog");
            const fileInput = within(createDialog).getByTestId("pose-upload-file-input") as HTMLInputElement;
            const imageFile = new File([new Uint8Array([137, 80, 78, 71])], "pose.png", { type: "image/png" });
            fireEvent.change(fileInput, { target: { files: [imageFile] } });

            expect(await within(createDialog).findByAltText("姿势图预览")).toBeTruthy();

            fireEvent.change(within(createDialog).getByPlaceholderText("例如：自然站立"), { target: { value: "双手叉腰" } });
            fireEvent.change(within(createDialog).getByPlaceholderText("例如：站姿"), { target: { value: "商业站姿" } });
            fireEvent.click(within(createDialog).getByRole("button", { name: /上传并入库/ }));

            await waitFor(() => {
                expect(mocks.createItem).toHaveBeenCalledWith(
                    expect.objectContaining({
                        file: imageFile,
                        name: "双手叉腰",
                        system: "站点自建",
                        category: "商业站姿",
                        angle: "正面",
                    }),
                );
            });
        } finally {
            createObjectUrlSpy.mockRestore();
            revokeObjectUrlSpy.mockRestore();
        }
    });

    test("支持行内开关启停与弹窗编辑姿势元信息", async () => {
        renderPage();
        await screen.findByText("自然站立");

        // 行内开关切换停用
        const switchEl = screen.getByRole("switch", { name: "启用 自然站立" });
        fireEvent.click(switchEl);
        await waitFor(() => {
            expect(mocks.updateItem).toHaveBeenCalledWith("pose-1", { enabled: false });
        });

        // 点击行内「编辑」修改名称并保存
        const editButtons = screen.getAllByRole("button", { name: /编辑/ });
        fireEvent.click(editButtons[0]);

        const editDialog = await screen.findByRole("dialog");
        const nameInput = within(editDialog).getByPlaceholderText("例如：自然站立") as HTMLInputElement;
        expect(nameInput.value).toBe("自然站立");
        fireEvent.change(nameInput, { target: { value: "自然站立（修正）" } });
        fireEvent.click(within(editDialog).getByRole("button", { name: /保存修改/ }));

        await waitFor(() => {
            expect(mocks.updateItem).toHaveBeenCalledWith(
                "pose-1",
                expect.objectContaining({
                    name: "自然站立（修正）",
                    system: "全身单人・标准系",
                    category: "站姿",
                }),
            );
        });
    });
});
