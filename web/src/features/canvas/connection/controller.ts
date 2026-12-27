import { nanoid } from "nanoid";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import type { CanvasNodeData, ConnectionHandle, Position } from "@/shared/types/canvas";
import type { EditorDocument } from "../editor/document";
import type { InteractionCoordinator, PointerSample } from "../interaction/coordinator";
import { connectionPolicy } from "./policy";
import { hitConnection, placeConnectedNode, type DropPoint, type PendingConnectionCreate } from "./draft";

type DraftPorts = {
    point(client: Position): DropPoint;
    preview(world: Position, target: string | null): void;
    frame(callback: () => void): () => void;
    menu(pending: PendingConnectionCreate): void;
    warning(reason: string): void;
    clear(): void;
    release(): void;
};

/** 文档端口只读实时项目。放手与菜单点击均重新判定，创建节点和边一次提交。 */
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

    create(pending: PendingConnectionCreate, node: CanvasNodeData) {
        if (this.pending !== pending) return "创建菜单已关闭";
        const source = this.document.read()?.nodes.find((item) => item.id === pending.connection.nodeId);
        const reason = source ? this.connect(pending.connection, placeConnectedNode(node, source, pending)) : "连线节点已不存在";
        this.close(pending);
        return reason;
    }
    close(pending: PendingConnectionCreate) {
        if (pending === this.pending && this.interaction.current?.kind === "connection-menu") this.interaction.cancel();
    }

    begin(handle: ConnectionHandle, start: PointerSample, ports: DraftPorts) {
        let latest = start;
        let stop: (() => void) | undefined;
        const hit = (point: DropPoint) => {
            const nodes = this.document.read()?.nodes ?? [];
            const hidden = new Set(nodes.filter((n) => !n.metadata?.imageBatchExpanded).map((n) => n.id));
            return hitConnection(nodes.filter((n) => !n.metadata?.batchRootId || !hidden.has(n.metadata.batchRootId)), handle, point);
        };
        const lease = this.interaction.begin("connection", start.pointerId, {
            move: (p) => {
                latest = p;
                stop ??= ports.frame(() => {
                    stop = undefined;
                    if (!lease?.active()) return;
                    const point = ports.point(latest);
                    const { id } = hit(point);
                    ports.preview(point.world, id && !this.reason(handle, id) ? id : null);
                });
            },
            cancel: () => { stop?.(); ports.release(); ports.clear(); },
            up: (p) => {
                if (!lease?.end()) return;
                stop?.();
                ports.release();
                const point = ports.point(p);
                const quick = Math.hypot(p.x - start.x, p.y - start.y) <= 5;
                const { id, reason } = hit(point);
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
        if (!lease) return false;
        ports.preview(ports.point(start).world, null);
        return true;
    }
}
