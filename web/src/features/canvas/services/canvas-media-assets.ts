import type { NewAsset } from "@/shared/types/asset";
import type { CanvasMediaAssetPort } from "@/shared/types/state-ports";
import type { CanvasNodeData } from "@/shared/types/canvas";
import { canvasNodeMediaIdentity, canvasNodeOutputIndex, canvasNodeToAsset, type CanvasAssetSource } from "../lib/canvas-node-asset";
import { decideCanvasMediaBinding } from "../lib/canvas-media-asset-policy";

export type CanvasMediaBindSource = "canvas-upload" | "canvas-manual" | "canvas-generation" | "restore" | "remote" | "sync";

type CanvasMediaBindInput = {
    canvasId: string;
    nodes: CanvasNodeData[];
    previousNodes?: CanvasNodeData[];
    source: CanvasMediaBindSource;
    /** 仅同步/恢复预检在已完成未加载素材核实后显式允许补建。 */
    allowRegister?: boolean;
};

type CanvasMediaBlockedBinding = { nodeId: string; assetId?: string; reason: string };

export type CanvasMediaBindResult = {
    nodes: CanvasNodeData[];
    changedNodeIds: string[];
    registeredAssetIds: string[];
    pendingVerificationIds: string[];
    pendingVerificationNodeIds: string[];
    pendingMaterializationNodeIds: string[];
    blocked: CanvasMediaBlockedBinding[];
};

export type CanvasMediaAssetService = ReturnType<typeof createCanvasMediaAssetService>;

function assetSourceFor(source: CanvasMediaBindSource, node: CanvasNodeData): CanvasAssetSource {
    if (source === "canvas-generation" || node.metadata?.taskId) return "canvas-generation";
    if (source === "canvas-upload" || source === "restore") return "canvas-upload";
    return "canvas-manual";
}

function mediaFingerprint(node: CanvasNodeData) {
    const identity = canvasNodeMediaIdentity(node);
    const metadata = node.metadata;
    const extra = (metadata || {}) as Record<string, unknown>;
    const layerExtraction = metadata?.layerExtraction as { sourceResultStorageKey?: string } | undefined;
    return [
        node.type,
        identity.resourceKey || (identity.ephemeral ? "ephemeral" : ""),
        metadata?.assetId || "",
        metadata?.taskId || "",
        canvasNodeOutputIndex(node),
        metadata?.imageLayerGroup ? "layer" : "",
        metadata?.emotionEdit?.editRegion ? "emotion" : "",
        layerExtraction?.sourceResultStorageKey || "",
        typeof extra.url === "string" && extra.url ? "url" : "",
    ].join("\u0000");
}

function withAssetId(node: CanvasNodeData, assetId: string | undefined): CanvasNodeData {
    if (node.metadata?.assetId === assetId) return node;
    const metadata = { ...node.metadata };
    if (assetId) metadata.assetId = assetId;
    else delete metadata.assetId;
    return { ...node, metadata };
}

/**
 * 唯一 CanvasMediaAssetService：
 * - 只依赖素材读写窄端口（内存索引 + 墓碑 + flush），不访问网络、不依赖同步层、不改画布 Store；
 * - 由调用方把修正后的节点通过文档写入口发布；
 * - 返回修正节点、待核实 ID 与阻断原因；不假设素材/画布跨 Store 原子提交；
 * - 登记与批量绑定统一使用同一策略结论，临时预览不登记、墓碑不复活、跨账号墓碑按 scope 隔离。
 */
export function createCanvasMediaAssetService(deps: { assets: CanvasMediaAssetPort; scope: () => string }) {
    const cachedTombstonesByScope = new Map<string, Record<string, number>>();

    function tombstonesForCurrentScope() {
        return cachedTombstonesByScope.get(deps.scope()) || {};
    }

    async function refreshTombstones() {
        const scope = deps.scope();
        const tombstones = (await deps.assets.readTombstones(scope)) || {};
        cachedTombstonesByScope.set(scope, tombstones);
        return cachedTombstonesByScope.get(deps.scope()) || {};
    }

    function flushPersistence() {
        return deps.assets.flushPersistence();
    }

    function draftAsset(canvasId: string, node: CanvasNodeData, source: CanvasMediaBindSource, options?: { taskId?: string; category?: NewAsset["category"] }) {
        const draft = canvasNodeToAsset(withAssetId(node, undefined), {
            canvasId,
            source: assetSourceFor(source, node),
            ...(options?.taskId || node.metadata?.taskId ? { taskId: options?.taskId || node.metadata?.taskId } : {}),
        });
        if (!draft) return null;
        return options?.category ? ({ ...draft, category: options.category } as NewAsset) : draft;
    }

    function createRegisteredAsset(
        canvasId: string,
        node: CanvasNodeData,
        source: CanvasMediaBindSource,
        options?: { taskId?: string; category?: NewAsset["category"] },
    ): { assetId: string; created: true } | null {
        const input = draftAsset(canvasId, node, source, options);
        if (!input) return null;
        const assetId = deps.assets.addAsset(input);
        return { assetId, created: true };
    }

    function registerAsset(
        canvasId: string,
        node: CanvasNodeData,
        source: CanvasMediaBindSource,
        options?: { taskId?: string; category?: NewAsset["category"] },
    ): { assetId: string; created: boolean } {
        const decision = decideCanvasMediaBinding({
            canvasId,
            node,
            assets: [...deps.assets.getAssets()],
            tombstones: tombstonesForCurrentScope(),
            allowRegister: true,
            taskId: options?.taskId,
        });
        if (decision.skipped) throw new Error("当前节点没有可保存的素材内容");
        if (decision.fact === "matched") return { assetId: decision.assetId, created: false };
        if (decision.fact === "mismatched" && decision.action === "rebind" && decision.assetId) return { assetId: decision.assetId, created: false };
        if (decision.fact === "unloaded") throw new Error("素材尚未加载，请重新读取素材");
        if (decision.fact === "deleted") throw new Error(decision.reason);
        if (decision.fact === "pending_materialization") throw new Error("生成素材尚未加载，请重新读取生成结果");
        if (decision.fact === "missing" && decision.action === "keep-unstable-preview") throw new Error("当前节点没有可保存的素材内容");
        if (decision.fact === "mismatched" && decision.action === "clear") throw new Error("当前节点没有可保存的素材内容");
        const created = createRegisteredAsset(canvasId, node, source, { ...options, taskId: options?.taskId || node.metadata?.taskId });
        if (!created) throw new Error("当前节点没有可保存的素材内容");
        return created;
    }

    function bindNodes(input: CanvasMediaBindInput): CanvasMediaBindResult {
        const previousById = new Map((input.previousNodes || []).map((node) => [node.id, node]));
        const tombstones = tombstonesForCurrentScope();
        const assets = [...deps.assets.getAssets()];
        const changed = new Set<string>();
        const registeredAssetIds: string[] = [];
        const pendingVerificationIds = new Set<string>();
        const pendingVerificationNodeIds = new Set<string>();
        const pendingMaterializationNodeIds = new Set<string>();
        const blocked: CanvasMediaBlockedBinding[] = [];
        const allowRegister = input.allowRegister ?? (input.source === "canvas-upload" || input.source === "canvas-manual" || input.source === "canvas-generation");

        const nextNodes = input.nodes.map((node) => {
            const previous = previousById.get(node.id);
            if (previous && previous !== node && mediaFingerprint(previous) === mediaFingerprint(node)) return node;
            if (previous === node) return node;
            const decision = decideCanvasMediaBinding({
                canvasId: input.canvasId,
                node,
                assets,
                tombstones,
                allowRegister,
                taskId: node.metadata?.taskId,
            });
            if (decision.skipped) {
                if (decision.reason === "empty-placeholder" && node.metadata?.assetId) {
                    changed.add(node.id);
                    return withAssetId(node, undefined);
                }
                return node;
            }
            switch (decision.fact) {
                case "matched": {
                    if (node.metadata?.assetId === decision.assetId) return node;
                    changed.add(node.id);
                    return withAssetId(node, decision.assetId);
                }
                case "unloaded": {
                    if (decision.assetId) pendingVerificationIds.add(decision.assetId);
                    pendingVerificationNodeIds.add(node.id);
                    return node;
                }
                case "missing": {
                    if (decision.action === "keep-unstable-preview") {
                        if (decision.resourceKey) pendingVerificationIds.add(decision.resourceKey);
                        pendingVerificationNodeIds.add(node.id);
                        return node;
                    }
                    if (!allowRegister) {
                        if (decision.resourceKey) pendingVerificationIds.add(decision.resourceKey);
                        pendingVerificationNodeIds.add(node.id);
                        return node;
                    }
                    const created = createRegisteredAsset(input.canvasId, node, input.source, { taskId: node.metadata?.taskId });
                    if (!created) {
                        pendingVerificationNodeIds.add(node.id);
                        return node;
                    }
                    assets.push(...deps.assets.getAssets().filter((asset) => asset.id === created.assetId));
                    registeredAssetIds.push(created.assetId);
                    changed.add(node.id);
                    return withAssetId(node, created.assetId);
                }
                case "mismatched": {
                    if (decision.action === "rebind" && decision.assetId) {
                        changed.add(node.id);
                        return withAssetId(node, decision.assetId);
                    }
                    if (decision.action === "clear") {
                        changed.add(node.id);
                        return withAssetId(node, undefined);
                    }
                    if (!allowRegister || decision.action !== "register") {
                        pendingVerificationNodeIds.add(node.id);
                        return node;
                    }
                    const created = createRegisteredAsset(input.canvasId, node, input.source, { taskId: node.metadata?.taskId });
                    if (!created) {
                        pendingVerificationNodeIds.add(node.id);
                        return node;
                    }
                    assets.push(...deps.assets.getAssets().filter((asset) => asset.id === created.assetId));
                    registeredAssetIds.push(created.assetId);
                    changed.add(node.id);
                    return withAssetId(node, created.assetId);
                }
                case "deleted": {
                    blocked.push({ nodeId: node.id, ...(decision.assetId ? { assetId: decision.assetId } : {}), reason: decision.reason });
                    return node;
                }
                case "pending_materialization": {
                    pendingMaterializationNodeIds.add(node.id);
                    return node;
                }
            }
        });

        return {
            nodes: changed.size ? nextNodes : input.nodes,
            changedNodeIds: [...changed],
            registeredAssetIds,
            pendingVerificationIds: [...pendingVerificationIds],
            pendingVerificationNodeIds: [...pendingVerificationNodeIds],
            pendingMaterializationNodeIds: [...pendingMaterializationNodeIds],
            blocked,
        };
    }

    return {
        bindNodes,
        registerAsset,
        refreshTombstones,
        flushPersistence,
    };
}

let installedMediaAssetService: CanvasMediaAssetService | null = null;

/** 组合根装配唯一 CanvasMediaAssetService；页面文档写入口只通过该注入服务绑定媒体。 */
export function installCanvasMediaAssetService(service: CanvasMediaAssetService | null) {
    installedMediaAssetService = service;
}

export function getCanvasMediaAssetService() {
    return installedMediaAssetService;
}
