import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { App } from "antd";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
    useResourceAccessUrl: vi.fn(),
    resolveImageUrl: vi.fn(),
    loadCanvasProjectForEditing: vi.fn(),
    exportCanvasProjects: vi.fn(),
    messageError: vi.fn(),
}));

vi.mock("@/shared/hooks/use-resource-access-url", () => ({
    useResourceAccessUrl: (storageKey?: string | null, fallback = "", options?: unknown) =>
        mocks.useResourceAccessUrl(storageKey, fallback, options),
}));
vi.mock("@/shared/media/image-storage", () => ({
    resolveImageUrl: (...args: unknown[]) => mocks.resolveImageUrl(...args),
}));
vi.mock("@/shared/runtime-bridge", () => ({
    loadCanvasProjectForEditing: (...args: unknown[]) => mocks.loadCanvasProjectForEditing(...args),
    saveRemoteUserDataNow: vi.fn(),
}));
vi.mock("../utils/canvas-export", () => ({
    exportCanvasProjects: (...args: unknown[]) => mocks.exportCanvasProjects(...args),
}));

import type { CanvasLibrarySummary } from "@/shared/api/user-data";
import { CanvasNodeType } from "@/shared/types/canvas";
import { CanvasProjectCard } from "./canvas-project-card";

function makeSummary(overrides: Partial<CanvasLibrarySummary> = {}): CanvasLibrarySummary {
    return {
        id: "canvas-1",
        title: "测试画布",
        revision: 1,
        createdAt: "2026-12-28T00:00:00Z",
        updatedAt: "2026-12-28T01:00:00Z",
        nodeCount: 3,
        previewNodes: [],
        ...overrides,
    };
}

function renderCard(project: CanvasLibrarySummary) {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={queryClient}>
            <MemoryRouter>
                <App>
                    <CanvasProjectCard project={project} remote />
                </App>
            </MemoryRouter>
        </QueryClientProvider>,
    );
}

beforeEach(() => {
    mocks.useResourceAccessUrl.mockReset().mockImplementation((storageKey?: string | null, fallback = "") => {
        if (storageKey && storageKey.startsWith("resource:")) {
            return `https://signed.example/${storageKey.slice("resource:".length)}`;
        }
        return fallback;
    });
    mocks.resolveImageUrl.mockReset().mockResolvedValue("");
    mocks.loadCanvasProjectForEditing.mockReset();
    mocks.exportCanvasProjects.mockReset();
    mocks.messageError.mockReset();
});

describe("CanvasProjectCard", () => {
    it("0 张封面渲染柔和点阵空态占位", () => {
        const { container } = renderCard(makeSummary({ previewNodes: [] }));
        expect(container.querySelector('[data-canvas-card-cover="empty"]')).not.toBeNull();
        expect(container.querySelectorAll("img")).toHaveLength(0);
    });

    it("1 张封面通过 useResourceAccessUrl 解析并单图铺满（lazy）", () => {
        const { container } = renderCard(
            makeSummary({
                previewNodes: [
                    {
                        id: "img-1",
                        type: CanvasNodeType.Image,
                        title: "首图",
                        position: { x: 0, y: 0 },
                        width: 420,
                        height: 236,
                        metadata: { storageKey: "resource:res-single" },
                    },
                ],
            }),
        );
        expect(container.querySelector('[data-canvas-card-cover="single"]')).not.toBeNull();
        const img = container.querySelector("img");
        expect(img).not.toBeNull();
        expect(img?.getAttribute("src")).toBe("https://signed.example/res-single");
        expect(img?.getAttribute("loading")).toBe("lazy");
    });

    it("2~4 张封面渲染自适应拼贴网格", () => {
        const { container } = renderCard(
            makeSummary({
                previewNodes: [
                    { id: "n1", type: CanvasNodeType.Image, title: "图1", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { storageKey: "resource:r1" } },
                    { id: "n2", type: CanvasNodeType.Panorama, title: "图2", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { previewContent: "https://cdn.example/p2.jpg" } },
                    { id: "n3", type: CanvasNodeType.Image, title: "图3", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { content: "/api/resources/r3/file" } },
                    { id: "n4", type: CanvasNodeType.Image, title: "图4", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { storageKey: "resource:r4" } },
                ],
            }),
        );
        const collage = container.querySelector('[data-canvas-card-cover="collage"]');
        expect(collage).not.toBeNull();
        expect(collage?.getAttribute("data-cover-count")).toBe("4");
        const imgs = Array.from(container.querySelectorAll("img"));
        expect(imgs).toHaveLength(4);
        expect(imgs.map((img) => img.getAttribute("src"))).toEqual([
            "https://signed.example/r1",
            "https://cdn.example/p2.jpg",
            "https://signed.example/r3",
            "https://signed.example/r4",
        ]);
    });

    it("导出失败时不再静默吞错，显式弹出错误提示", async () => {
        mocks.loadCanvasProjectForEditing.mockResolvedValueOnce({ id: "canvas-1", title: "测试画布" });
        mocks.exportCanvasProjects.mockRejectedValueOnce(new Error("资源 resource:r1 拉取失败"));

        renderCard(makeSummary());
        fireEvent.click(screen.getByRole("button", { name: "导出" }));

        await waitFor(() => {
            expect(screen.getByText(/导出画布失败：资源 resource:r1 拉取失败/)).toBeInTheDocument();
        });
    });

    it("底部黑色渐变悬浮层包含标题、节点数、更新时间与操作按钮，重命名态常驻可见", () => {
        const { container } = renderCard(makeSummary({ title: "星海分镜", nodeCount: 12 }));
        const overlay = container.querySelector("[data-canvas-card-bottom-overlay]");
        const hoverMeta = container.querySelector("[data-canvas-card-hover-meta]");
        expect(overlay).not.toBeNull();
        expect(hoverMeta).not.toBeNull();
        expect(hoverMeta?.className).toContain("opacity-0");
        expect(hoverMeta?.className).toContain("group-hover:opacity-100");
        expect(screen.getByText("星海分镜")).toBeInTheDocument();
        expect(screen.getByText("12 个节点")).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "复制画布" })).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "导出" })).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "重命名" })).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "删除" })).toBeInTheDocument();

        fireEvent.click(screen.getByRole("button", { name: "重命名" }));
        expect(screen.getByLabelText("编辑画布名称")).toBeInTheDocument();
        expect(container.querySelector("[data-canvas-card-hover-meta]")?.className).toContain("opacity-100");
    });
});
