import { isolateCopiedNodeMetadata, nextCopiedNodeTitle, prepareCanvasNodeForClipboard } from "@/features/canvas/lib/canvas-node-copy";
import { CONFIG_REFERENCE_PATTERN } from "../components/canvas-config-composer";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type CanvasNodeMetadata, type Position } from "@/shared/types/canvas";

export type CanvasClipboard = {
    token: string;
    nodes: CanvasNodeData[];
    connections: CanvasConnection[];
};

export const CANVAS_CLIPBOARD_TYPE = "application/x-mfncanvas-nodes";
export const CANVAS_CLIPBOARD_MAX_ITEMS = 500;

function copiedSelectionIds(nodes: CanvasNodeData[], selectedIds: Set<string>) {
    const copiedIds = new Set(selectedIds);
    nodes.forEach((node) => {
        if (node.type !== CanvasNodeType.Group || !selectedIds.has(node.id)) return;
        nodes.forEach((child) => {
            if (child.metadata?.groupId === node.id) copiedIds.add(child.id);
        });
    });
    return copiedIds;
}

/** 选区闭包（含分组子节点与内部连线）总条数，写入/粘贴前超过 500 条必须提前拒绝。 */
export function canvasClipboardSelectionSize(nodes: CanvasNodeData[], connections: CanvasConnection[], selectedIds: Set<string>) {
    const copiedIds = copiedSelectionIds(nodes, selectedIds);
    const nodeCount = nodes.filter((node) => copiedIds.has(node.id)).length;
    const connectionCount = connections.filter((connection) => copiedIds.has(connection.fromNodeId) && copiedIds.has(connection.toNodeId)).length;
    return nodeCount + connectionCount;
}

/** 从选中节点（含分组子节点）构建剪贴板数据；剥离任务/版本/执行身份与临时媒体。 */
export function buildCanvasClipboard(nodes: CanvasNodeData[], connections: CanvasConnection[], selectedIds: Set<string>, token: string): CanvasClipboard | null {
    if (!selectedIds.size) return null;
    const copiedIds = copiedSelectionIds(nodes, selectedIds);
    if (canvasClipboardSelectionSize(nodes, connections, selectedIds) > CANVAS_CLIPBOARD_MAX_ITEMS) return null;

    const copiedNodes = nodes
        .filter((node) => copiedIds.has(node.id))
        .map((node) => prepareCanvasNodeForClipboard(node));
    if (!copiedNodes.length) return null;

    return {
        token,
        nodes: copiedNodes,
        connections: connections.filter((connection) => copiedIds.has(connection.fromNodeId) && copiedIds.has(connection.toNodeId)).map((connection) => ({ ...connection })),
    };
}

/** 把剪贴板节点重新映射到画布中心并生成新的节点/连线。 */
type PastedCanvasNodesResult = {
    pastedNodes: CanvasNodeData[];
    nextConnections: CanvasConnection[];
    /** 选区外/无法解析的绑定已剥离并列出原因，禁止粘回旧画布节点 ID。 */
    unresolvedReferences: string[];
};

/** 把剪贴板节点重新映射到画布中心并生成新的节点/连线；跨节点引用先在闭包内解析，外部绑定明确剥离。 */
export function buildPastedCanvasNodes(clipboard: CanvasClipboard, center: Position): PastedCanvasNodesResult {
    if (clipboard.nodes.length + clipboard.connections.length > CANVAS_CLIPBOARD_MAX_ITEMS) {
        return { pastedNodes: [], nextConnections: [], unresolvedReferences: [`待粘贴内容超过 ${CANVAS_CLIPBOARD_MAX_ITEMS} 条，请拆小选区后重试`] };
    }
    if (!clipboard.nodes.length) return { pastedNodes: [], nextConnections: [], unresolvedReferences: [] };
    const bounds = clipboard.nodes.reduce(
        (acc, node) => ({
            left: Math.min(acc.left, node.position.x),
            top: Math.min(acc.top, node.position.y),
            right: Math.max(acc.right, node.position.x + node.width),
            bottom: Math.max(acc.bottom, node.position.y + node.height),
        }),
        { left: Infinity, top: Infinity, right: -Infinity, bottom: -Infinity },
    );
    const dx = center.x - (bounds.left + bounds.right) / 2;
    const dy = center.y - (bounds.top + bounds.bottom) / 2;
    // 先为选区内全部节点分配新身份，再重写引用，避免前项引用后项时解析失败。
    const idMap = new Map<string, string>();
    clipboard.nodes.forEach((node, index) => {
        idMap.set(node.id, `${node.type}-${Date.now()}-${index}-${Math.random().toString(36).slice(2, 7)}`);
    });
    const existingTitles = clipboard.nodes.map((node) => node.title);
    const mappedIds = new Set(idMap.values());
    const resolveMappedRef = (reference: string) => (mappedIds.has(reference) ? reference : idMap.get(reference));
    const unresolvedReferences: string[] = [];
    const noteUnresolved = (node: CanvasNodeData, detail: string) => {
        const message = `节点「${node.title || node.id}」${detail}`;
        if (!unresolvedReferences.includes(message)) unresolvedReferences.push(message);
    };
    const pastedNodes = clipboard.nodes.map((node) => {
        const id = idMap.get(node.id)!;
        const draft = { ...node, id, position: { x: node.position.x + dx, y: node.position.y + dy } };
        let metadata = node.metadata ? isolateCopiedNodeMetadata(draft, idMap, { clearMediaResult: true }) : undefined;
        if (!metadata) return { ...draft, title: nextCopiedNodeTitle(node.title, existingTitles), metadata };
        const next: CanvasNodeMetadata = { ...metadata };
        delete next.inputSnapshot;
        delete next.deliveryReceipt;
        delete next.previewContent;
        for (const key of ["groupId", "firstFrameNodeId", "lastFrameNodeId", "regionMaskNodeId", "referenceAudioNodeId"] as const) {
            const reference = next[key];
            if (!reference) continue;
            const mapped = resolveMappedRef(reference);
            if (mapped) (next as Record<string, unknown>)[key] = mapped;
            else {
                delete (next as Record<string, unknown>)[key];
                const label: Record<typeof key, string> = {
                    groupId: "所属分组",
                    firstFrameNodeId: "首帧引用",
                    lastFrameNodeId: "尾帧引用",
                    regionMaskNodeId: "蒙版引用",
                    referenceAudioNodeId: "参考音频引用",
                };
                noteUnresolved(node, `的${label[key]}来自选区外，已移除`);
            }
        }
        const composerContent = next.composerContent;
        if (typeof composerContent === "string" && composerContent) {
            next.composerContent = composerContent
                .replace(CONFIG_REFERENCE_PATTERN, (_, referenceId: string) => {
                    const mapped = idMap.get(referenceId);
                    if (mapped) return `@[node:${mapped}]`;
                    noteUnresolved(node, `的提示词引用 @[node:${referenceId}] 来自选区外，已移除`);
                    return "";
                })
                .replace(/\s{2,}/g, " ")
                .trim();
        }
        if (next.generationSpec && typeof next.generationSpec === "object") {
            const spec = JSON.parse(JSON.stringify(next.generationSpec)) as Record<string, unknown>;
            if (Array.isArray(spec.referenceBindings)) {
                const kept: Array<Record<string, unknown>> = [];
                for (const rawBinding of spec.referenceBindings) {
                    if (!rawBinding || typeof rawBinding !== "object") continue;
                    const binding = { ...(rawBinding as Record<string, unknown>) };
                    const nodeId = typeof binding.nodeId === "string" ? binding.nodeId : "";
                    if (nodeId) {
                        const mapped = idMap.get(nodeId);
                        if (!mapped) {
                            noteUnresolved(node, "的生成引用绑定来自选区外，已移除");
                            continue;
                        }
                        binding.nodeId = mapped;
                    }
                    kept.push(binding);
                }
                // 删除绑定后保持展示顺序连续，角色与资源身份仍按原绑定保留。
                kept.forEach((binding, index) => {
                    binding.order = index;
                });
                spec.referenceBindings = kept;
            }
            next.generationSpec = spec as CanvasNodeMetadata["generationSpec"];
        }
        return { ...draft, title: nextCopiedNodeTitle(node.title, existingTitles), metadata: next };
    });

    const nextConnections = clipboard.connections.flatMap((connection, index) => {
        const fromNodeId = idMap.get(connection.fromNodeId);
        const toNodeId = idMap.get(connection.toNodeId);
        if (!fromNodeId || !toNodeId) return [];
        return [
            {
                ...connection,
                id: `conn-${Date.now()}-${index}-${Math.random().toString(36).slice(2, 7)}`,
                fromNodeId,
                toNodeId,
            },
        ];
    });

    return { pastedNodes, nextConnections, unresolvedReferences };
}


type ClipboardUrlMedia = { kind: "image" | "video" | "share"; url: string };

/** 识别剪贴板中的单个可分享/媒体地址：仅 http(s)，文本编辑目标由调用方提前排除。 */
export function classifyClipboardUrl(text: string): ClipboardUrlMedia | null {
    const raw = (text || "").trim();
    if (!raw || /\s/.test(raw) || !/^https?:\/\//i.test(raw)) return null;
    let parsed: URL;
    try {
        parsed = new URL(raw);
    } catch {
        return null;
    }
    const path = parsed.pathname.toLowerCase();
    if (path.includes("/share/canvas/") || path.startsWith("/api/public/canvas-shares/")) return { kind: "share", url: parsed.toString() };
    if (/\.(png|jpe?g|webp|gif|avif)$/.test(path)) return { kind: "image", url: parsed.toString() };
    if (/\.(mp4|webm|mov|m4v)$/.test(path)) return { kind: "video", url: parsed.toString() };
    return null;
}
