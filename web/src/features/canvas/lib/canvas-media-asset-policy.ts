import type { Asset } from "@/shared/types/asset";
import type { CanvasNodeData } from "@/shared/types/canvas";
import {
    canvasAssetPrimaryResourceKey,
    canvasNodeMediaIdentity,
    canvasNodeOutputIndex,
    findCanvasNodeAsset,
    requiresMaterializedCanvasAsset,
    sameAssetResource,
} from "./canvas-node-asset";

/**
 * 画布媒体绑定纯策略。
 * 输出六类事实：matched / unloaded / missing / mismatched / deleted / pending_materialization，
 * 以及明确的节点侧动作；不读写任何 Store、网络或存储。
 */
type CanvasMediaBindingDecision =
    | { skipped: true; reason: "not-media" | "empty-placeholder" }
    | { skipped: false; fact: "matched"; assetId: string; rebind: boolean }
    | { skipped: false; fact: "unloaded"; assetId?: string }
    | { skipped: false; fact: "missing"; action: "register" | "keep-unstable-preview"; resourceKey?: string }
    | { skipped: false; fact: "mismatched"; action: "rebind" | "register" | "clear"; assetId?: string; previousAssetId?: string }
    | { skipped: false; fact: "deleted"; action: "block"; assetId?: string; reason: string }
    | { skipped: false; fact: "pending_materialization"; action: "await-materialization"; taskId: string; outputIndex: number };

type CanvasMediaPolicyInput = {
    canvasId: string;
    node: CanvasNodeData;
    assets: readonly Asset[];
    /** 素材墓碑（已删除/归档），存在则绝不复活。 */
    tombstones?: Readonly<Record<string, number>>;
    /**
     * 是否允许为缺失绑定的既有节点直接补建素材。
     * 本地新上传/派生（upload/manual/generation）可直接登记；远端恢复/同步须先核实未加载素材与远端记录。
     */
    allowRegister?: boolean;
    /** 是否携带生成任务语义（按 taskId + outputIndex 物化）。 */
    taskId?: string;
};

function findTaskOutputAsset(
    assets: readonly Asset[],
    node: CanvasNodeData,
    taskId: string,
    outputIndex: number,
): Asset | undefined {
    const identity = canvasNodeMediaIdentity(node);
    return assets.find((asset) => {
        if (asset.kind === "text") return false;
        if (asset.metadata?.taskId !== taskId) return false;
        const assetIndex = typeof asset.metadata?.outputIndex === "number" ? asset.metadata.outputIndex : undefined;
        if (assetIndex === undefined ? outputIndex !== 0 : assetIndex !== outputIndex) return false;
        if (identity.resourceKey) {
            const assetKey = canvasAssetPrimaryResourceKey(asset);
            if (assetKey && assetKey !== identity.resourceKey) return false;
        }
        return true;
    });
}

function findReusableAsset(
    assets: readonly Asset[],
    canvasId: string,
    node: CanvasNodeData,
    taskId?: string,
): Asset | undefined {
    return findCanvasNodeAsset(assets as Asset[], node, canvasId, taskId);
}

export function decideCanvasMediaBinding(input: CanvasMediaPolicyInput): CanvasMediaBindingDecision {
    const { node, assets } = input;
    const metadata = node.metadata;
    const extra = (metadata || {}) as Record<string, unknown>;
    const identity = canvasNodeMediaIdentity(node);

    if (!identity.media) return { skipped: true, reason: "not-media" };
    const hasMediaPayload = Boolean(
        metadata?.content ||
            metadata?.storageKey ||
            metadata?.naturalWidth ||
            metadata?.naturalHeight ||
            extra.url ||
            extra.dataUrl ||
            extra.resourceKey,
    );
    if (!hasMediaPayload) return { skipped: true, reason: "empty-placeholder" };

    const tombstones = input.tombstones || {};
    const taskId = input.taskId || metadata?.taskId;
    const outputIndex = canvasNodeOutputIndex(node);
    const explicitId = metadata?.assetId?.trim() || undefined;
    const explicitAsset = explicitId ? assets.find((asset) => asset.id === explicitId) : undefined;

    if (explicitId && tombstones[explicitId]) {
        return { skipped: false, fact: "deleted", action: "block", assetId: explicitId, reason: "素材已删除，不会自动复活" };
    }
    if (identity.resourceKey && tombstones[identity.resourceKey]) {
        return { skipped: false, fact: "deleted", action: "block", reason: "资源已删除，不会自动复活" };
    }
    if (identity.resourceId && tombstones[`resource:${identity.resourceId}`]) {
        return { skipped: false, fact: "deleted", action: "block", reason: "资源已删除，不会自动复活" };
    }

    // 临时 blob/data 预览没有稳定资源身份：不登记为正式素材；显式声明未加载时先核实。
    if (identity.ephemeral || !identity.resourceKey) {
        if (explicitId) {
            if (!explicitAsset) return { skipped: false, fact: "unloaded", assetId: explicitId };
            return { skipped: false, fact: "matched", assetId: explicitId, rebind: false };
        }
        return { skipped: false, fact: "missing", action: "keep-unstable-preview" };
    }

    // 明确声明但本地索引未加载：必须先核实既有素材，不能跳过核实直接换绑或重新登记。
    if (explicitId && !explicitAsset) {
        return { skipped: false, fact: "unloaded", assetId: explicitId };
    }

    const requiresMaterialization = requiresMaterializedCanvasAsset(node, taskId);
    if (requiresMaterialization && taskId) {
        const materialized = findTaskOutputAsset(assets, node, taskId, outputIndex);
        if (materialized && tombstones[materialized.id]) {
            return { skipped: false, fact: "deleted", action: "block", assetId: materialized.id, reason: "素材已删除，不会自动复活" };
        }
        if (materialized) {
            if (explicitId === materialized.id) return { skipped: false, fact: "matched", assetId: materialized.id, rebind: false };
            return explicitId
                ? { skipped: false, fact: "mismatched", action: "rebind", assetId: materialized.id, previousAssetId: explicitId }
                : { skipped: false, fact: "matched", assetId: materialized.id, rebind: true };
        }
        if (explicitAsset && sameAssetResource(explicitAsset, node, taskId)) {
            return { skipped: false, fact: "matched", assetId: explicitAsset.id, rebind: false };
        }
        return { skipped: false, fact: "pending_materialization", action: "await-materialization", taskId, outputIndex };
    }

    if (explicitId && explicitAsset) {
        if (sameAssetResource(explicitAsset, node, taskId)) {
            return { skipped: false, fact: "matched", assetId: explicitId, rebind: false };
        }
        // 显式 assetId 与节点主媒体资源冲突（不靠封面放行）：按新资源明确替换。
        const candidate = findReusableAsset(assets, input.canvasId, node, taskId);
        if (candidate && candidate.id !== explicitId) {
            if (tombstones[candidate.id]) {
                return { skipped: false, fact: "deleted", action: "block", assetId: candidate.id, reason: "素材已删除，不会自动复活" };
            }
            return { skipped: false, fact: "mismatched", action: "rebind", assetId: candidate.id, previousAssetId: explicitId };
        }
        if (input.allowRegister === false) {
            return { skipped: false, fact: "missing", action: "keep-unstable-preview", resourceKey: identity.resourceKey };
        }
        return { skipped: false, fact: "mismatched", action: "register", previousAssetId: explicitId };
    }

    const reusable = findReusableAsset(assets, input.canvasId, node, taskId);
    if (reusable) {
        if (tombstones[reusable.id]) {
            return { skipped: false, fact: "deleted", action: "block", assetId: reusable.id, reason: "素材已删除，不会自动复活" };
        }
        return { skipped: false, fact: "matched", assetId: reusable.id, rebind: true };
    }
    if (input.allowRegister === false) {
        return { skipped: false, fact: "missing", action: "keep-unstable-preview", resourceKey: identity.resourceKey };
    }
    return { skipped: false, fact: "missing", action: "register", resourceKey: identity.resourceKey };
}
