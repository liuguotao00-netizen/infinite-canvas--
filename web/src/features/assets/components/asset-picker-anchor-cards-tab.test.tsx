import { afterEach, describe, expect, test, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import { useUserStore } from "@/shared/stores/use-user-store";
import { AnchorCardsPickerTab } from "./asset-picker-anchor-cards-tab";

const listCharacterCardsMock = vi.fn();
const listProductCardsMock = vi.fn();

vi.mock("@/shared/api/anchor-cards", () => ({
    listCharacterCards: (...args: unknown[]) => listCharacterCardsMock(...args),
    listProductCards: (...args: unknown[]) => listProductCardsMock(...args),
}));

vi.mock("@/shared/hooks/use-resource-access-url", () => ({
    useResourceAccessState: (_storageKey?: string, fallbackUrl?: string) => ({
        url: fallbackUrl || "https://cdn.example/card.png",
        missing: false,
        loading: false,
    }),
}));

function wrap(ui: React.ReactNode) {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return <QueryClientProvider client={qc}>{ui}</QueryClientProvider>;
}

describe("P2-4 AnchorCardsPickerTab 选图弹窗角色卡/商品卡 Tab", () => {
    afterEach(() => {
        cleanup();
        listCharacterCardsMock.mockReset();
        listProductCardsMock.mockReset();
        useUserStore.setState({ user: null });
    });

    test("角色卡 Tab 展开造型定妆照并触发 onInsert", async () => {
        useUserStore.setState({ user: { id: "u-1" } as never });
        listCharacterCardsMock.mockResolvedValue({
            items: [
                {
                    id: "c-1",
                    userId: "u-1",
                    name: "林夏",
                    role: "女主",
                    coverResourceKey: "resource:r-char-1",
                    selectedOutfitId: "o-1",
                    voiceId: "",
                    revision: 1,
                    createdAt: "",
                    updatedAt: "",
                    definition: {
                        name: "林夏",
                        selectedOutfitId: "o-1",
                        outfits: [
                            { id: "o-1", label: "校服造型", storageKey: "resource:r-char-1" },
                            { id: "o-2", label: "风衣造型", storageKey: "resource:r-char-2" },
                        ],
                    },
                },
            ],
            total: 1,
        });

        const onInsert = vi.fn();
        render(wrap(<AnchorCardsPickerTab kind="characters" onInsert={onInsert} />));

        const tile = await screen.findByTitle("林夏 · 校服造型");
        fireEvent.click(tile);
        expect(onInsert).toHaveBeenCalledWith(
            expect.objectContaining({
                kind: "image",
                storageKey: "resource:r-char-1",
                title: "林夏 · 校服造型",
                source: "asset",
            }),
        );
    });

    test("商品卡 Tab 展开实拍图与透明主体并触发 onInsert", async () => {
        useUserStore.setState({ user: { id: "u-1" } as never });
        listProductCardsMock.mockResolvedValue({
            items: [
                {
                    id: "p-1",
                    userId: "u-1",
                    name: "极简保温杯",
                    coverResourceKey: "resource:r-cutout",
                    revision: 1,
                    createdAt: "",
                    updatedAt: "",
                    definition: {
                        name: "极简保温杯",
                        sellingPoints: [],
                        activeImageIds: ["cut-1"],
                        images: [
                            { id: "cut-1", angle: "cutout", label: "透明主体", storageKey: "resource:r-cutout" },
                            { id: "img-1", angle: "front", storageKey: "resource:r-front" },
                        ],
                    },
                },
            ],
            total: 1,
        });

        const onInsert = vi.fn();
        render(wrap(<AnchorCardsPickerTab kind="products" onInsert={onInsert} />));

        const cutoutTile = await screen.findByTitle("极简保温杯 · 透明主体 · 透明主体");
        fireEvent.click(cutoutTile);
        expect(onInsert).toHaveBeenCalledWith(
            expect.objectContaining({
                kind: "image",
                storageKey: "resource:r-cutout",
                source: "asset",
            }),
        );
    });
});
