// @vitest-environment jsdom
import { act, renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";

import { defaultConfig } from "@/shared/lib/model-config-pure";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas-node";
import { currentCanvasChangeOrigin } from "@/features/canvas/services/canvas-change-context";
import { useCanvasAnchorCardActions } from "./use-canvas-anchor-card-actions";

const apiMocks = vi.hoisted(() => ({
    listCharacterCards: vi.fn(),
    listProductCards: vi.fn(),
    createCharacterCard: vi.fn(),
    updateCharacterCard: vi.fn(),
    getCharacterCard: vi.fn(),
    createProductCard: vi.fn(),
    updateProductCard: vi.fn(),
    getProductCard: vi.fn(),
    analyzeProductCardImages: vi.fn(),
}));

vi.mock("@/shared/api/anchor-cards", () => apiMocks);
vi.mock("@/shared/api/user-voices", () => ({
    listUserVoices: vi.fn().mockResolvedValue([]),
}));
vi.mock("@/features/assets", () => ({
    runImageBackgroundRemovalTask: vi.fn(),
}));

function makeProductNode(): CanvasNodeData {
    return {
        id: "prod-node-1",
        type: CanvasNodeType.Product,
        title: "测试商品",
        position: { x: 0, y: 0 },
        width: 280,
        height: 360,
        metadata: {
            sourceCardId: "card-p1",
            sourceCardRevision: 2,
            productCard: {
                name: "测试商品",
                sellingPoints: ["卖点A"],
                activeImageIds: ["img-1"],
                images: [
                    {
                        id: "img-1",
                        angle: "front",
                        storageKey: "resource:img-1",
                        previewUrl: "blob:https://local/temp-preview",
                    },
                ],
            },
        },
    };
}

describe("useCanvasAnchorCardActions：单向编辑、存库清洗、409 冲突选择与 asset-repair origin", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        apiMocks.listCharacterCards.mockResolvedValue({ items: [] });
        apiMocks.listProductCards.mockResolvedValue({ items: [] });
    });

    function createHook(
        initialNodes: CanvasNodeData[],
        overrides: { resolveRevisionConflict?: (input: { kind: "character" | "product"; name: string }) => Promise<"overwrite" | "pull" | "cancel"> } = {},
    ) {
        let nodes = initialNodes;
        const nodesRef = { current: nodes };
        const observedOrigins: string[] = [];
        const setNodes = vi.fn((updater: CanvasNodeData[] | ((prev: CanvasNodeData[]) => CanvasNodeData[])) => {
            observedOrigins.push(currentCanvasChangeOrigin().kind);
            nodes = typeof updater === "function" ? updater(nodes) : updater;
            nodesRef.current = nodes;
        });
        const message = {
            success: vi.fn(),
            error: vi.fn(),
            warning: vi.fn(),
            info: vi.fn(),
            loading: vi.fn(),
            open: vi.fn(),
            destroy: vi.fn(),
        };
        const hook = renderHook(() =>
            useCanvasAnchorCardActions({
                message: message as never,
                effectiveConfig: defaultConfig,
                nodes,
                nodesRef,
                setNodes,
                commitProjectPatch: vi.fn(),
                setSelectedNodeIds: vi.fn(),
                setSelectedConnectionId: vi.fn(),
                setHoveredNodeId: vi.fn(),
                setToolbarNodeId: vi.fn(),
                setAnchorCardEditorNodeId: vi.fn(),
                setAnchorCardLibraryOpen: vi.fn(),
                setAnchorCardLibraryTab: vi.fn(),
                projectId: "proj-1",
                getCanvasCenter: () => ({ x: 0, y: 0 }),
                resolveRevisionConflict: overrides.resolveRevisionConflict,
            }),
        );
        return { hook, message, setNodes, getNodes: () => nodes, observedOrigins };
    }

    test("卡库拉取上限对齐 200；存入卡库剥离 blob:/data: 预览链接且回写 revision 走 asset-repair origin", async () => {
        const node = makeProductNode();
        apiMocks.updateProductCard.mockResolvedValue({
            id: "card-p1",
            name: "测试商品",
            revision: 3,
            definition: node.metadata!.productCard,
        });
        const { hook, observedOrigins, getNodes } = createHook([node]);

        await act(async () => {
            await hook.result.current.refreshAnchorCardLibrary();
        });
        expect(apiMocks.listCharacterCards).toHaveBeenCalledWith({ limit: 200 }, undefined);
        expect(apiMocks.listProductCards).toHaveBeenCalledWith({ limit: 200 }, undefined);

        await act(async () => {
            await hook.result.current.saveNodeAnchorCardToLibrary(node);
        });
        const sentPayload = apiMocks.updateProductCard.mock.calls[0]?.[1];
        expect(sentPayload.definition.images[0].previewUrl).toBeUndefined();
        expect(sentPayload.definition.images[0].storageKey).toBe("resource:img-1");
        expect(observedOrigins).toContain("asset-repair");
        expect(getNodes()[0]?.metadata?.sourceCardRevision).toBe(3);
    });

    test("遇 409 版本冲突时弹出二选一：选择覆盖时拉取最新 revision 后覆盖更新卡库", async () => {
        const node = makeProductNode();
        const conflictError = Object.assign(new Error("版本冲突"), { status: 409, reason: "conflict" });
        apiMocks.updateProductCard
            .mockRejectedValueOnce(conflictError)
            .mockResolvedValueOnce({
                id: "card-p1",
                name: "测试商品",
                revision: 6,
                definition: node.metadata!.productCard,
            });
        apiMocks.getProductCard.mockResolvedValue({
            id: "card-p1",
            name: "远端商品",
            revision: 5,
            definition: { name: "远端商品", sellingPoints: [], activeImageIds: [], images: [] },
        });
        const resolveRevisionConflict = vi.fn().mockResolvedValue("overwrite");
        const { hook, getNodes } = createHook([node], { resolveRevisionConflict });

        await act(async () => {
            await hook.result.current.saveNodeAnchorCardToLibrary(node);
        });
        expect(resolveRevisionConflict).toHaveBeenCalledWith({ kind: "product", name: "测试商品" });
        expect(apiMocks.updateProductCard).toHaveBeenNthCalledWith(
            2,
            "card-p1",
            expect.objectContaining({ expectedRevision: 5 }),
            undefined,
        );
        expect(getNodes()[0]?.metadata?.sourceCardRevision).toBe(6);
    });

    test("遇 409 版本冲突时选择拉取最新则从卡库同步回画布", async () => {
        const node = makeProductNode();
        const conflictError = Object.assign(new Error("版本冲突"), { status: 409, reason: "conflict" });
        apiMocks.updateProductCard.mockRejectedValueOnce(conflictError);
        apiMocks.getProductCard.mockResolvedValue({
            id: "card-p1",
            name: "卡库最新商品名",
            revision: 9,
            definition: {
                name: "卡库最新商品名",
                sellingPoints: ["最新卖点"],
                activeImageIds: [],
                images: [],
            },
        });
        const resolveRevisionConflict = vi.fn().mockResolvedValue("pull");
        const { hook, getNodes } = createHook([node], { resolveRevisionConflict });

        await act(async () => {
            await hook.result.current.saveNodeAnchorCardToLibrary(node);
        });
        expect(resolveRevisionConflict).toHaveBeenCalledTimes(1);
        expect(getNodes()[0]?.title).toBe("卡库最新商品名");
        expect(getNodes()[0]?.metadata?.sourceCardRevision).toBe(9);
    });
});
