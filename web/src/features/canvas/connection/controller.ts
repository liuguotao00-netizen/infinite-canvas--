import { nanoid } from "nanoid";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import { type CanvasConnection, type CanvasNodeData, type ConnectionHandle, type Position } from "@/shared/types/canvas";
import { isGroupHidingChildren } from "../lib/canvas-stack";
import type { EditorDocument } from "../editor/document";
import type { InteractionCoordinator, PointerSample } from "../interaction/coordinator";
import { connectionPolicy } from "./policy";
import { hitConnection, placeConnectedNode, type DropPoint, type PendingConnectionCreate } from "./draft";

type PointerSessionPorts = {
    point(client: Position): DropPoint;
    preview(world: Position, target: string | null): void;
    frame(callback: () => void): () => void;
    warning(reason: string): void;
    clear(): void;
    release(): void;
};

type DraftPorts = PointerSessionPorts & {
    menu(pending: PendingConnectionCreate): void;
};

type ReconnectEnd = "source" | "target";

type ReconnectPlan = {
    existing: CanvasConnection;
    nextConnection: CanvasConnection;
    connections: CanvasConnection[];
};

function visibleConnectionHitNodes(nodes: readonly CanvasNodeData[]): CanvasNodeData[] {
    const collapsedBatchRoots = new Set<string>();
    const collapsedGroups = new Set<string>();
    for (const node of nodes) {
        if (node.metadata?.isBatchRoot && !node.metadata.imageBatchExpanded) collapsedBatchRoots.add(node.id);
        if (isGroupHidingChildren(node)) collapsedGroups.add(node.id);
    }
    return nodes.filter((node) => {
        if (node.metadata?.batchRootId && collapsedBatchRoots.has(node.metadata.batchRootId)) return false;
        if (node.metadata?.groupId && collapsedGroups.has(node.metadata.groupId)) return false;
        return true;
    });
}

function fixedHandleForReconnect(connection: CanvasConnection, movedEnd: ReconnectEnd): ConnectionHandle {
    return movedEnd === "source"
        ? { nodeId: connection.toNodeId, handleType: "target" }
        : { nodeId: connection.fromNodeId, handleType: "source" };
}

/** 文档端口只读实时项目。放手与菜单点击均重新判定，新建连线与端点重连共用唯一指针会话。 */
export class ConnectionController {
    constructor(private document: EditorDocument, private interaction: InteractionCoordinator, private config?: () => AiConfig) {}
    private pending?: PendingConnectionCreate;

    private plan(handle: ConnectionHandle, target: string | CanvasNodeData) {
        const project = this.document.read();
        if (!project) return "画布已关闭";
        const created = typeof target !== "string";
        if (created && project.nodes.some((node) => node.id === target.id)) return "节点已存在";
        const nodes = created ? [...project.nodes, target] : project.nodes;
        const connections = project.connections;
        const edge = connectionPolicy({ nodes, connections }, handle, created ? target.id : target, this.config?.());
        return typeof edge === "string" ? edge : { nodes, connections, edge };
    }

    private planReconnect(connectionId: string, movedEnd: ReconnectEnd, targetNodeId: string): ReconnectPlan | string {
        const project = this.document.read();
        if (!project) return "画布已关闭";
        const existing = project.connections.find((item) => item.id === connectionId);
        if (!existing) return "连线已不存在";
        const fixedHandle = fixedHandleForReconnect(existing, movedEnd);
        // 排除原边本身后复用唯一 connectionPolicy，保证重连规则与新建连线 100% 一致。
        const otherConnections = project.connections.filter((item) => item.id !== connectionId);
        const edge = connectionPolicy({ nodes: project.nodes, connections: otherConnections }, fixedHandle, targetNodeId, this.config?.());
        if (typeof edge === "string") return edge;
        const preserveOrder = edge.toNodeId === existing.toNodeId && existing.referenceOrder !== undefined;
        const nextConnection: CanvasConnection = {
            id: existing.id,
            fromNodeId: edge.fromNodeId,
            toNodeId: edge.toNodeId,
            ...(preserveOrder ? { referenceOrder: existing.referenceOrder } : {}),
        };
        const connections = project.connections.map((item) => (item.id === connectionId ? nextConnection : item));
        return { existing, nextConnection, connections };
    }

    /** 唯一指针拖拽会话核心：通吃新建连线与已有连线端点重连，零双轨指针逻辑。 */
    private startPointerSession(
        handle: ConnectionHandle,
        start: PointerSample,
        ports: PointerSessionPorts,
        callbacks: {
            canHighlightTarget: (targetId: string) => boolean;
            onDrop: (point: DropPoint, hit: { id?: string; reason?: string }, quick: boolean) => void;
        },
    ): boolean {
        let latest = start;
        let stop: (() => void) | undefined;
        const hit = (point: DropPoint) => {
            const nodes = visibleConnectionHitNodes(this.document.read()?.nodes ?? []);
            return hitConnection(nodes, handle, point);
        };
        const lease = this.interaction.begin("connection", start.pointerId, {
            move: (p) => {
                latest = p;
                stop ??= ports.frame(() => {
                    stop = undefined;
                    if (!lease?.active()) return;
                    const point = ports.point(latest);
                    const { id } = hit(point);
                    ports.preview(point.world, id && callbacks.canHighlightTarget(id) ? id : null);
                });
            },
            cancel: () => {
                stop?.();
                ports.release();
                ports.clear();
            },
            up: (p) => {
                if (!lease?.end()) return;
                stop?.();
                ports.release();
                const point = ports.point(p);
                const quick = Math.hypot(p.x - start.x, p.y - start.y) <= 5;
                callbacks.onDrop(point, hit(point), quick);
            },
        });
        if (!lease) return false;
        ports.preview(ports.point(start).world, null);
        return true;
    }

    reason(handle: ConnectionHandle, target: string | CanvasNodeData) {
        const plan = this.plan(handle, target);
        return typeof plan === "string" ? plan : "";
    }

    connect(handle: ConnectionHandle, target: string | CanvasNodeData) {
        const plan = this.plan(handle, target);
        if (typeof plan === "string") return plan;
        const connections = [...plan.connections, { id: nanoid(), ...plan.edge }];
        const patch = typeof target === "string" ? { connections } : { nodes: plan.nodes, connections };
        return this.document.commit(patch, { origin: { kind: "local-structure", entry: "connect", label: "连接节点" } }) ? "" : "连线提交失败";
    }

    /** 已有连线端点重连：原地保留 connection.id 替换该边（后端原生走 update_connection，单步 Undo 可还原）。 */
    reconnect(connectionId: string, movedEnd: ReconnectEnd, targetNodeId: string): string {
        const plan = this.planReconnect(connectionId, movedEnd, targetNodeId);
        if (typeof plan === "string") return plan;
        if (
            plan.existing.fromNodeId === plan.nextConnection.fromNodeId &&
            plan.existing.toNodeId === plan.nextConnection.toNodeId
        ) {
            return "";
        }
        return this.document.commit(
            { connections: plan.connections },
            { origin: { kind: "local-structure", entry: "connect", label: "重连节点" } },
        )
            ? ""
            : "连线提交失败";
    }

    create(pending: PendingConnectionCreate, node: CanvasNodeData) {
        if (this.pending !== pending) return "创建菜单已关闭";
        const project = this.document.read();
        const source = project?.nodes.find((item) => item.id === pending.connection.nodeId);
        const reason = source
            ? this.connect(pending.connection, placeConnectedNode(node, source, pending, project?.nodes))
            : "连线节点已不存在";
        this.close(pending);
        return reason;
    }

    close(pending: PendingConnectionCreate) {
        if (pending === this.pending && this.interaction.current?.kind === "connection-menu") this.interaction.cancel();
    }

    begin(handle: ConnectionHandle, start: PointerSample, ports: DraftPorts) {
        return this.startPointerSession(handle, start, ports, {
            canHighlightTarget: (id) => !this.reason(handle, id),
            onDrop: (point, { id, reason }, quick) => {
                if (reason || (id && (!quick || id !== handle.nodeId))) {
                    ports.clear();
                    const error = reason || this.connect(handle, id!);
                    if (error) ports.warning(error);
                    return;
                }
                if (!this.interaction.begin("connection-menu", null, { cancel: () => { this.pending = undefined; ports.clear(); } })) return ports.clear();
                this.pending = { connection: handle, position: point.world, quick };
                ports.preview(point.world, null);
                ports.menu(this.pending);
            },
        });
    }

    /** 拖拽已有连线的源端或目标端改接其他节点；落空白或原端静默弹回，落非法目标告警弹回，绝不误删原边。 */
    beginReconnect(
        connectionId: string,
        movedEnd: ReconnectEnd,
        start: PointerSample,
        ports: PointerSessionPorts,
    ): boolean {
        const existing = this.document.read()?.connections.find((item) => item.id === connectionId);
        if (!existing) return false;
        const fixedHandle = fixedHandleForReconnect(existing, movedEnd);
        const originalNodeId = movedEnd === "source" ? existing.fromNodeId : existing.toNodeId;
        return this.startPointerSession(fixedHandle, start, ports, {
            canHighlightTarget: (id) => id !== originalNodeId && typeof this.planReconnect(connectionId, movedEnd, id) !== "string",
            onDrop: (_point, { id, reason }) => {
                ports.clear();
                if (reason) {
                    ports.warning(reason);
                    return;
                }
                if (!id || id === originalNodeId) return;
                const error = this.reconnect(connectionId, movedEnd, id);
                if (error) ports.warning(error);
            },
        });
    }
}
