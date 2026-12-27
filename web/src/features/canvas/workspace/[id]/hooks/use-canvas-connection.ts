import type { PointerEvent } from "react";
import type { CanvasEditor } from "@/features/canvas/editor/canvas-editor";
import type { PendingConnectionCreate } from "@/features/canvas/connection/draft";
import { applyCanvasConnectionDraft } from "@/features/canvas/viewport/live";
import { latchCanvasConnectionApproach } from "@/features/canvas/lib/canvas-connection-tilt";
import { CanvasNodeType, type ConnectionHandle, type Position } from "@/shared/types/canvas";
import { getGenerationCount } from "../../canvas-generation-task-sync";
import { createCanvasNode } from "../../utils/canvas-node-helpers";
import type { CanvasPageState } from "./use-canvas-page-state";

type Host = Pick<CanvasPageState, "message" | "effectiveConfig" | "containerRef" | "viewportRef" | "setConnectingParams" | "setConnectionTargetNodeId" | "setConnectionApproach" | "setPendingConnectionCreate" | "setSelectedConnectionId" | "setContextMenu" | "setDialogNodeId">;

/** 只适配 DOM 命中、帧调度和菜单。指针草稿始终属于当前编辑器。 */
export function useCanvasConnection(page: Host, editor: CanvasEditor, screenToCanvas: (x: number, y: number) => Position) {
    const { effectiveConfig: config, containerRef, viewportRef } = page;
    const handleConnectStart = (event: PointerEvent, nodeId: string, handleType: ConnectionHandle["handleType"]) => {
        event.stopPropagation();
        if (!event.isPrimary || event.button !== 0) return;
        event.preventDefault();
        const { currentTarget, pointerId } = event;
        const connection = { nodeId, handleType };
        let lastTarget: string | null = null;
        const started = editor.connection.begin(connection, { x: event.clientX, y: event.clientY, pointerId }, {
            point({ x, y }) {
                const element = document.elementFromPoint(x, y);
                const body = element?.closest<HTMLElement>("[data-node-id]")?.dataset.nodeId;
                const blocked = !element || !containerRef.current?.contains(element) || Boolean(element.closest("[data-canvas-no-zoom], [role='dialog']"));
                return { world: screenToCanvas(x, y), scale: viewportRef.current.k, body, blocked };
            },
            frame(callback) {
                const id = requestAnimationFrame(callback);
                return () => cancelAnimationFrame(id);
            },
            preview(world, targetNodeId) {
                if (lastTarget !== targetNodeId) {
                    lastTarget = targetNodeId;
                    page.setConnectionTargetNodeId(targetNodeId);
                    page.setConnectionApproach((prev) => latchCanvasConnectionApproach(prev, targetNodeId, world));
                }
                applyCanvasConnectionDraft(containerRef.current, { ...connection, worldX: world.x, worldY: world.y, targetNodeId });
            },
            release() { if (currentTarget.hasPointerCapture(pointerId)) currentTarget.releasePointerCapture(pointerId); },
            clear() {
                page.setConnectingParams(null);
                page.setConnectionTargetNodeId(null);
                page.setConnectionApproach(null);
                page.setPendingConnectionCreate(null);
                applyCanvasConnectionDraft(containerRef.current, null);
            },
            menu: page.setPendingConnectionCreate,
            warning: (reason) => page.message.warning(reason),
        });
        if (!started) return;
        currentTarget.setPointerCapture(pointerId);
        page.setConnectingParams(connection);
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
        if (![CanvasNodeType.Text, CanvasNodeType.Audio, CanvasNodeType.Director].includes(type)) page.setDialogNodeId(node.id);
    };
    const connectionDisabledReason = (type: CanvasNodeType, pending: PendingConnectionCreate) => editor.connection.reason(pending.connection, candidate(type, pending, "__candidate__"));
    return { handleConnectStart, createConnectedNode, connectionDisabledReason };
}
