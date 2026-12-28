import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata, type InsertAssetPayload, type Position } from "@/shared/types/canvas";
import { recordReplacedMediaVersion } from "@/features/canvas/lib/canvas-media-versions";
import { NODE_DEFAULT_SIZE } from "@/features/canvas/editor/node-registry";
import { replaceMediaMetadata } from "./canvas-media-replace";
import { fitNodeSize } from "./canvas-node-size";

type MediaPayload = Extract<InsertAssetPayload, { kind: "image" | "video" | "audio" }>;

function mediaNodeBounds(payload: MediaPayload, existing?: CanvasNodeData) {
    if (payload.kind === "audio") {
        const spec = NODE_DEFAULT_SIZE[CanvasNodeType.Audio];
        return existing?.type === CanvasNodeType.Audio ? { width: existing.width, height: existing.height } : { width: spec.width, height: spec.height };
    }
    if (payload.kind === "video") {
        const spec = NODE_DEFAULT_SIZE[CanvasNodeType.Video];
        return fitNodeSize(payload.width || existing?.width || spec.width, payload.height || existing?.height || spec.height, 420, 420);
    }
    const spec = NODE_DEFAULT_SIZE[CanvasNodeType.Image];
    return fitNodeSize(payload.width || existing?.metadata?.naturalWidth || existing?.width || spec.width, payload.height || existing?.metadata?.naturalHeight || existing?.height || spec.height);
}

function mediaPayloadMetadata(payload: MediaPayload): CanvasNodeMetadata {
    if (payload.kind === "image") {
        return {
            content: payload.dataUrl,
            ...(payload.storageKey ? { storageKey: payload.storageKey } : {}),
            status: "success",
            ...(payload.width !== undefined ? { naturalWidth: payload.width } : {}),
            ...(payload.height !== undefined ? { naturalHeight: payload.height } : {}),
            ...(payload.bytes !== undefined ? { bytes: payload.bytes } : {}),
            ...(payload.mimeType ? { mimeType: payload.mimeType } : {}),
            ...(payload.assetId ? { assetId: payload.assetId } : {}),
        };
    }
    if (payload.kind === "video") {
        return {
            content: payload.url,
            ...(payload.storageKey ? { storageKey: payload.storageKey } : {}),
            status: "success",
            ...(payload.width !== undefined ? { naturalWidth: payload.width } : {}),
            ...(payload.height !== undefined ? { naturalHeight: payload.height } : {}),
            ...(payload.bytes !== undefined ? { bytes: payload.bytes } : {}),
            mimeType: payload.mimeType || "video/mp4",
            ...(payload.assetId ? { assetId: payload.assetId } : {}),
        };
    }
    return {
        content: payload.url,
        ...(payload.storageKey ? { storageKey: payload.storageKey } : {}),
        status: "success",
        ...(payload.bytes !== undefined ? { bytes: payload.bytes } : {}),
        mimeType: payload.mimeType || "audio/mpeg",
        ...(payload.durationMs !== undefined ? { durationMs: payload.durationMs } : {}),
        ...(payload.assetId ? { assetId: payload.assetId } : {}),
    };
}

/**
 * 素材选择器跨入口统一节点构造：
 * - 新插入或替换已有同 ID 节点时先校验锁定并保留位置/历史版本，一次返回完整节点集合；
 * - 文本令牌、媒体字段与资产引用一并写入，不产生中间文档状态。
 */
export function applyCanvasAssetPayload(
    nodes: readonly CanvasNodeData[],
    payload: InsertAssetPayload,
    options: { id?: string; center: Position; replaceNodeId?: string; title?: string; metadata?: Partial<CanvasNodeMetadata> },
): { nodes: CanvasNodeData[]; nodeId: string; replaced: boolean } | null {
    if (payload.kind === "text") return null;
    const existing = options.replaceNodeId ? nodes.find((node) => node.id === options.replaceNodeId) : undefined;
    if (options.replaceNodeId && (!existing || existing.metadata?.locked)) return null;
    const id = existing?.id || options.id || `${payload.kind}-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
    const media = mediaPayloadMetadata(payload);
    const type = payload.kind === "image" ? CanvasNodeType.Image : payload.kind === "video" ? CanvasNodeType.Video : CanvasNodeType.Audio;
    const size = mediaNodeBounds(payload, existing);
    const next: CanvasNodeData = existing
        ? recordReplacedMediaVersion(existing, {
              ...existing,
              type,
              title: options.title || existing.title || payload.title,
              ...size,
              metadata: {
                  ...replaceMediaMetadata(existing.metadata, media),
                  ...options.metadata,
                  ...(payload.assetId ? { assetId: payload.assetId } : {}),
              },
          }, "upload")
        : {
              id,
              type,
              title: options.title || payload.title,
              position: { x: options.center.x - size.width / 2, y: options.center.y - size.height / 2 },
              width: size.width,
              height: size.height,
              metadata: {
                  ...media,
                  ...options.metadata,
                  ...(payload.assetId ? { assetId: payload.assetId } : {}),
              },
          };
    const nextNodes = existing ? nodes.map((node) => (node.id === existing.id ? next : node)) : [...nodes, next];
    return { nodes: nextNodes, nodeId: id, replaced: Boolean(existing) };
}
