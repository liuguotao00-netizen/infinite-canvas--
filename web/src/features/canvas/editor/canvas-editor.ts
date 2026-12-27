import { nanoid } from "nanoid";
import type { CanvasNodeData, CanvasNodeMetadata, CanvasSelectionStrategy } from "@/shared/types/canvas";
import { InteractionCoordinator } from "../interaction/coordinator";
import { ViewportController, type ViewportPorts } from "../viewport/controller";
import { ConnectionController } from "../connection/controller";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import { selectNodes, type EditorDocument, type EditorSelection } from "./document";
import { createEditorHistory, type EditorHistoryPorts } from "./history";
import { nodeMediaTools } from "./media-tools";
import { deliveryOutputAlreadyExists, stampDerivedDeliveryReceipts } from "../generation/domain/delivery-receipt";
import { planNodeDeletion, setNodeLocks } from "./node-commands";
import { CanvasToolRegistry } from "./tool-registry";

export type CanvasEditorPorts = {
    viewport?: ViewportPorts;
    config?(): AiConfig;
    document: EditorDocument;
    selection: EditorSelection;
    history: EditorHistoryPorts;
    preview?(node: CanvasNodeData): void;
    settings?(node: CanvasNodeData): void;
};

/** 每个打开的项目独立装配，命令运行时读取唯一文档；宿主负责订阅历史及 UI 副作用。 */
export class CanvasEditor {
    private closed = false;
    readonly interaction = new InteractionCoordinator(() => !this.closed && Boolean(this.document.read()));

    /** 先关闭写入，再撤销手势；清理回调即使同步尝试提交也不能穿透旧会话。 */
    dispose() {
        this.closed = true;
        this.interaction.cancel();
    }

    /**
     * 删除命令的唯一实现：按锁定与批次/组规则计算删除闭包，成功提交后清理选区并返回实际删除集合。
     * 失败返回 null；UI 只能按返回集合清理关联浮层，禁止提前清理。
     */
    deleteNodes(ids: Iterable<string> = this.selection.read()): ReadonlySet<string> | null {
        const project = this.document.read();
        if (!project || this.closed || this.ports.history.paused()) return null;
        const targets = new Set(ids);
        if (!targets.size) return null;
        const patch = planNodeDeletion(project, targets);
        if (!patch) return null;
        const result = this.document.commit(patch, { origin: { kind: "local-structure", entry: "delete" } });
        if (!result) return null;
        const remaining = new Set(result.change.after.nodes.map((node) => node.id));
        const deleted = new Set(project.nodes.filter((node) => !remaining.has(node.id)).map((node) => node.id));
        if (!deleted.size) return null;
        selectNodes(result.change.after, this.selection, this.selection.read(), "replace");
        return deleted;
    }

    /**
     * 原件派生结果必须仍指向同一未锁定来源，节点与关联边共用一次提交。
     * 默认每条边从原件指向每个子节点；提供 edges 时按显式拓扑提交（仍限定在原件与子节点集合内）。
     */
    appendDerived(source: CanvasNodeData, children: CanvasNodeData[], edges?: Array<{ fromId: string; toId: string }>) {
        const project = this.document.read();
        const current = project?.nodes.find((node) => node.id === source.id);
        if (!project || !current || current.type !== source.type || !children.length || !nodeMediaTools(current).editable) return false;
        if (current.metadata?.storageKey !== source.metadata?.storageKey || (!current.metadata?.storageKey && current.metadata?.content !== source.metadata?.content)) return false;
        const stamped = stampDerivedDeliveryReceipts(current, children);
        const existingReceipts = project.nodes.filter((node) => node.id !== source.id);
        // 同一物化输出/交付意图已写入时核对目标并跳过，避免重复追加节点或连线。
        const pending = stamped.filter((child) => !deliveryOutputAlreadyExists(existingReceipts, child.metadata?.deliveryReceipt));
        if (!pending.length) return true;
        const ids = new Set(project.nodes.map((node) => node.id));
        const allowed = new Set([source.id]);
        for (const child of pending) {
            if (!child.id || ids.has(child.id) || allowed.has(child.id)) return false;
            ids.add(child.id);
            allowed.add(child.id);
        }
        const connectors = (edges ?? stamped.map((child) => ({ fromId: source.id, toId: child.id }))).filter((edge) => allowed.has(edge.toId) || edge.toId === source.id);
        if (!connectors.length || connectors.some((edge) => !allowed.has(edge.fromId) || !allowed.has(edge.toId) || edge.fromId === edge.toId)) return false;
        return Boolean(this.document.commit({
            nodes: [...project.nodes, ...pending],
            connections: [...project.connections, ...connectors.map((edge) => ({ id: nanoid(), fromNodeId: edge.fromId, toNodeId: edge.toId }))],
        }, { origin: { kind: "local-structure", entry: "other", label: "派生媒体" } }));
    }

    /**
     * 幂等派生提交：同一稳定根节点重复写入只补齐/更新缺失层并保留已有位置与可见性。
     * 仅允许更新属于该根节点（isBatchRoot 或 batchRootId === 根节点）的子层，不覆盖其他节点；
     * 已存在的连线不会重复追加，恢复/重试不会生成第二组节点。
     */
    upsertDerived(source: CanvasNodeData, children: CanvasNodeData[], edges?: Array<{ fromId: string; toId: string }>) {
        const project = this.document.read();
        const current = project?.nodes.find((node) => node.id === source.id);
        if (!project || !current || current.type !== source.type || !children.length || !nodeMediaTools(current).editable) return false;
        if (current.metadata?.storageKey !== source.metadata?.storageKey || (!current.metadata?.storageKey && current.metadata?.content !== source.metadata?.content)) return false;
        const rootId = (children.find((child) => child.metadata?.batchRootId)?.metadata?.batchRootId || children.find((child) => child.metadata?.isBatchRoot)?.id || "").trim();
        if (!rootId) return false;
        const allowed = new Set([source.id, rootId]);
        const existing = new Map(project.nodes.map((node) => [node.id, node]));
        for (const child of children) {
            if (!child.id || child.id === source.id) return false;
            if (child.id === rootId) {
                if (!child.metadata?.isBatchRoot) return false;
            } else {
                if (child.metadata?.batchRootId !== rootId) return false;
                allowed.add(child.id);
            }
            const previous = existing.get(child.id);
            if (!previous) continue;
            const owned = child.id === rootId
                ? Boolean(previous.metadata?.isBatchRoot) || previous.metadata?.batchRootId === rootId
                : previous.metadata?.batchRootId === rootId;
            if (!owned) return false;
        }
        const incomingById = new Map(children.map((child) => [child.id, child]));
        let changed = false;
        const nodes = project.nodes.map((node) => {
            const incoming = incomingById.get(node.id);
            if (!incoming) return node;
            const previousGroup = node.metadata?.imageLayerGroup;
            const nextGroup = incoming.metadata?.imageLayerGroup;
            const mergedGroup = previousGroup && nextGroup
                ? {
                      ...nextGroup,
                      layers: nextGroup.layers.map((layer) => {
                          const previous = previousGroup.layers.find((item) => item.nodeId === layer.nodeId);
                          return previous ? { ...layer, x: previous.x, y: previous.y, visible: previous.visible } : layer;
                      }),
                  }
                : nextGroup;
            const metadata: CanvasNodeMetadata = {
                ...node.metadata,
                ...incoming.metadata,
                ...(mergedGroup ? { imageLayerGroup: mergedGroup } : {}),
                ...(incoming.metadata?.status === "success" ? { errorDetails: undefined } : {}),
            };
            const merged = { ...incoming, title: node.title || incoming.title, position: node.position, metadata };
            if (JSON.stringify(merged) === JSON.stringify(node)) return node;
            changed = true;
            return merged;
        });
        for (const child of children) {
            if (!existing.has(child.id)) {
                nodes.push(child);
                changed = true;
            }
        }
        const connectors = edges ?? children.filter((child) => child.id !== rootId).map((child) => ({ fromId: rootId, toId: child.id }));
        if (!connectors.length || connectors.some((edge) => !allowed.has(edge.fromId) || !allowed.has(edge.toId) || edge.fromId === edge.toId)) return false;
        const connections = [...project.connections];
        const seen = new Set(project.connections.map((connection) => `${connection.fromNodeId}->${connection.toNodeId}`));
        for (const edge of connectors) {
            const key = `${edge.fromId}->${edge.toId}`;
            if (seen.has(key)) continue;
            seen.add(key);
            connections.push({ id: nanoid(), fromNodeId: edge.fromId, toNodeId: edge.toId });
            changed = true;
        }
        if (!changed) return true;
        return Boolean(this.document.commit({ nodes, connections }, { origin: { kind: "local-structure", entry: "other", label: "图层结果恢复" } }));
    }

    /**
     * 派生媒体元数据缓存回写（波形、时长等）：只做字段更新，不替换原件也不进入作者历史。
     * 调用方传入原件身份时先校验身份，避免异步解码结果写回已换源的节点。
     */
    patchNodeMetadata(nodeId: string, patch: Partial<CanvasNodeMetadata>, options?: { requireSource?: { storageKey?: string; content?: string } }): boolean {
        const project = this.document.read();
        const current = project?.nodes.find((node) => node.id === nodeId);
        if (!project || !current) return false;
        const source = options?.requireSource;
        if (source && (current.metadata?.storageKey !== source.storageKey || current.metadata?.content !== source.content)) return false;
        const entries = Object.entries(patch).filter(([key, value]) => !Object.is((current.metadata as Record<string, unknown> | undefined)?.[key], value));
        if (!entries.length) return false;
        const nodes = project.nodes.map((node) =>
            node.id === nodeId ? { ...node, metadata: { ...node.metadata, ...Object.fromEntries(entries) } } : node,
        );
        return Boolean(this.document.commit({ nodes }, { origin: { kind: "asset-repair" }, skipMediaBinding: true }));
    }
    readonly viewport: ViewportController;
    readonly connection: ConnectionController;
    readonly tools: CanvasToolRegistry;
    readonly history: ReturnType<typeof createEditorHistory>;
    private readonly document: EditorDocument;
    private readonly selection: EditorSelection;
    private readonly ports: CanvasEditorPorts;

    constructor(readonly projectId: string, ports: CanvasEditorPorts) {
        this.ports = ports;
        const read = () => {
            if (this.closed) return;
            const current = ports.document.read();
            return current?.id === projectId ? current : undefined;
        };
        const document: EditorDocument = { read, commit: (patch, options) => read() ? ports.document.commit(patch, options) : null };
        this.document = document;
        const view = ports.viewport;
        this.viewport = new ViewportController(this.interaction, view ? {
            ...view,
            commit: (next) => { if (read()) view.commit(next); },
        } : {
            read: () => read()?.viewport ?? { x: 0, y: 0, k: 1 },
            commit: (viewport) => document.commit({ viewport }, { origin: { kind: "local-structure", entry: "other" } }),
        });
        this.connection = new ConnectionController(document, this.interaction, ports.config);
        this.selection = ports.selection;
        const history = this.history = createEditorHistory(projectId, document, ports.history);
        const tools = this.tools = new CanvasToolRegistry((ids) => {
            const project = read();
            return project ? { project, ids: ids ?? ports.selection.read() } : null;
        });
        tools.register("selectAll", ({ project }) => () => {
            selectNodes(project, ports.selection, "all", "replace");
            return { ok: true };
        }, { definition: { title: "全选", category: "selection", shortcut: "Mod+A" }, presentation: { label: "全选", priority: 10 }, layout: { group: "selection", order: 10 } });
        tools.register("clearSelection", () => () => ({ ok: this.select([]) }), { definition: { title: "取消选择", category: "selection", shortcut: "Escape" }, presentation: { label: "取消选择", priority: 20 }, layout: { group: "selection", order: 20 } });
        for (const direction of ["undo", "redo"] as const) {
            tools.register(direction, () => {
                const available = direction === "undo" ? history.canUndo() : history.canRedo();
                return available && !ports.history.paused() ? () => ({ ok: history.apply(direction) }) : null;
            }, {
                definition: { title: direction === "undo" ? "撤销" : "重做", category: "history", shortcut: direction === "undo" ? "Mod+Z" : "Mod+Shift+Z" },
                presentation: { label: direction === "undo" ? "撤销" : "重做", priority: direction === "undo" ? 1 : 2 },
                layout: { group: "history", order: direction === "undo" ? 10 : 20 },
            });
        }
        for (const action of ["lock", "unlock"] as const) {
            tools.register(action, ({ project, ids }) => {
                const locked = action === "lock";
                if (ports.history.paused() || !project.nodes.some((node) => ids.has(node.id) && Boolean(node.metadata?.locked) !== locked)) return null;
                return () => ({ ok: Boolean(document.commit({ nodes: setNodeLocks(project.nodes, ids, locked) }, { origin: { kind: "local-structure", label: action } })) });
            }, {
                definition: { title: action === "lock" ? "锁定节点" : "解锁节点", category: "edit" },
                presentation: { label: action === "lock" ? "锁定" : "解锁", priority: 30 },
                layout: { group: "edit", order: action === "lock" ? 20 : 30 },
            });
        }
        tools.register("delete", ({ project, ids }) => {
            if (!ids.size || ports.history.paused()) return null;
            const patch = planNodeDeletion(project, ids);
            if (!patch) return null;
            return () => {
                const deleted = this.deleteNodes(ids);
                return deleted ? { ok: true, deletedNodeIds: deleted } : { ok: false };
            };
        }, { definition: { title: "删除选中", category: "edit", shortcut: "Delete" }, presentation: { label: "删除", priority: 40 }, layout: { group: "edit", order: 40 } });
        for (const action of ["preview", "settings"] as const) {
            const handler = ports[action];
            if (!handler) continue;
            tools.register(action, ({ project, ids }) => {
                if (ids.size !== 1) return null;
                const node = project.nodes.find((item) => ids.has(item.id));
                if (!node) return null;
                const media = nodeMediaTools(node);
                if (!media[action] || (action === "settings" && !media.editable)) return null;
                return () => { handler(node); return { ok: true }; };
            }, {
                definition: { title: action === "preview" ? "全屏预览" : "节点设置", category: "view" },
                presentation: { label: action === "preview" ? "预览" : "设置", priority: action === "preview" ? 10 : 20 },
                layout: { group: "view", order: action === "preview" ? 10 : 20 },
            });
        }
    }

    /** 选择不写入文档。支持替换、追加、反选和减选。 */
    select(ids: Iterable<string>, strategy: CanvasSelectionStrategy = "replace") {
        const project = this.document.read();
        if (!project) return false;
        selectNodes(project, this.selection, ids, strategy);
        return true;
    }
}
