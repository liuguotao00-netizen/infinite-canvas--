import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Modal } from "antd";
import { nanoid } from "nanoid";

import {
    analyzeProductCardImages, createCharacterCard, createProductCard, getCharacterCard, getProductCard,
    listCharacterCards, listProductCards, updateCharacterCard, updateProductCard,
    type AnalyzeProductCardResult, type CharacterCardRecord, type ProductCardRecord,
} from "@/shared/api/anchor-cards";
import { resolveResourceUrl } from "@/shared/api/resources";
import { listUserVoices, type UserVoiceItem } from "@/shared/api/user-voices";
import { isAbortError } from "@/shared/lib/abort-error";
import {
    sanitizeCharacterCardForPersist,
    sanitizeProductCardForPersist,
} from "@/shared/lib/anchor-cards";
import { runImageBackgroundRemovalTask } from "@/features/assets";
import { selectTransparentBackgroundRemovalModel } from "@/shared/lib/model-image-capability";
import { uploadMediaFile } from "@/shared/media/file-storage";
import { uploadImage } from "@/shared/media/image-storage";
import {
    CanvasNodeType, type CanvasCharacterCardData, type CanvasNodeData, type CanvasNodeMetadata,
    type CanvasProductCardData, type CanvasProductImage, type Position,
} from "@/shared/types/canvas-node";
import { runWithCanvasChangeOrigin } from "@/features/canvas/services/canvas-change-context";
import {
    buildAnchorCardSummary, characterCardRecordToNodeMetadata, createCharacterCardFromImageNode,
    createDefaultCharacterCardData, createDefaultProductCardData, createProductCardFromImageNode,
    normalizeCharacterCardData, normalizeProductCardData, productCardRecordToNodeMetadata,
} from "../../../lib/canvas-anchor-cards";
import { createCanvasNode } from "../../utils/canvas-node-helpers";
import type { CanvasPageState } from "./use-canvas-page-state";

type AnchorCardUploadResult = { storageKey: string; previewUrl: string };

/** 409 版本冲突时的用户决策：覆盖更新卡库、拉取卡库最新，或取消暂不处理。 */
type AnchorCardConflictResolution = "overwrite" | "pull" | "cancel";

type UseCanvasAnchorCardActionsDeps = Pick<
    CanvasPageState,
    | "message" | "effectiveConfig" | "nodes" | "nodesRef" | "setNodes" | "commitProjectPatch"
    | "setSelectedNodeIds" | "setSelectedConnectionId" | "setHoveredNodeId" | "setToolbarNodeId"
    | "setAnchorCardEditorNodeId" | "setAnchorCardLibraryOpen" | "setAnchorCardLibraryTab"
> & {
    projectId?: string;
    getCanvasCenter: () => Position;
    /** 可选受控资源上传端口；未传入时默认走 uploadImage / uploadMediaFile 管线。 */
    uploadResourceFile?: (file: File, kind: "image" | "audio") => Promise<AnchorCardUploadResult>;
    /** 可选 409 冲突决策对话框端口（未传入时默认弹 Ant Design Modal 二选一）。 */
    resolveRevisionConflict?: (input: { kind: "character" | "product"; name: string }) => Promise<AnchorCardConflictResolution>;
    /** 可选会话级中止信号，关闭画布时自动中止识图与去背任务。 */
    signal?: AbortSignal;
};

const CONVERTED_CARD_OFFSET_X = 72;
/** 画布侧拉取跨画布卡库列表的统一分页上限，与后端与素材页 200 上限对齐。 */
const ANCHOR_CARD_LIBRARY_LIST_LIMIT = 200;

/** 弹出 409 版本冲突二选一对话框：允许用户明确选择「覆盖更新卡库」或「拉取卡库最新」。 */
function promptAnchorCardConflictDialog(input: {
    kind: "character" | "product";
    name: string;
}): Promise<AnchorCardConflictResolution> {
    return new Promise((resolve) => {
        let settled = false;
        const finish = (choice: AnchorCardConflictResolution) => {
            if (settled) return;
            settled = true;
            resolve(choice);
        };
        const label = input.kind === "character" ? "角色卡" : "商品卡";
        Modal.confirm({
            title: `${label}版本冲突`,
            content: `卡库中的${label}「${input.name}」已在其他画布或资产页更新。请选择以当前画布内容覆盖更新卡库，或放弃本地冲突并拉取卡库最新版本。`,
            okText: "以当前画布覆盖更新卡库",
            cancelText: "拉取卡库最新",
            closable: true,
            maskClosable: false,
            onOk: () => finish("overwrite"),
            onCancel: (closeArg) => {
                // 点击右上角 X / ESC 时 triggerCancel 为 undefined，点击「拉取卡库最新」按钮时由 cancel 按钮触发。
                const isCloseIcon =
                    Boolean(closeArg && typeof closeArg === "object" && "triggerCancel" in closeArg && (closeArg as { triggerCancel?: boolean }).triggerCancel === true);
                finish(isCloseIcon ? "cancel" : "pull");
            },
        });
    });
}

const isRevisionConflictError = (e: unknown): boolean =>
    Boolean(e && typeof e === "object" && ((e as { status?: unknown }).status === 409 || (e as { reason?: unknown }).reason === "conflict"));
const errorText = (e: unknown, fallback: string): string => (e instanceof Error && e.message.trim() ? e.message.trim() : fallback);
const upsertLibraryRecord = <T extends { id: string }>(list: T[], next: T): T[] =>
    list.some((item) => item.id === next.id) ? list.map((item) => (item.id === next.id ? next : item)) : [next, ...list];
const isAnchorCardNodeType = (t: CanvasNodeType): t is CanvasNodeType.Character | CanvasNodeType.Product =>
    t === CanvasNodeType.Character || t === CanvasNodeType.Product;

/** 唤起受控本地图片选择器：隐藏挂载至 document.body 防 Safari 提前 GC 吞回调，完成/取消后安全卸载。 */
function pickLocalImageFile(): Promise<File | null> {
    return new Promise((resolve) => {
        if (typeof document === "undefined" || !document.body) return resolve(null);
        const input = document.createElement("input");
        input.type = "file";
        input.accept = "image/*";
        input.style.display = "none";
        let settled = false;
        let focusTimer: number | null = null;
        const finish = (file: File | null) => {
            if (settled) return;
            settled = true;
            if (focusTimer !== null) {
                window.clearTimeout(focusTimer);
                focusTimer = null;
            }
            window.removeEventListener("focus", handleWindowFocus, true);
            input.remove();
            resolve(file);
        };
        const handleWindowFocus = () => {
            // 部分老版本 Safari 取消文件框时不派发 cancel 事件，窗口重获焦点后短延时兜底回收 DOM。
            if (focusTimer !== null) window.clearTimeout(focusTimer);
            focusTimer = window.setTimeout(() => {
                focusTimer = null;
                finish(input.files?.[0] ?? null);
            }, 300);
        };
        input.onchange = () => finish(input.files?.[0] ?? null);
        input.oncancel = () => finish(null);
        document.body.appendChild(input);
        window.addEventListener("focus", handleWindowFocus, true);
        input.click();
    });
}

/**
 * 画布锚点卡（角色卡 / 商品卡）L2 独立编排 Hook：
 * 统一收口建卡、图片转卡、快捷传图、跨画布卡库 CRUD/版本检测同步、受控媒体上传、VLM 识图填卡与单源去背抠图。
 */
export function useCanvasAnchorCardActions(deps: UseCanvasAnchorCardActionsDeps) {
    const {
        message, effectiveConfig, nodes, nodesRef, setNodes, commitProjectPatch, setSelectedNodeIds,
        setSelectedConnectionId, setHoveredNodeId, setToolbarNodeId, setAnchorCardEditorNodeId,
        setAnchorCardLibraryOpen, setAnchorCardLibraryTab, projectId = "", getCanvasCenter,
        uploadResourceFile, resolveRevisionConflict, signal: sessionSignal,
    } = deps;

    const [characterCards, setCharacterCards] = useState<CharacterCardRecord[]>([]);
    const [productCards, setProductCards] = useState<ProductCardRecord[]>([]);
    const [userVoices, setUserVoices] = useState<UserVoiceItem[]>([]);
    const [libraryLoading, setLibraryLoading] = useState(false);
    const [savingCard, setSavingCard] = useState(false);
    const [analyzingProduct, setAnalyzingProduct] = useState(false);
    const [removingBgImageId, setRemovingBgImageId] = useState<string | null>(null);
    const mountedRef = useRef(true);
    const savingCardRef = useRef(false);
    const analyzingRef = useRef(false);
    const removingBgRef = useRef(false);
    const analyzeAbortRef = useRef<AbortController | null>(null);
    const removeBgAbortRef = useRef<AbortController | null>(null);

    useEffect(() => {
        mountedRef.current = true;
        const abortAll = () => {
            analyzeAbortRef.current?.abort();
            removeBgAbortRef.current?.abort();
        };
        if (sessionSignal?.aborted) abortAll();
        sessionSignal?.addEventListener("abort", abortAll);
        return () => {
            mountedRef.current = false;
            sessionSignal?.removeEventListener("abort", abortAll);
            abortAll();
        };
    }, [sessionSignal]);

    /** 远端卡库最新版本映射，供节点与编辑器比对是否落后于卡库。 */
    const remoteRevisionById = useMemo(() => {
        const revisions: Record<string, number> = {};
        for (const item of characterCards) revisions[item.id] = item.revision;
        for (const item of productCards) revisions[item.id] = item.revision;
        return revisions;
    }, [characterCards, productCards]);

    const patchAnchorNode = useCallback((nodeId: string, title: string | undefined, metadataPatch: Partial<CanvasNodeMetadata>) => {
        const nextNodes = nodesRef.current.map((item) =>
            item.id === nodeId
                ? { ...item, title: title?.trim() || item.title, metadata: { ...item.metadata, ...metadataPatch } }
                : item,
        );
        nodesRef.current = nextNodes;
        setNodes(nextNodes);
    }, [nodesRef, setNodes]);

    const refreshAnchorCardLibrary = useCallback(async (options: { silent?: boolean } = {}) => {
        if (!options.silent) setLibraryLoading(true);
        try {
            const [charactersRes, productsRes, voicesRes] = await Promise.allSettled([
                listCharacterCards({ limit: ANCHOR_CARD_LIBRARY_LIST_LIMIT }, sessionSignal),
                listProductCards({ limit: ANCHOR_CARD_LIBRARY_LIST_LIMIT }, sessionSignal),
                listUserVoices(),
            ]);
            if (!mountedRef.current) return;
            if (charactersRes.status === "fulfilled") setCharacterCards(Array.isArray(charactersRes.value.items) ? charactersRes.value.items : []);
            if (productsRes.status === "fulfilled") setProductCards(Array.isArray(productsRes.value.items) ? productsRes.value.items : []);
            if (voicesRes.status === "fulfilled") setUserVoices(Array.isArray(voicesRes.value) ? voicesRes.value : []);
            if (!options.silent && charactersRes.status === "rejected" && productsRes.status === "rejected" && !isAbortError(charactersRes.reason)) {
                message.error(errorText(charactersRes.reason, "加载卡库失败"));
            }
        } finally {
            if (mountedRef.current && !options.silent) setLibraryLoading(false);
        }
    }, [message, sessionSignal]);

    // 画布中存在关联卡库的卡片时，自动静默拉取一次远端版本以点亮卡片本体「有新版」徽标。
    const hasLinkedLibraryCards = useMemo(
        () => nodes.some((item) => isAnchorCardNodeType(item.type) && Boolean(item.metadata?.sourceCardId?.trim())),
        [nodes],
    );
    const checkedProjectRevisionRef = useRef("");
    useEffect(() => {
        if (!hasLinkedLibraryCards) return;
        const checkKey = projectId || "__default__";
        if (checkedProjectRevisionRef.current === checkKey) return;
        checkedProjectRevisionRef.current = checkKey;
        void refreshAnchorCardLibrary({ silent: true });
    }, [hasLinkedLibraryCards, projectId, refreshAnchorCardLibrary]);

    const openAnchorCardEditor = useCallback((node: CanvasNodeData) => {
        if (!isAnchorCardNodeType(node.type)) return;
        setHoveredNodeId(null);
        setToolbarNodeId(null);
        setAnchorCardEditorNodeId(node.id);
        void refreshAnchorCardLibrary({ silent: true });
    }, [refreshAnchorCardLibrary, setAnchorCardEditorNodeId, setHoveredNodeId, setToolbarNodeId]);

    const openAnchorCardLibrary = useCallback((defaultKind?: "character" | "product") => {
        if (defaultKind) setAnchorCardLibraryTab(defaultKind);
        setAnchorCardLibraryOpen(true);
        void refreshAnchorCardLibrary();
    }, [refreshAnchorCardLibrary, setAnchorCardLibraryOpen, setAnchorCardLibraryTab]);

    const appendAndFocusAnchorNode = useCallback((created: CanvasNodeData, openEditor: boolean) => {
        const nextNodes = [...nodesRef.current, created];
        nodesRef.current = nextNodes;
        commitProjectPatch({ nodes: nextNodes });
        setHoveredNodeId(null);
        setToolbarNodeId(null);
        setSelectedNodeIds(new Set([created.id]));
        setSelectedConnectionId(null);
        if (openEditor) {
            setAnchorCardEditorNodeId(created.id);
            void refreshAnchorCardLibrary({ silent: true });
        }
        return created;
    }, [commitProjectPatch, nodesRef, refreshAnchorCardLibrary, setAnchorCardEditorNodeId, setHoveredNodeId, setSelectedConnectionId, setSelectedNodeIds, setToolbarNodeId]);

    const createAnchorCardNode = useCallback((type: CanvasNodeType.Character | CanvasNodeType.Product, position?: Position) => {
        const card = type === CanvasNodeType.Character ? createDefaultCharacterCardData() : createDefaultProductCardData();
        const metadata: CanvasNodeMetadata =
            type === CanvasNodeType.Character
                ? { characterCard: card as CanvasCharacterCardData, content: buildAnchorCardSummary(card), status: "idle" }
                : { productCard: card as CanvasProductCardData, content: buildAnchorCardSummary(card), status: "idle" };
        return appendAndFocusAnchorNode(createCanvasNode(type, position ?? getCanvasCenter(), metadata), true);
    }, [appendAndFocusAnchorNode, getCanvasCenter]);

    const convertImageNodeToAnchorCard = useCallback(
        (sourceNode: CanvasNodeData, targetType: CanvasNodeType.Character | CanvasNodeType.Product, audioNode?: CanvasNodeData) => {
            const live = nodesRef.current.find((item) => item.id === sourceNode.id) ?? sourceNode;
            if (!live.metadata?.storageKey?.trim() && !live.metadata?.content?.trim() && !live.metadata?.previewContent?.trim()) {
                return message.warning("请先为图片节点上传或生成图片后再转换"), null;
            }
            const converted =
                targetType === CanvasNodeType.Character
                    ? createCharacterCardFromImageNode(live, { audioNode })
                    : createProductCardFromImageNode(live);
            const base = createCanvasNode(targetType, live.position, converted.metadata);
            return appendAndFocusAnchorNode({ ...base, title: converted.title, position: { x: live.position.x + live.width + CONVERTED_CARD_OFFSET_X, y: live.position.y } }, true);
        },
        [appendAndFocusAnchorNode, message, nodesRef],
    );

    /**
     * 影策同款快速新建 / 一键打包角色卡：
     * - 支持输入角色名直接创建空白角色卡，或将当前画布已选中的「图片」/「图片 + 音频」一键打包；
     * - 同步写入跨画布角色卡库并插入画布（若卡库保存受网络/登录限制，仍安全创建画布本地角色卡）。
     */
    const quickCreateCharacterCard = useCallback(
        async (options: { name?: string; imageNode?: CanvasNodeData; audioNode?: CanvasNodeData; position?: Position }) => {
            const rawName = options.name?.trim() || options.imageNode?.title?.trim() || "未命名角色";
            const built = options.imageNode
                ? createCharacterCardFromImageNode(options.imageNode, { audioNode: options.audioNode, name: rawName })
                : (() => {
                      const card = createDefaultCharacterCardData({
                          name: rawName,
                          ...(options.audioNode?.metadata?.storageKey ? { voiceSampleResourceKey: options.audioNode.metadata.storageKey } : {}),
                          ...(options.audioNode?.metadata?.content ? { voiceSampleUrl: options.audioNode.metadata.content } : {}),
                          ...(options.audioNode?.metadata?.storageKey || options.audioNode?.metadata?.content
                              ? { voiceName: options.audioNode.title?.trim() || "绑定音色" }
                              : {}),
                      });
                      return {
                          title: rawName,
                          metadata: {
                              characterCard: card,
                              content: buildAnchorCardSummary(card),
                              status: "idle" as const,
                          },
                      };
                  })();

            // P1-26：持久化至角色卡库前统一剥离 blob:/data: 临时预览链接，杜绝后端 400 拒绝。
            const sanitizedCard = sanitizeCharacterCardForPersist(normalizeCharacterCardData(built.metadata.characterCard));
            let finalMetadata: CanvasNodeMetadata = built.metadata;
            let finalTitle = built.title;
            try {
                const saved = await createCharacterCard(
                    { name: sanitizedCard.name || rawName, role: sanitizedCard.role, definition: sanitizedCard },
                    sessionSignal,
                );
                if (mountedRef.current) {
                    setCharacterCards((prev) => upsertLibraryRecord(prev, saved));
                    finalMetadata = characterCardRecordToNodeMetadata(saved);
                    finalTitle = saved.name || finalTitle;
                }
            } catch (error) {
                if (!isAbortError(error)) {
                    // 未登录或后端瞬断时仍落画布节点，不阻断用户创作。
                }
            }
            const base = createCanvasNode(CanvasNodeType.Character, options.position ?? getCanvasCenter(), finalMetadata);
            const created = appendAndFocusAnchorNode({ ...base, title: finalTitle }, false);
            setAnchorCardLibraryOpen(false);
            message.success(options.imageNode ? `已打包并插入角色卡「${created.title}」` : `已创建角色卡「${created.title}」`);
            return created;
        },
        [appendAndFocusAnchorNode, getCanvasCenter, message, sessionSignal, setAnchorCardLibraryOpen],
    );

    const insertLibraryNode = useCallback((type: CanvasNodeType.Character | CanvasNodeType.Product, name: string, metadata: CanvasNodeMetadata, position?: Position) => {
        const base = createCanvasNode(type, position ?? getCanvasCenter(), metadata);
        const node: CanvasNodeData = { ...base, title: name.trim() || base.title };
        appendAndFocusAnchorNode(node, false);
        setAnchorCardLibraryOpen(false);
        message.success(`已插入${type === CanvasNodeType.Character ? "角色卡" : "商品卡"}「${node.title}」`);
        return node;
    }, [appendAndFocusAnchorNode, getCanvasCenter, message, setAnchorCardLibraryOpen]);

    const insertCharacterCardFromLibrary = useCallback(
        (record: CharacterCardRecord, position?: Position) => insertLibraryNode(CanvasNodeType.Character, record.name, characterCardRecordToNodeMetadata(record), position),
        [insertLibraryNode],
    );
    const insertProductCardFromLibrary = useCallback(
        (record: ProductCardRecord, position?: Position) => insertLibraryNode(CanvasNodeType.Product, record.name, productCardRecordToNodeMetadata(record), position),
        [insertLibraryNode],
    );

    /** 画布单向编辑协议：点击「保存应用」仅纯净更新当前画布节点快照（单步 Undo，绝不隐式跨库双写）。 */
    const saveAnchorCardNodeData = useCallback((nodeId: string, nextData: CanvasCharacterCardData | CanvasProductCardData) => {
        const current = nodesRef.current.find((item) => item.id === nodeId);
        if (!current || !isAnchorCardNodeType(current.type)) return;
        if (current.type === CanvasNodeType.Character) {
            const characterCard = normalizeCharacterCardData(nextData);
            patchAnchorNode(nodeId, characterCard.name || "角色卡", { characterCard, content: buildAnchorCardSummary(characterCard) });
        } else {
            const productCard = normalizeProductCardData(nextData);
            patchAnchorNode(nodeId, productCard.name || "商品卡", { productCard, content: buildAnchorCardSummary(productCard) });
        }
    }, [nodesRef, patchAnchorNode]);

    const syncNodeAnchorCardFromLibrary = useCallback(
        async (node: CanvasNodeData) => {
            const live = nodesRef.current.find((item) => item.id === node.id) ?? node;
            if (!isAnchorCardNodeType(live.type)) return null;
            if (live.metadata?.locked) return message.warning("节点已锁定，请先解锁后再同步"), null;
            const sourceCardId = live.metadata?.sourceCardId?.trim();
            if (!sourceCardId) return message.info("当前卡片尚未关联跨画布卡库"), null;
            try {
                const isCharacter = live.type === CanvasNodeType.Character;
                const record = isCharacter ? await getCharacterCard(sourceCardId, sessionSignal) : await getProductCard(sourceCardId, sessionSignal);
                if (!mountedRef.current) return record;
                const synced = isCharacter
                    ? characterCardRecordToNodeMetadata(record as CharacterCardRecord)
                    : productCardRecordToNodeMetadata(record as ProductCardRecord);
                if (isCharacter) setCharacterCards((prev) => upsertLibraryRecord(prev, record as CharacterCardRecord));
                else setProductCards((prev) => upsertLibraryRecord(prev, record as ProductCardRecord));
                patchAnchorNode(live.id, record.name, { ...synced, cardSyncPolicy: live.metadata?.cardSyncPolicy ?? synced.cardSyncPolicy });
                message.success(`已从卡库同步${isCharacter ? "角色卡" : "商品卡"}最新版本`);
                return record;
            } catch (error) {
                if (!isAbortError(error)) message.error(errorText(error, "同步卡库最新版本失败"));
                return null;
            }
        },
        [message, nodesRef, patchAnchorNode, sessionSignal],
    );

    const saveNodeAnchorCardToLibrary = useCallback(
        async (node: CanvasNodeData, overrideData?: CanvasCharacterCardData | CanvasProductCardData) => {
            if (savingCardRef.current) return null;
            const live = nodesRef.current.find((item) => item.id === node.id) ?? node;
            if (!isAnchorCardNodeType(live.type)) return null;
            if (live.metadata?.locked) return message.warning("节点已锁定，请先解锁后再存入卡库"), null;
            const sourceCardId = live.metadata?.sourceCardId?.trim() || "";
            const expectedRevision = live.metadata?.sourceCardRevision;
            const syncPolicy = live.metadata?.cardSyncPolicy ?? "pinned";
            const isCharacter = live.type === CanvasNodeType.Character;
            const card = isCharacter
                ? normalizeCharacterCardData(overrideData ?? live.metadata?.characterCard)
                : normalizeProductCardData(overrideData ?? live.metadata?.productCard);
            if (!card.name.trim()) return message.warning(`请先填写${isCharacter ? "角色" : "商品"}名称后再存入卡库`), null;

            // P1-26：所有发布/更新到卡库路径统一经 sanitize*CardForPersist 清洗 blob:/data: 临时地址。
            const sanitizedCharacter = isCharacter ? sanitizeCharacterCardForPersist(card as CanvasCharacterCardData) : null;
            const sanitizedProduct = !isCharacter ? sanitizeProductCardForPersist(card as CanvasProductCardData) : null;

            const persistWithRevision = async (revision?: number): Promise<CharacterCardRecord | ProductCardRecord> => {
                if (isCharacter && sanitizedCharacter) {
                    const payload = { name: sanitizedCharacter.name, role: sanitizedCharacter.role, definition: sanitizedCharacter };
                    return sourceCardId
                        ? await updateCharacterCard(sourceCardId, { ...payload, expectedRevision: revision }, sessionSignal)
                        : await createCharacterCard(payload, sessionSignal);
                }
                const payload = { name: sanitizedProduct!.name, definition: sanitizedProduct! };
                return sourceCardId
                    ? await updateProductCard(sourceCardId, { ...payload, expectedRevision: revision }, sessionSignal)
                    : await createProductCard(payload, sessionSignal);
            };

            const applySavedMetaSilently = (saved: CharacterCardRecord | ProductCardRecord) => {
                if (!mountedRef.current) return;
                if (isCharacter) setCharacterCards((prev) => upsertLibraryRecord(prev, saved as CharacterCardRecord));
                else setProductCards((prev) => upsertLibraryRecord(prev, saved as ProductCardRecord));
                // P2-8：回写 sourceCardId / sourceCardRevision 属于元数据同步，走 asset-repair origin 避免污染用户 Undo 栈。
                runWithCanvasChangeOrigin({ kind: "asset-repair" }, () => {
                    patchAnchorNode(live.id, saved.name || card.name, {
                        ...(isCharacter ? { characterCard: card as CanvasCharacterCardData } : { productCard: card as CanvasProductCardData }),
                        content: buildAnchorCardSummary(card),
                        sourceCardId: saved.id,
                        sourceCardRevision: saved.revision,
                        cardSyncPolicy: syncPolicy,
                    });
                });
            };

            savingCardRef.current = true;
            setSavingCard(true);
            try {
                const saved = await persistWithRevision(expectedRevision);
                applySavedMetaSilently(saved);
                message.success(`${sourceCardId ? "已更新至" : "已存入"}${isCharacter ? "角色" : "商品"}卡库`);
                return saved;
            } catch (error) {
                if (isAbortError(error)) return null;
                // P1-29：遇 409 版本冲突弹出清晰的「以当前画布覆盖更新卡库 / 拉取卡库最新」二选一对话框。
                if (sourceCardId && isRevisionConflictError(error)) {
                    const resolveConflict = resolveRevisionConflict ?? promptAnchorCardConflictDialog;
                    const choice = await resolveConflict({
                        kind: isCharacter ? "character" : "product",
                        name: card.name,
                    });
                    if (!mountedRef.current || choice === "cancel") return null;
                    if (choice === "pull") {
                        return await syncNodeAnchorCardFromLibrary(live);
                    }
                    try {
                        const latest = isCharacter
                            ? await getCharacterCard(sourceCardId, sessionSignal)
                            : await getProductCard(sourceCardId, sessionSignal);
                        const overwritten = await persistWithRevision(latest.revision);
                        applySavedMetaSilently(overwritten);
                        message.success(`已以当前画布覆盖更新${isCharacter ? "角色" : "商品"}卡库`);
                        return overwritten;
                    } catch (retryError) {
                        if (!isAbortError(retryError)) {
                            message.error(errorText(retryError, "覆盖更新卡库失败，请稍后重试"));
                        }
                        return null;
                    }
                }
                message.error(errorText(error, "保存到卡库失败"));
                return null;
            } finally {
                savingCardRef.current = false;
                if (mountedRef.current) setSavingCard(false);
            }
        },
        [message, nodesRef, patchAnchorNode, resolveRevisionConflict, sessionSignal, syncNodeAnchorCardFromLibrary],
    );

    const uploadCardFile = useCallback(async (file: File, kind: "image" | "audio"): Promise<AnchorCardUploadResult> => {
        if (uploadResourceFile) return uploadResourceFile(file, kind);
        const uploaded = kind === "image" ? await uploadImage(file) : await uploadMediaFile(file, "anchor-audio");
        return { storageKey: uploaded.storageKey, previewUrl: uploaded.url || resolveResourceUrl(uploaded.storageKey, "") };
    }, [uploadResourceFile]);
    const uploadAnchorCardImage = useCallback((file: File) => uploadCardFile(file, "image"), [uploadCardFile]);
    const uploadAnchorCardAudio = useCallback((file: File) => uploadCardFile(file, "audio"), [uploadCardFile]);

    /** 悬浮工具条快捷上传图片：角色卡写入当前选中服装，商品卡追加实拍图并自动勾选参与生成。 */
    const quickUploadAnchorCardImage = useCallback(async (node: CanvasNodeData) => {
        const live = nodesRef.current.find((item) => item.id === node.id) ?? node;
        if (!isAnchorCardNodeType(live.type)) return;
        if (live.metadata?.locked) return void message.warning("节点已锁定，请先解锁后再上传图片");
        if (live.type === CanvasNodeType.Product) {
            const existing = normalizeProductCardData(live.metadata?.productCard);
            if (existing.images.length >= 5) {
                message.warning("商品卡最多支持 5 张图片，请打开编辑档案替换");
                openAnchorCardEditor(live);
                return;
            }
        }
        const file = await pickLocalImageFile();
        if (!file) return;
        if (!file.type.startsWith("image/")) return void message.error("请选择图片文件");
        try {
            const uploaded = await uploadAnchorCardImage(file);
            if (!mountedRef.current) return;
            const latest = nodesRef.current.find((item) => item.id === live.id) ?? live;
            if (latest.type === CanvasNodeType.Character) {
                const card = normalizeCharacterCardData(latest.metadata?.characterCard);
                const outfits = card.outfits.length ? card.outfits : [{ id: `outfit-${nanoid(6)}`, label: "默认造型" }];
                const targetId = card.selectedOutfitId && outfits.some((o) => o.id === card.selectedOutfitId) ? card.selectedOutfitId : outfits[0].id;
                const nextCard: CanvasCharacterCardData = {
                    ...card,
                    selectedOutfitId: targetId,
                    outfits: outfits.map((o) => (o.id === targetId ? { ...o, storageKey: uploaded.storageKey, previewUrl: uploaded.previewUrl } : o)),
                };
                patchAnchorNode(latest.id, nextCard.name || latest.title, { characterCard: nextCard, content: buildAnchorCardSummary(nextCard) });
                message.success("已更新当前服装定妆照");
            } else {
                const card = normalizeProductCardData(latest.metadata?.productCard);
                if (card.images.length >= 5) return void message.warning("商品卡已达 5 张图片上限");
                const nextId = `pimg-${nanoid(6)}`;
                const nextImage: CanvasProductImage = {
                    id: nextId,
                    angle: card.images.length === 0 ? "front" : "detail",
                    storageKey: uploaded.storageKey,
                    previewUrl: uploaded.previewUrl,
                };
                const nextCard: CanvasProductCardData = {
                    ...card,
                    images: [...card.images, nextImage].slice(0, 5),
                    activeImageIds: [...card.activeImageIds, nextId].slice(0, 5),
                };
                patchAnchorNode(latest.id, nextCard.name || latest.title, { productCard: nextCard, content: buildAnchorCardSummary(nextCard) });
                message.success("已上传商品图并勾选参与生成");
            }
        } catch (error) {
            if (!isAbortError(error)) message.error(errorText(error, "上传卡片图片失败"));
        }
    }, [message, nodesRef, openAnchorCardEditor, patchAnchorNode, uploadAnchorCardImage]);

    const analyzeProductCardNodeImages = useCallback(
        async (imageStorageKeys: string[], current: CanvasProductCardData): Promise<AnalyzeProductCardResult | null> => {
            const validKeys = Array.from(new Set(imageStorageKeys.map((key) => key.trim()).filter((key) => key.startsWith("resource:")))).slice(0, 5);
            if (!validKeys.length) return message.warning("请先上传至少 1 张已同步到云端的商品实拍图后再识图填卡"), null;
            if (analyzingRef.current) return null;
            analyzingRef.current = true;
            setAnalyzingProduct(true);
            const controller = new AbortController();
            analyzeAbortRef.current = controller;
            const requestSignal = sessionSignal ? AbortSignal.any([sessionSignal, controller.signal]) : controller.signal;
            try {
                return await analyzeProductCardImages(
                    {
                        imageStorageKeys: validKeys,
                        ...(current.name?.trim() ? { productHint: current.name.trim() } : {}),
                    },
                    requestSignal,
                );
            } catch (error) {
                if (!isAbortError(error)) message.error(errorText(error, "AI 识图填卡失败，请稍后重试"));
                return null;
            } finally {
                if (analyzeAbortRef.current === controller) analyzeAbortRef.current = null;
                analyzingRef.current = false;
                if (mountedRef.current) setAnalyzingProduct(false);
            }
        },
        [message, sessionSignal],
    );

    /** 商品卡一键去背为透明主体（cutout）：委托 L0 单源去背任务管线，与 /assets 共用同一计费与选模通道。 */
    const removeProductImageBackgroundToCutout = useCallback(
        async (image: CanvasProductImage, current: CanvasProductCardData): Promise<CanvasProductImage | null> => {
            if (removingBgRef.current) return null;
            const modelOverride = selectTransparentBackgroundRemovalModel(effectiveConfig) || effectiveConfig.imageModel || effectiveConfig.model;
            removingBgRef.current = true;
            setRemovingBgImageId(image.id);
            const controller = new AbortController();
            removeBgAbortRef.current = controller;
            const taskSignal = sessionSignal ? AbortSignal.any([sessionSignal, controller.signal]) : controller.signal;
            try {
                const res = await runImageBackgroundRemovalTask({
                    config: effectiveConfig,
                    modelOverride,
                    imageId: image.id,
                    imageName: `${(current.name || "product").trim() || "product"}-${image.angle}.png`,
                    storageKey: image.storageKey,
                    previewUrl: image.previewUrl,
                    source: "canvas",
                    sourceId: projectId,
                    signal: taskSignal,
                });
                if (res.stopped) return message.info("去背景任务已停止"), null;
                message.success("已生成透明主体图并写入槽位");
                return { id: nanoid(8), angle: "cutout", label: "透明主体", ...(res.storageKey ? { storageKey: res.storageKey } : {}), ...(res.previewUrl ? { previewUrl: res.previewUrl } : {}) };
            } catch (error) {
                if (!isAbortError(error)) message.error(errorText(error, "商品图一键去背失败"));
                return null;
            } finally {
                if (removeBgAbortRef.current === controller) removeBgAbortRef.current = null;
                removingBgRef.current = false;
                if (mountedRef.current) setRemovingBgImageId(null);
            }
        },
        [effectiveConfig, message, projectId, sessionSignal],
    );

    return {
        characterCards, productCards, userVoices, libraryLoading, remoteRevisionById,
        savingCard, analyzingProduct, removingBgImageId,
        refreshAnchorCardLibrary, openAnchorCardEditor, openAnchorCardLibrary,
        createAnchorCardNode, convertImageNodeToAnchorCard, quickCreateCharacterCard,
        insertCharacterCardFromLibrary, insertProductCardFromLibrary,
        saveAnchorCardNodeData, saveNodeAnchorCardToLibrary, syncNodeAnchorCardFromLibrary,
        uploadAnchorCardImage, uploadAnchorCardAudio, quickUploadAnchorCardImage,
        analyzeProductCardNodeImages, removeProductImageBackgroundToCutout,
    } as const;
}

export type CanvasAnchorCardActions = ReturnType<typeof useCanvasAnchorCardActions>;
