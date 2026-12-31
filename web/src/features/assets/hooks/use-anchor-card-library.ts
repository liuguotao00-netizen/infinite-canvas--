/**
 * 资产库页锚点卡（角色卡 / 商品卡）与个人音色库编排 Hook：
 * 集中管理查询缓存、创建/编辑弹窗态、媒体云端上传、乐观锁保存、删除确认、一键去背与 AI 识图填卡，
 * 避免 `assets-library-page.tsx` 膨胀。
 */
import { useEffect, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { App } from "antd";

import {
    analyzeProductCardImages,
    createCharacterCard,
    createProductCard,
    deleteCharacterCard,
    deleteProductCard,
    listCharacterCards,
    listProductCards,
    updateCharacterCard,
    updateProductCard,
    type CharacterCardRecord,
    type ProductCardRecord,
} from "@/shared/api/anchor-cards";
import { ApiError } from "@/shared/api/client";
import { listUserVoices } from "@/shared/api/user-voices";
import {
    createDefaultCharacterCardData,
    createDefaultProductCardData,
    sanitizeCharacterCardForPersist,
    sanitizeProductCardForPersist,
} from "@/shared/lib/anchor-cards";
import { uploadAssetMediaFile } from "@/shared/media/file-storage";
import { uploadImage } from "@/shared/media/image-storage";
import { useEffectiveConfig } from "@/shared/stores/use-config-store";
import type {
    CanvasCharacterCardData,
    CanvasProductCardData,
    CanvasProductImage,
} from "@/shared/types/canvas-node";
import { runImageBackgroundRemovalTask } from "../services/background-removal";

type CharacterModalState =
    | { mode: "create"; value: CanvasCharacterCardData }
    | { mode: "edit"; card: CharacterCardRecord }
    | null;

type ProductModalState =
    | { mode: "create"; value: CanvasProductCardData }
    | { mode: "edit"; card: ProductCardRecord }
    | null;

export const EMPTY_CHARACTER_CARD = createDefaultCharacterCardData();
export const EMPTY_PRODUCT_CARD = createDefaultProductCardData();

export function useAnchorCardLibrary(params: {
    token: string | null;
    loadVoices: boolean;
}) {
    const { token, loadVoices } = params;
    const { message, modal } = App.useApp();
    const effectiveConfig = useEffectiveConfig();
    const queryClient = useQueryClient();

    const [characterModal, setCharacterModal] = useState<CharacterModalState>(null);
    const [productModal, setProductModal] = useState<ProductModalState>(null);
    const [savingCard, setSavingCard] = useState(false);
    const [analyzingProduct, setAnalyzingProduct] = useState(false);
    const [removingBgImageId, setRemovingBgImageId] = useState<string | null>(null);
    const removeBgAbortRef = useRef<AbortController | null>(null);
    const analyzeAbortRef = useRef<AbortController | null>(null);

    // 卸载时自动取消在途一键去背与 AI 识图请求，杜绝卸载后竞态回写。
    useEffect(() => {
        return () => {
            removeBgAbortRef.current?.abort();
            analyzeAbortRef.current?.abort();
        };
    }, []);

    const characterCardsQuery = useQuery({
        queryKey: ["anchor-cards", "characters", token],
        queryFn: ({ signal }) => listCharacterCards({ limit: 200 }, signal),
        enabled: Boolean(token),
    });
    const productCardsQuery = useQuery({
        queryKey: ["anchor-cards", "products", token],
        queryFn: ({ signal }) => listProductCards({ limit: 200 }, signal),
        enabled: Boolean(token),
    });
    const voicesQuery = useQuery({
        queryKey: ["user-voices", token],
        queryFn: () => listUserVoices(),
        enabled: Boolean(token) && (loadVoices || Boolean(characterModal)),
    });

    const invalidateAnchorCards = (kind: "characters" | "products") =>
        void queryClient.invalidateQueries({ queryKey: ["anchor-cards", kind, token] });

    const uploadAnchorMedia = async (file: File, kind: "image" | "audio") => {
        const uploaded =
            kind === "image"
                ? await uploadImage(file)
                : await uploadAssetMediaFile(file, "character-voice");
        if (uploaded.pendingRemoteUpload || !uploaded.storageKey.startsWith("resource:")) {
            throw new Error(uploaded.remoteUploadError || "媒体上传云端失败，请确认已开启服务端存储");
        }
        return { storageKey: uploaded.storageKey, previewUrl: uploaded.url };
    };

    const runSaveAnchorCard = async (
        kind: "characters" | "products",
        task: () => Promise<string>,
        close: () => void,
    ) => {
        setSavingCard(true);
        try {
            message.success(await task());
            close();
            invalidateAnchorCards(kind);
        } catch (error) {
            if (error instanceof ApiError && error.status === 409) invalidateAnchorCards(kind);
            message.error(error instanceof Error ? error.message : "保存卡片失败");
        } finally {
            setSavingCard(false);
        }
    };

    const handleAutoSaveCharacterCard = async (next: CanvasCharacterCardData): Promise<boolean> => {
        if (!characterModal || characterModal.mode !== "edit") return false;
        const def = sanitizeCharacterCardForPersist(next);
        const base = { name: def.name, role: def.role, definition: def };
        setSavingCard(true);
        try {
            const updated = await updateCharacterCard(characterModal.card.id, {
                ...base,
                expectedRevision: characterModal.card.revision,
            });
            setCharacterModal({ mode: "edit", card: updated });
            invalidateAnchorCards("characters");
            return true;
        } catch (error) {
            if (error instanceof ApiError && error.status === 409) invalidateAnchorCards("characters");
            message.error(error instanceof Error ? error.message : "保存角色卡失败");
            return false;
        } finally {
            setSavingCard(false);
        }
    };

    const handleSaveCharacterCard = (next: CanvasCharacterCardData) => {
        if (!characterModal) return;
        const def = sanitizeCharacterCardForPersist(next);
        const base = { name: def.name, role: def.role, definition: def };
        return runSaveAnchorCard(
            "characters",
            async () => {
                if (characterModal.mode === "create") {
                    await createCharacterCard(base);
                    return "角色卡已创建";
                }
                await updateCharacterCard(characterModal.card.id, {
                    ...base,
                    expectedRevision: characterModal.card.revision,
                });
                return "角色卡已更新";
            },
            () => setCharacterModal(null),
        );
    };

    const handleSaveProductCard = (next: CanvasProductCardData) => {
        if (!productModal) return;
        const def = sanitizeProductCardForPersist(next);
        const base = { name: def.name, definition: def };
        return runSaveAnchorCard(
            "products",
            async () => {
                if (productModal.mode === "create") {
                    await createProductCard(base);
                    return "商品卡已创建";
                }
                await updateProductCard(productModal.card.id, {
                    ...base,
                    expectedRevision: productModal.card.revision,
                });
                return "商品卡已更新";
            },
            () => setProductModal(null),
        );
    };

    const confirmDeleteAnchorCard = (kind: "characters" | "products", id: string, name: string) => {
        const label = kind === "characters" ? "角色卡" : "商品卡";
        modal.confirm({
            title: `删除${label}`,
            content: `确定从卡库删除${label}「${name}」吗？画布中已锁定的副本不会丢失，但将无法再同步卡库。`,
            okText: "删除",
            okButtonProps: { danger: true },
            cancelText: "取消",
            onOk: async () => {
                await (kind === "characters" ? deleteCharacterCard(id) : deleteProductCard(id));
                message.success(`${label}已删除`);
                invalidateAnchorCards(kind);
            },
        });
    };

    const handleRemoveProductImageBackground = async (
        img: CanvasProductImage,
        current: CanvasProductCardData,
    ): Promise<CanvasProductImage | null> => {
        removeBgAbortRef.current?.abort();
        const controller = new AbortController();
        removeBgAbortRef.current = controller;
        setRemovingBgImageId(img.id);
        try {
            const res = await runImageBackgroundRemovalTask({
                config: effectiveConfig,
                imageId: img.id,
                imageName: `${(current.name || "product").trim() || "product"}-${img.angle}.png`,
                storageKey: img.storageKey,
                previewUrl: img.previewUrl,
                source: "image-workbench",
                signal: controller.signal,
            });
            if (controller.signal.aborted) return null;
            if (res.stopped) {
                message.info("去背景任务已停止");
                return null;
            }
            message.success("已生成透明主体图并写入槽位");
            return {
                id: `cutout-${Date.now().toString(36)}`,
                angle: "cutout",
                label: "透明主体",
                ...(res.storageKey ? { storageKey: res.storageKey } : {}),
                ...(res.previewUrl ? { previewUrl: res.previewUrl } : {}),
            };
        } catch (error) {
            if (controller.signal.aborted || (error instanceof DOMException && error.name === "AbortError")) {
                return null;
            }
            message.error(error instanceof Error ? error.message : "商品图一键去背失败");
            return null;
        } finally {
            if (removeBgAbortRef.current === controller) {
                removeBgAbortRef.current = null;
                setRemovingBgImageId(null);
            }
        }
    };

    const handleAnalyzeProductImages = async (
        imageStorageKeys: string[],
        current: CanvasProductCardData,
    ) => {
        analyzeAbortRef.current?.abort();
        const controller = new AbortController();
        analyzeAbortRef.current = controller;
        setAnalyzingProduct(true);
        try {
            const result = await analyzeProductCardImages(
                {
                    imageStorageKeys,
                    productHint: current.name,
                },
                controller.signal,
            );
            if (controller.signal.aborted) return null;
            return result;
        } catch (error) {
            if (controller.signal.aborted || (error instanceof DOMException && error.name === "AbortError")) {
                return null;
            }
            throw error;
        } finally {
            if (analyzeAbortRef.current === controller) {
                analyzeAbortRef.current = null;
                setAnalyzingProduct(false);
            }
        }
    };

    return {
        characterCards: characterCardsQuery.data?.items || [],
        productCards: productCardsQuery.data?.items || [],
        voices: voicesQuery.data || [],
        charactersLoading: characterCardsQuery.isLoading,
        productsLoading: productCardsQuery.isLoading,
        characterModal,
        setCharacterModal,
        productModal,
        setProductModal,
        savingCard,
        analyzingProduct,
        removingBgImageId,
        uploadAnchorMedia,
        handleAutoSaveCharacterCard,
        handleSaveCharacterCard,
        handleSaveProductCard,
        confirmDeleteAnchorCard,
        handleRemoveProductImageBackground,
        handleAnalyzeProductImages,
    };
}
