import { isolateCopiedNodeMetadata, nextCopiedNodeTitle, prepareCanvasNodeForClipboard } from "@/features/canvas/lib/canvas-node-copy";
import { CONFIG_REFERENCE_PATTERN } from "@/features/canvas/lib/canvas-prompt-tokens";
import { getCanvasHiddenNodeIds } from "@/features/canvas/lib/canvas-selection";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type CanvasNodeMetadata, type Position } from "@/shared/types/canvas";

export type CanvasClipboard = {
    token: string;
    nodes: CanvasNodeData[];
    connections: CanvasConnection[];
};

export const CANVAS_CLIPBOARD_TYPE = "application/x-mfncanvas-nodes";
const CANVAS_CLIPBOARD_TEXT_MARKER_PREFIX = "mfncanvas-clipboard:";
export const CANVAS_CLIPBOARD_MAX_ITEMS = 500;

/** 生成写入系统剪贴板纯文本通道的不透明节点复制标记（兼容右键菜单复制后按 ⌘V）。 */
export function formatCanvasClipboardMarker(token: string) {
    return `${CANVAS_CLIPBOARD_TEXT_MARKER_PREFIX}${token}`;
}

/** 从系统剪贴板提取画布内部复制 token；外部截图或普通文字返回 null。 */
export function parseCanvasClipboardToken(data: Pick<DataTransfer, "getData">): string | null {
    const customToken = data.getData(CANVAS_CLIPBOARD_TYPE).trim();
    if (customToken) return customToken;
    const plain = data.getData("text/plain").trim();
    if (plain.startsWith(CANVAS_CLIPBOARD_TEXT_MARKER_PREFIX)) {
        const token = plain.slice(CANVAS_CLIPBOARD_TEXT_MARKER_PREFIX.length).trim();
        if (token) return token;
    }
    return null;
}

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

/** 从选中节点（含分组子节点）构建剪贴板数据；保留持久化媒体，剥离任务/版本/草稿/编辑蒙版。 */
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

type PastedCanvasTargetContext = {
    nodes?: ReadonlyArray<CanvasNodeData>;
    connections?: ReadonlyArray<CanvasConnection>;
};

/** 把剪贴板节点重新映射到目标位置并生成新的节点/连线。 */
type PastedCanvasNodesResult = {
    pastedNodes: CanvasNodeData[];
    nextConnections: CanvasConnection[];
    /** 选区外且目标画布也不存在的悬空绑定已剥离并列出原因，禁止粘回旧画布节点 ID。 */
    unresolvedReferences: string[];
};

/**
 * 把剪贴板节点重新映射到目标位置并生成新的节点/连线：
 * - 完整保留已持久化媒体内容（不把图片/视频/音频清空为空节点）；
 * - 闭包内引用映射为新 ID；同画布中仍存在的上游参考节点保留引用并恢复入边；跨画布缺失节点明确剥离并提示；
 * - 标题按目标画布已有节点 + 本批已分配标题严格递增 `_copyN`，`copiedFromNodeId` 始终指向源节点 ID。
 */
export function buildPastedCanvasNodes(
    clipboard: CanvasClipboard,
    center: Position,
    targetCanvas?: PastedCanvasTargetContext,
): PastedCanvasNodesResult {
    if (clipboard.nodes.length + clipboard.connections.length > CANVAS_CLIPBOARD_MAX_ITEMS) {
        return { pastedNodes: [], nextConnections: [], unresolvedReferences: [`待粘贴内容超过 ${CANVAS_CLIPBOARD_MAX_ITEMS} 条，请拆小选区后重试`] };
    }
    if (!clipboard.nodes.length) return { pastedNodes: [], nextConnections: [], unresolvedReferences: [] };
    // 排除 Stack 与折叠组内部保留历史远端坐标的隐藏成员，仅按可见顶层节点计算包围盒中心偏移 (dx, dy)。
    const hiddenClipboardIds = getCanvasHiddenNodeIds(clipboard.nodes);
    const visibleBoundsNodes = clipboard.nodes.filter((node) => !hiddenClipboardIds.has(node.id));
    const boundsSource = visibleBoundsNodes.length ? visibleBoundsNodes : clipboard.nodes;
    const bounds = boundsSource.reduce(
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
    const copiedSourceIds = new Set(clipboard.nodes.map((node) => node.id));
    const targetCanvasNodes = targetCanvas?.nodes || [];
    const targetCanvasNodeIds = new Set(targetCanvasNodes.map((node) => node.id));
    const reservedTitles = new Set<string>([
        ...targetCanvasNodes.map((node) => node.title),
        ...clipboard.nodes.map((node) => node.title),
    ]);
    const mappedIds = new Set(idMap.values());
    // 优先使用闭包内新 ID；若引用指向当前目标画布上真实存在的上游节点（同画布粘贴），保留原引用。
    const resolveMappedRef = (reference: string, allowTargetCanvas = true) => {
        if (mappedIds.has(reference)) return reference;
        const innerMapped = idMap.get(reference);
        if (innerMapped) return innerMapped;
        if (allowTargetCanvas && targetCanvasNodeIds.has(reference)) return reference;
        return undefined;
    };
    const unresolvedReferences: string[] = [];
    const noteUnresolved = (node: CanvasNodeData, detail: string) => {
        const message = `节点「${node.title || node.id}」${detail}`;
        if (!unresolvedReferences.includes(message)) unresolvedReferences.push(message);
    };

    const pastedNodes = clipboard.nodes.map((node) => {
        const id = idMap.get(node.id)!;
        const title = nextCopiedNodeTitle(node.title, reservedTitles);
        reservedTitles.add(title);
        const position = { x: node.position.x + dx, y: node.position.y + dy };
        // 传入源节点 `node` 而非改过 ID 的副本，确保 `copiedFromNodeId` 始终指向源节点且保留持久化媒体。
        const isolated = node.metadata ? isolateCopiedNodeMetadata(node, idMap, { stripEditMask: true }) : undefined;
        if (!isolated) return { ...node, id, title, position, metadata: undefined };
        const next: CanvasNodeMetadata = { ...isolated };
        delete next.inputSnapshot;
        delete next.deliveryReceipt;
        delete next.previewContent;
        const isMediaNode =
            node.type === CanvasNodeType.Image ||
            node.type === CanvasNodeType.Panorama ||
            node.type === CanvasNodeType.MediaConversion ||
            node.type === CanvasNodeType.Video ||
            node.type === CanvasNodeType.Audio;
        if (isMediaNode && !next.storageKey && typeof next.content === "string" && next.content.startsWith("blob:")) {
            delete next.content;
            next.status = "idle";
            if (node.type === CanvasNodeType.MediaConversion && next.mediaConversion) {
                next.mediaConversion = { ...next.mediaConversion, status: "idle", errorMessage: undefined };
            }
        }
        // 清理预处理节点中携带瞬态 blob: 的结果或过时状态，避免跨画布粘贴产生裂图。
        if (node.type === CanvasNodeType.MediaConversion && next.mediaConversion) {
            const conv = next.mediaConversion as Record<string, unknown>;
            if (typeof conv.resultUrl === "string" && conv.resultUrl.startsWith("blob:")) {
                delete conv.resultUrl;
            }
            if (!next.storageKey && !next.content && next.mediaConversion.status === "completed") {
                next.mediaConversion = { ...next.mediaConversion, status: "idle" };
            }
        }
        for (const key of ["groupId", "firstFrameNodeId", "lastFrameNodeId", "referenceAudioNodeId"] as const) {
            const reference = next[key];
            if (!reference) continue;
            // groupId 只在复制闭包内重映射，避免把独立粘贴的节点强行塞回原分组框造成位置错乱。
            const mapped = resolveMappedRef(reference, key !== "groupId");
            if (mapped) (next as Record<string, unknown>)[key] = mapped;
            else {
                delete (next as Record<string, unknown>)[key];
                if (key === "firstFrameNodeId") delete next.firstFrameSlotId;
                if (key === "lastFrameNodeId") delete next.lastFrameSlotId;
                if (key === "referenceAudioNodeId") delete next.referenceAudioSlot;
                const label: Record<typeof key, string> = {
                    groupId: "所属分组",
                    firstFrameNodeId: "首帧引用",
                    lastFrameNodeId: "尾帧引用",
                    referenceAudioNodeId: "参考音频引用",
                };
                noteUnresolved(node, `的${label[key]}来自选区外，已移除`);
            }
        }
        // P1-29：按 idMap 重映射或清理音频多角色配音绑定中的旧节点引用，杜绝跨画布粘贴遗留幽灵 ID。
        if (Array.isArray(next.audioVoiceBindings) && next.audioVoiceBindings.length > 0) {
            const remappedBindings: Array<{ characterNodeId: string; audioNodeId: string }> = [];
            let droppedBindings = 0;
            for (const binding of next.audioVoiceBindings) {
                if (!binding) continue;
                const mappedChar = resolveMappedRef(binding.characterNodeId, true);
                const mappedAudio = resolveMappedRef(binding.audioNodeId, true);
                if (mappedChar && mappedAudio) {
                    remappedBindings.push({ characterNodeId: mappedChar, audioNodeId: mappedAudio });
                } else {
                    droppedBindings += 1;
                }
            }
            if (remappedBindings.length > 0) next.audioVoiceBindings = remappedBindings;
            else delete next.audioVoiceBindings;
            if (droppedBindings > 0) {
                noteUnresolved(node, "的角色音色绑定指向选区外节点，已移除");
            }
        }
        // P1-29：重映射或清理 3D 导演台项目中的上游画布节点引用。
        if (next.directorProject && typeof next.directorProject === "object") {
            const remappedDirector = remapDirectorProjectNodeRefs(next.directorProject, (refId) => resolveMappedRef(refId, true));
            next.directorProject = remappedDirector.value;
            if (remappedDirector.removedCount > 0) {
                noteUnresolved(node, "的 3D 导演台场景引用来自选区外，已清理");
            }
        }
        const composerContent = next.composerContent;
        if (typeof composerContent === "string" && composerContent) {
            next.composerContent = composerContent
                .replace(CONFIG_REFERENCE_PATTERN, (_, referenceId: string) => {
                    const mapped = resolveMappedRef(referenceId, true);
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
                        const mapped = resolveMappedRef(nodeId, true);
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
        return { ...node, id, title, position, metadata: next };
    });

    const nextConnections: CanvasConnection[] = clipboard.connections.flatMap((connection, index) => {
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

    // 同画布粘贴时：若原节点挂有未参与复制的上游参考入边且上游仍在当前画布中，为副本补挂同一入边。
    if (targetCanvas?.connections?.length && targetCanvasNodeIds.size) {
        const edgeKeys = new Set(nextConnections.map((edge) => `${edge.fromNodeId}->${edge.toNodeId}`));
        targetCanvas.connections.forEach((connection, index) => {
            if (!copiedSourceIds.has(connection.toNodeId) || copiedSourceIds.has(connection.fromNodeId)) return;
            if (!targetCanvasNodeIds.has(connection.fromNodeId)) return;
            const toNodeId = idMap.get(connection.toNodeId);
            if (!toNodeId) return;
            const edgeKey = `${connection.fromNodeId}->${toNodeId}`;
            if (edgeKeys.has(edgeKey)) return;
            edgeKeys.add(edgeKey);
            nextConnections.push({
                ...connection,
                id: `conn-${Date.now()}-ext-${index}-${Math.random().toString(36).slice(2, 7)}`,
                toNodeId,
            });
        });
    }

    return { pastedNodes, nextConnections, unresolvedReferences };
}

const DIRECTOR_NODE_REF_KEYS = new Set(["sourceNodeId", "panoramaNodeId", "backdropNodeId", "nodeId"]);

/** 递归重映射或清理 3D 导演台项目中的画布节点 ID 引用。 */
function remapDirectorProjectNodeRefs(
    raw: unknown,
    resolveRef: (nodeId: string) => string | undefined,
): { value: unknown; removedCount: number } {
    let removedCount = 0;
    const visit = (value: unknown): unknown => {
        if (Array.isArray(value)) return value.map(visit);
        if (!value || typeof value !== "object") return value;
        const next: Record<string, unknown> = {};
        for (const [key, entry] of Object.entries(value as Record<string, unknown>)) {
            if (DIRECTOR_NODE_REF_KEYS.has(key) && typeof entry === "string" && entry.trim()) {
                const mapped = resolveRef(entry.trim());
                if (mapped) {
                    next[key] = mapped;
                } else {
                    removedCount += 1;
                }
                continue;
            }
            next[key] = visit(entry);
        }
        return next;
    };
    return { value: visit(structuredClone(raw)), removedCount };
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
