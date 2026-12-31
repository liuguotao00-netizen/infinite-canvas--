import type { PointerEvent } from "react";
import type { CanvasEditor } from "@/features/canvas/editor/canvas-editor";
import type { PendingConnectionCreate } from "@/features/canvas/connection/draft";
import { applyCanvasConnectionDraft } from "@/features/canvas/viewport/live";
import { latchCanvasConnectionApproach } from "@/features/canvas/lib/canvas-connection-tilt";
import { nodeSupportsBottomPanel } from "@/features/canvas/editor/node-registry";
import { CanvasNodeType, type CanvasConnection, type ConnectionHandle, type Position } from "@/shared/types/canvas";
import { getGenerationCount } from "../../canvas-generation-task-sync";
import { createCanvasNode } from "../../utils/canvas-node-helpers";
import type { CanvasPageState } from "./use-canvas-page-state";

type Host = Pick<
    CanvasPageState,
    | "message"
    | "effectiveConfig"
    | "containerRef"
    | "viewportRef"
    | "setConnectingParams"
    | "setConnectionTargetNodeId"
    | "setConnectionApproach"
    | "setPendingConnectionCreate"
    | "setSelectedConnectionId"
    | "setContextMenu"
    | "setDialogNodeId"
>;

/** 只适配 DOM 命中、帧调度和菜单。新建连线与端点重连共用同一指针端口工厂。 */
export function useCanvasConnection(page: Host, editor: CanvasEditor, screenToCanvas: (x: number, y: number) => Position) {
    const { effectiveConfig: config, containerRef, viewportRef } = page;

    const createPointerPorts = (anchorHandle: ConnectionHandle, captureTarget: Element, pointerId: number) => {
        let lastTarget: string | null = null;
        return {
            point({ x, y }: Position) {
                const element = document.elementFromPoint(x, y);
                const body = element?.closest<HTMLElement>("[data-node-id]")?.dataset.nodeId;
                const blocked = !element || !containerRef.current?.contains(element) || Boolean(element.closest("[data-canvas-no-zoom], [role='dialog']"));
                return { world: screenToCanvas(x, y), scale: viewportRef.current.k, body, blocked };
            },
            frame(callback: () => void) {
                const id = requestAnimationFrame(callback);
                return () => cancelAnimationFrame(id);
            },
            preview(world: Position, targetNodeId: string | null) {
                if (lastTarget !== targetNodeId) {
                    lastTarget = targetNodeId;
                    page.setConnectionTargetNodeId(targetNodeId);
                    page.setConnectionApproach((prev) => latchCanvasConnectionApproach(prev, targetNodeId, world));
                }
                applyCanvasConnectionDraft(containerRef.current, { ...anchorHandle, worldX: world.x, worldY: world.y, targetNodeId });
            },
            release() {
                if (typeof captureTarget.hasPointerCapture === "function" && captureTarget.hasPointerCapture(pointerId)) {
                    captureTarget.releasePointerCapture(pointerId);
                }
            },
            clear() {
                page.setConnectingParams(null);
                page.setConnectionTargetNodeId(null);
                page.setConnectionApproach(null);
                page.setPendingConnectionCreate(null);
                applyCanvasConnectionDraft(containerRef.current, null);
            },
            warning: (reason: string) => page.message.warning(reason),
        };
    };

    const tryCapturePointer = (target: Element, pointerId: number) => {
        if (typeof target.setPointerCapture !== "function") return;
        try {
            target.setPointerCapture(pointerId);
        } catch {
            // 合成指针事件或目标已卸载时安全降级为全局 window 监听。
        }
    };

    const handleConnectStart = (event: PointerEvent, nodeId: string, handleType: ConnectionHandle["handleType"]) => {
        event.stopPropagation();
        if (!event.isPrimary || event.button !== 0) return;
        event.preventDefault();
        const { currentTarget, pointerId } = event;
        const connection: ConnectionHandle = { nodeId, handleType };
        const ports = createPointerPorts(connection, currentTarget, pointerId);
        const started = editor.connection.begin(connection, { x: event.clientX, y: event.clientY, pointerId }, {
            ...ports,
            menu: page.setPendingConnectionCreate,
        });
        if (!started) return;
        tryCapturePointer(currentTarget, pointerId);
        page.setConnectingParams(connection, null);
        page.setSelectedConnectionId(null);
        page.setContextMenu(null);
    };

    const handleReconnectStart = (event: PointerEvent, connection: CanvasConnection, movedEnd: "source" | "target") => {
        event.stopPropagation();
        if (!event.isPrimary || event.button !== 0) return;
        event.preventDefault();
        const { currentTarget, pointerId } = event;
        const captureTarget = containerRef.current ?? currentTarget;
        // 锚定端为未移动一侧端口：拖目标端固定源端，拖源端固定目标端。
        const anchorHandle: ConnectionHandle =
            movedEnd === "target"
                ? { nodeId: connection.fromNodeId, handleType: "source" }
                : { nodeId: connection.toNodeId, handleType: "target" };
        const ports = createPointerPorts(anchorHandle, captureTarget, pointerId);
        const started = editor.connection.beginReconnect(
            connection.id,
            movedEnd,
            { x: event.clientX, y: event.clientY, pointerId },
            ports,
        );
        if (!started) return;
        tryCapturePointer(captureTarget, pointerId);
        page.setConnectingParams(anchorHandle, connection.id);
        page.setSelectedConnectionId(null);
        page.setContextMenu(null);
    };

    const candidate = (type: CanvasNodeType, pending: PendingConnectionCreate, id?: string) => createCanvasNode(type, pending.position, type === CanvasNodeType.Config
        ? { model: config.imageModel || config.model, size: config.size, count: getGenerationCount(config.canvasImageCount || config.count) } : undefined, id);
    const createConnectedNode = (type: CanvasNodeType, pending: PendingConnectionCreate) => {
        const node = candidate(type, pending);
        const reason = editor.connection.create(pending, node);
        if (reason) return page.message.warning(reason);
        editor.select([node.id]);
        page.setDialogNodeId(nodeSupportsBottomPanel(type) && type !== CanvasNodeType.Text && type !== CanvasNodeType.Audio ? node.id : null);
    };
    const connectionDisabledReason = (type: CanvasNodeType, pending: PendingConnectionCreate) => editor.connection.reason(pending.connection, candidate(type, pending, "__candidate__"));
    return { handleConnectStart, handleReconnectStart, createConnectedNode, connectionDisabledReason };
}
