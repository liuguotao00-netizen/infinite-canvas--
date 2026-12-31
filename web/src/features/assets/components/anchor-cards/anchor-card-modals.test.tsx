import { afterEach, describe, expect, test, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { App as AntdApp } from "antd";

import { useUserStore } from "@/shared/stores/use-user-store";
import type { CanvasProductCardData } from "@/shared/types/canvas-node";
import { CharacterCardEditorModal } from "./character-card-editor-modal";
import { ProductCardEditorModal } from "./product-card-editor-modal";

const loadAssetLibraryPageMock = vi.fn(async () => ({
    assets: [],
    kindCounts: {},
    categoryCounts: {},
    folderCounts: {},
    page: 1,
    pageSize: 18,
    total: 0,
    hasMore: false,
}));

vi.mock("@/shared/runtime-bridge", () => ({
    loadAssetLibraryPage: (...args: unknown[]) => (loadAssetLibraryPageMock as (...a: unknown[]) => unknown)(...args),
}));

vi.mock("@/shared/hooks/use-resource-access-url", () => ({
    useResourceAccessState: (_storageKey?: string, fallbackUrl?: string) => ({
        url: fallbackUrl || "https://cdn.example/thumb.png",
        missing: false,
        loading: false,
    }),
}));

function wrap(ui: React.ReactNode) {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return (
        <QueryClientProvider client={qc}>
            <AntdApp>{ui}</AntdApp>
        </QueryClientProvider>
    );
}

describe("P0-7 / P1-31 / P2-5 角色卡与商品卡编辑弹窗回归测试", () => {
    afterEach(() => {
        cleanup();
        loadAssetLibraryPageMock.mockClear();
        useUserStore.setState({ user: null });
    });

    test("P0-7 ProductCardEditorModal 在父组件因 analyzing 重渲染传入新引用同内容 value 时绝不重置草稿", () => {
        const baseValue = {
            name: "初始杯子",
            visualAnchor: "",
            verifiedSpecs: "",
            sellingPoints: [],
            avoidClaims: "",
            images: [{ id: "img-1", angle: "front" as const, storageKey: "resource:r1", previewUrl: "blob:local-preview" }],
            activeImageIds: ["img-1"],
        };
        const { rerender } = render(
            wrap(
                <ProductCardEditorModal
                    open
                    value={baseValue}
                    analyzing={false}
                    onClose={vi.fn()}
                    onSubmit={vi.fn()}
                />,
            ),
        );

        const nameInput = screen.getByDisplayValue("初始杯子") as HTMLInputElement;
        fireEvent.change(nameInput, { target: { value: "AI 识图后保温杯 450ml" } });
        expect(nameInput.value).toBe("AI 识图后保温杯 450ml");

        // 模拟父组件切换 analyzing / removingBgImageId 重渲染并构造相同内容的新 value 对象
        rerender(
            wrap(
                <ProductCardEditorModal
                    open
                    value={{ ...baseValue, images: baseValue.images.map((item) => ({ ...item })) }}
                    analyzing={true}
                    onClose={vi.fn()}
                    onSubmit={vi.fn()}
                />,
            ),
        );

        expect((screen.getByDisplayValue("AI 识图后保温杯 450ml") as HTMLInputElement).value).toBe("AI 识图后保温杯 450ml");
    });

    test("P1-31 CharacterCardEditorModal 即时保存失败时不前移 baseline 且保留未保存状态", async () => {
        const onAutoSave = vi.fn(async () => false);
        render(
            wrap(
                <CharacterCardEditorModal
                    open
                    value={{
                        name: "林夏",
                        role: "主角",
                        outfits: [{ id: "o1", label: "默认造型" }],
                        selectedOutfitId: "o1",
                    }}
                    onClose={vi.fn()}
                    onSubmit={vi.fn()}
                    onAutoSave={onAutoSave}
                />,
            ),
        );

        const nameInput = screen.getByDisplayValue("林夏") as HTMLInputElement;
        fireEvent.change(nameInput, { target: { value: "林夏·改" } });

        const saveBtn = await screen.findByRole("button", { name: "保存资料" });
        fireEvent.click(saveBtn);

        await waitFor(() => {
            expect(onAutoSave).toHaveBeenCalledTimes(1);
        });
        // 保存返回 false 后，dirty 状态必须保留（保存资料按钮仍然可见，未被误认为已同步）
        expect(screen.getByRole("button", { name: "保存资料" })).toBeTruthy();
    });

    test("P2-5 CharacterCardEditorModal 在 readOnly 模式下隐藏素材选择器且禁止拉取云端素材库", () => {
        useUserStore.setState({ user: { id: "u-guest-test" } as never });
        render(
            wrap(
                <CharacterCardEditorModal
                    open
                    readOnly
                    value={{
                        name: "分享角色",
                        outfits: [{ id: "o1", label: "默认造型" }],
                        selectedOutfitId: "o1",
                    }}
                    onClose={vi.fn()}
                    onSubmit={vi.fn()}
                />,
            ),
        );

        fireEvent.click(screen.getByRole("tab", { name: /形象/ }));
        expect(screen.queryByPlaceholderText("搜索画布或素材库图片")).toBeNull();

        fireEvent.click(screen.getByRole("tab", { name: /声音/ }));
        expect(screen.queryByPlaceholderText("搜索音色库、画布或素材库音频")).toBeNull();
        expect(loadAssetLibraryPageMock).not.toHaveBeenCalled();
    });

    test("保存至卡库统一剥离 blob:/data: 本地预览链接", async () => {
        const onSaveToLibrary = vi.fn<(card: CanvasProductCardData) => Promise<void>>(async () => undefined);
        render(
            wrap(
                <ProductCardEditorModal
                    open
                    value={{
                        name: "测试商品",
                        sellingPoints: [],
                        images: [{ id: "p1", angle: "front", storageKey: "resource:r1", previewUrl: "blob:https://local/123" }],
                        activeImageIds: ["p1"],
                    }}
                    onClose={vi.fn()}
                    onSubmit={vi.fn()}
                    onSaveToLibrary={onSaveToLibrary}
                />,
            ),
        );

        fireEvent.click(screen.getByRole("button", { name: "保存到商品卡库" }));
        await waitFor(() => {
            expect(onSaveToLibrary).toHaveBeenCalledTimes(1);
        });
        const saved = onSaveToLibrary.mock.calls[0]?.[0];
        expect(saved).toBeDefined();
        expect(saved?.images[0]?.storageKey).toBe("resource:r1");
        expect(saved?.images[0]?.previewUrl).toBeUndefined();
    });
});
