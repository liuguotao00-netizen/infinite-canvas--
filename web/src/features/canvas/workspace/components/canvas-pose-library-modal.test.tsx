// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { App } from "antd";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { useThemeStore } from "@/shared/stores/use-theme-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import type { PoseLibraryCatalogPage, PoseLibraryCopyResponse } from "@/shared/types/pose-library";

const fetchPoseLibraryCatalogMock = vi.fn();
const copyPoseLibraryItemsMock = vi.fn();

vi.mock("@/shared/api/pose-library", () => ({
    POSE_LIBRARY_MAX_USE: 6,
    fetchPoseLibraryCatalog: (...args: unknown[]) => fetchPoseLibraryCatalogMock(...args),
    copyPoseLibraryItems: (...args: unknown[]) => copyPoseLibraryItemsMock(...args),
    poseLibraryFileUrl: (id: string, variant = "thumb") => `/api/v1/pose-library/items/${id}/file?variant=${variant}`,
}));

import { CanvasPoseLibraryModal } from "./canvas-pose-library-modal";

const SAMPLE_CATALOG: PoseLibraryCatalogPage = {
    total: 2,
    page: 1,
    pageSize: 24,
    facets: {
        systems: [{ name: "基础人像", count: 2 }],
        categories: [{ name: "站姿", count: 2 }],
        angles: [
            { name: "正面", count: 2 },
            { name: "侧面", count: 1 },
        ],
    },
    poses: [
        {
            key: "pose-1",
            code: "P-01",
            name: "自然站立",
            system: "基础人像",
            category: "站姿",
            items: [
                { id: "item-1-front", angle: "正面", width: 800, height: 1200, version: 1 },
                { id: "item-1-side", angle: "侧面", width: 800, height: 1200, version: 1 },
            ],
        },
        {
            key: "pose-2",
            code: "P-02",
            name: "回眸凝视",
            system: "基础人像",
            category: "站姿",
            items: [{ id: "item-2-front", angle: "正面", width: 800, height: 1200, version: 1 }],
        },
    ],
};

function renderWithProviders(ui: React.ReactNode) {
    const queryClient = new QueryClient({
        defaultOptions: {
            queries: { retry: false },
        },
    });
    return render(
        <QueryClientProvider client={queryClient}>
            <App>{ui}</App>
        </QueryClientProvider>,
    );
}

describe("CanvasPoseLibraryModal", () => {
    beforeEach(() => {
        fetchPoseLibraryCatalogMock.mockReset();
        copyPoseLibraryItemsMock.mockReset();
        useThemeStore.setState({ theme: "dark" });
        useUserStore.setState({ user: { id: "u-1", username: "tester", role: "user" } as never });
    });

    afterEach(cleanup);

    test("支持视角切换、多选后调用 copyPoseLibraryItems 复制个人资源并批量插入画布", async () => {
        fetchPoseLibraryCatalogMock.mockResolvedValue(SAMPLE_CATALOG);
        const copyResponse: PoseLibraryCopyResponse = {
            items: [
                {
                    itemId: "item-1-side",
                    name: "自然站立",
                    angle: "侧面",
                    resource: {
                        id: "res-1",
                        storageKey: "resource:res-1",
                        url: "/api/resources/res-1/file",
                        width: 800,
                        height: 1200,
                        size: 12345,
                        mimeType: "image/png",
                    },
                },
            ],
        };
        copyPoseLibraryItemsMock.mockResolvedValue(copyResponse);
        const onInsert = vi.fn().mockResolvedValue(undefined);
        const onClose = vi.fn();

        renderWithProviders(<CanvasPoseLibraryModal open={true} onClose={onClose} onInsert={onInsert} />);

        expect(await screen.findByText("自然站立")).toBeInTheDocument();
        expect(screen.getByText("基础人像")).toBeInTheDocument();

        // 在卡片内切换到「侧面」视角后选择
        const angleButtons = screen.getAllByRole("button", { name: "侧面" });
        fireEvent.click(angleButtons[angleButtons.length - 1]!);
        fireEvent.click(screen.getByRole("button", { name: "选择 自然站立 侧面" }));

        const insertBtn = screen.getByRole("button", { name: "插入画布（1）" });
        expect(insertBtn).not.toBeDisabled();
        fireEvent.click(insertBtn);

        await waitFor(() => {
            expect(copyPoseLibraryItemsMock).toHaveBeenCalledWith(["item-1-side"]);
            expect(onInsert).toHaveBeenCalledWith([
                expect.objectContaining({
                    kind: "image",
                    storageKey: "resource:res-1",
                    title: "姿势参考·自然站立·侧面",
                    width: 800,
                    height: 1200,
                }),
            ]);
            expect(onClose).toHaveBeenCalledTimes(1);
        });
    });

    test("空库时管理员展示前往 /admin/pose-library 导入管理按钮", async () => {
        useUserStore.setState({ user: { id: "admin-1", username: "admin", role: "admin" } as never });
        fetchPoseLibraryCatalogMock.mockResolvedValue({
            total: 0,
            page: 1,
            pageSize: 24,
            facets: { systems: [], categories: [], angles: [] },
            poses: [],
        } satisfies PoseLibraryCatalogPage);

        renderWithProviders(<CanvasPoseLibraryModal open={true} onClose={vi.fn()} onInsert={vi.fn()} />);

        expect(await screen.findByText("姿势参考库还没有内容")).toBeInTheDocument();
        const manageLink = screen.getByRole("link", { name: "前往后台导入管理" });
        expect(manageLink).toHaveAttribute("href", "/admin/pose-library");
    });
});
