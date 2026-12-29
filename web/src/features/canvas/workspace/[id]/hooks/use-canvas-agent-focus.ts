import { useEffect, useRef } from "react";

import { selectCanvasProject, useCanvasStore } from "@/features/canvas";
import {
    readCanvasAgentCameraFollow,
    subscribeCanvasAgentCameraFollow,
} from "@/features/canvas/lib/canvas-agent-camera-follow";
import {
    agentCanvasFocusTargets,
    agentFocusDuration,
    canvasNodesVisibleInArea,
    interpolateCameraViewport,
    viewportForAgentNodes,
    type AgentCanvasFocus,
} from "@/features/canvas/lib/canvas-agent-focus";
import { unobscuredCanvasArea } from "@/features/canvas/viewport/geometry";
import { clearAgentCanvasEntrance, markAgentCanvasEntrance } from "@/features/canvas/lib/canvas-agent-entrance";
import { currentCanvasChangeOrigin } from "@/features/canvas/services/canvas-change-context";
import type { CanvasSpatialBounds } from "@/features/canvas/lib/canvas-spatial-index";
import type { CanvasConnection, CanvasNodeData } from "@/shared/types/canvas";
import { isHiddenBatchChild } from "../../utils/canvas-node-helpers";
import type { CanvasPageState } from "./use-canvas-page-state";
import type { ViewportController } from "@/features/canvas/viewport/controller";

const AGENT_FOCUS_COALESCE_MS = 160;
const AGENT_FOCUS_USER_IDLE_MS = 2500;
const AGENT_FOCUS_PULSE_MS = 900;
const AGENT_FOCUS_PULSE_LIMIT = 12;

type CanvasAgentFocusDeps = Pick<
    CanvasPageState,
    | "projectId"
    | "containerRef"
    | "viewportRef"
    | "nodesRef"
    | "setSelectedNodeIds"
    | "setSelectedConnectionId"
    | "setContextMenu"
    | "setDialogNodeId"
    | "setToolbarNodeId"
>;

/** Agent 镜头跟随：合并 Agent 增量差异，使用统一视口过渡飞行，并在用户手势/隐藏/卸载时立即中止。 */
export function useCanvasAgentFocus(page: CanvasAgentFocusDeps, controller: ViewportController) {
    const { projectId, containerRef, viewportRef, nodesRef, setSelectedNodeIds, setSelectedConnectionId, setContextMenu, setDialogNodeId, setToolbarNodeId } = page;
    const pendingRef = useRef<{ nodeIds: Set<string>; created: boolean } | null>(null);
    const coalesceTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const lastUserInputRef = useRef(-Infinity);
    const pulseTimersRef = useRef(new Map<HTMLElement, ReturnType<typeof setTimeout>>());
    const actionsRef = useRef({ containerRef, viewportRef, nodesRef, setSelectedNodeIds, setSelectedConnectionId, setContextMenu, setDialogNodeId, setToolbarNodeId });
    actionsRef.current = { containerRef, viewportRef, nodesRef, setSelectedNodeIds, setSelectedConnectionId, setContextMenu, setDialogNodeId, setToolbarNodeId };

    const pulseNodesRef = useRef((nodes: CanvasNodeData[]) => {
        const container = actionsRef.current.containerRef.current;
        if (!container) return;
        for (const node of nodes.slice(0, AGENT_FOCUS_PULSE_LIMIT)) {
            const escapedId = typeof CSS !== "undefined" && typeof CSS.escape === "function" ? CSS.escape(node.id) : node.id;
            const element = container.querySelector<HTMLElement>(`[data-node-id="${escapedId}"]`);
            if (!element) continue;
            const previous = pulseTimersRef.current.get(element);
            if (previous) clearTimeout(previous);
            delete element.dataset.agentFocusPulse;
            void element.offsetWidth;
            element.dataset.agentFocusPulse = "true";
            pulseTimersRef.current.set(
                element,
                setTimeout(() => {
                    delete element.dataset.agentFocusPulse;
                    pulseTimersRef.current.delete(element);
                }, AGENT_FOCUS_PULSE_MS),
            );
        }
    });

    useEffect(() => {
        const onPointer = () => {
            lastUserInputRef.current = performance.now();
        };
        const onWheel = () => {
            lastUserInputRef.current = performance.now();
        };
        const onKeyDown = (event: KeyboardEvent) => {
            const target = event.target instanceof Element ? event.target : null;
            if (target?.closest("input,textarea,select,[contenteditable='true']")) {
                if (controller.interaction.current?.kind === "agent") controller.interrupt();
            }
        };
        const onVisibility = () => {
            if (document.hidden) {
                if (coalesceTimerRef.current) clearTimeout(coalesceTimerRef.current);
                coalesceTimerRef.current = null;
                pendingRef.current = null;
                if (controller.interaction.current?.kind === "agent") controller.interrupt();
            }
        };
        window.addEventListener("pointerdown", onPointer, true);
        window.addEventListener("wheel", onWheel, true);
        window.addEventListener("keydown", onKeyDown, true);
        document.addEventListener("visibilitychange", onVisibility);
        const unsubscribeCameraFollow = subscribeCanvasAgentCameraFollow(() => {
            if (!readCanvasAgentCameraFollow() && controller.interaction.current?.kind === "agent") {
                controller.interrupt();
            }
        });
        return () => {
            unsubscribeCameraFollow();
            window.removeEventListener("pointerdown", onPointer, true);
            window.removeEventListener("wheel", onWheel, true);
            window.removeEventListener("keydown", onKeyDown, true);
            document.removeEventListener("visibilitychange", onVisibility);
        };
    }, [controller]);

    const runFocusRef = useRef<() => void>(() => undefined);
    runFocusRef.current = () => {
        coalesceTimerRef.current = null;
        const pending = pendingRef.current;
        pendingRef.current = null;
        const { containerRef: containerRefCurrent, viewportRef: viewportRefCurrent, nodesRef: nodesRefCurrent, setSelectedNodeIds: select, setSelectedConnectionId: setConn, setContextMenu: setMenu, setDialogNodeId: setDialog, setToolbarNodeId: setToolbar } = actionsRef.current;
        const container = containerRefCurrent.current;
        if (!pending || !container) return;
        const nodes = nodesRefCurrent.current;
        const targets = nodes.filter((node) => pending.nodeIds.has(node.id) && !isHiddenBatchChild(node, nodes));
        if (!targets.length) return;
        if (!readCanvasAgentCameraFollow()) {
            // 用户关闭镜头跟随时，仅轻闪提示目标节点，不移动视口且不覆盖当前选区/弹窗。
            pulseNodesRef.current(targets);
            return;
        }
        const activeElement = document.activeElement;
        const editing = activeElement instanceof HTMLElement && (activeElement.isContentEditable || activeElement.tagName === "INPUT" || activeElement.tagName === "TEXTAREA" || activeElement.tagName === "SELECT");
        const transitioning = controller.transitioning;
        const userBusy =
            document.hidden ||
            editing ||
            (controller.interaction.current && controller.interaction.current.kind !== "agent") ||
            container.dataset.canvasNodeDragging === "true" ||
            (container.dataset.canvasViewportInteracting === "true" && !transitioning) ||
            performance.now() - lastUserInputRef.current < AGENT_FOCUS_USER_IDLE_MS;
        if (userBusy) {
            pulseNodesRef.current(targets);
            return;
        }
        const rect = container.getBoundingClientRect();
        const size = { width: Math.max(1, rect.width), height: Math.max(1, rect.height) };
        const panel = container.ownerDocument.querySelector("[data-canvas-agent-panel]")?.getBoundingClientRect();
        const overlay: CanvasSpatialBounds | undefined = panel && panel.width > 0 && panel.height > 0
            ? { left: panel.left - rect.left, top: panel.top - rect.top, right: panel.right - rect.left, bottom: panel.bottom - rect.top }
            : undefined;
        const area = unobscuredCanvasArea(size, overlay);
        const current = { ...viewportRefCurrent.current };
        if (!pending.created && canvasNodesVisibleInArea(targets, current, area)) {
            pulseNodesRef.current(targets);
            return;
        }
        const target = viewportForAgentNodes(targets, current, area);
        if (!target) return;
        if (pending.created) {
            select(new Set(targets.map((node) => node.id)));
            setConn(null);
            setMenu(null);
            setDialog(null);
            setToolbar(null);
        }
        const anchor = { x: (area.left + area.right) / 2, y: (area.top + area.bottom) / 2 };
        controller.transition(target, {
            agent: true,
            duration: agentFocusDuration(current, target, size),
            interpolate: (from, to, progress) => interpolateCameraViewport(from, to, progress, anchor, size),
            onComplete: () => pulseNodesRef.current(targets),
        });
    };

    useEffect(() => {
        let previous: { nodes: CanvasNodeData[]; connections: CanvasConnection[] } | undefined = (() => {
            const project = selectCanvasProject(useCanvasStore.getState(), projectId);
            return project ? { nodes: project.nodes, connections: project.connections } : undefined;
        })();
        const unsubscribe = useCanvasStore.subscribe((state) => {
            const project = selectCanvasProject(state, projectId);
            const next = project ? { nodes: project.nodes, connections: project.connections } : undefined;
            if (!next) {
                previous = undefined;
                return;
            }
            const before = previous;
            previous = next;
            if (currentCanvasChangeOrigin().kind !== "agent") return;
            const previousNodeIds = new Set((before?.nodes || []).map((node) => node.id));
            const previousConnectionIds = new Set((before?.connections || []).map((connection) => connection.id));
            markAgentCanvasEntrance(
                next.nodes.filter((node) => !previousNodeIds.has(node.id)).map((node) => node.id),
                (next.connections || []).filter((connection) => !previousConnectionIds.has(connection.id)).map((connection) => connection.id),
            );
            const focus: AgentCanvasFocus | null = agentCanvasFocusTargets(before, next);
            if (!focus) return;
            const pending = pendingRef.current;
            if (!pending || (focus.created && !pending.created)) {
                pendingRef.current = { nodeIds: new Set(focus.nodes.map((node) => node.id)), created: focus.created };
            } else if (focus.created || !pending.created) {
                for (const node of focus.nodes) pending.nodeIds.add(node.id);
            }
            if (coalesceTimerRef.current) clearTimeout(coalesceTimerRef.current);
            coalesceTimerRef.current = setTimeout(() => runFocusRef.current(), AGENT_FOCUS_COALESCE_MS);
        });
        return () => {
            unsubscribe();
            if (coalesceTimerRef.current) clearTimeout(coalesceTimerRef.current);
            coalesceTimerRef.current = null;
            pendingRef.current = null;
            if (controller.interaction.current?.kind === "agent") controller.interrupt();
            clearAgentCanvasEntrance();
            for (const [element, timer] of pulseTimersRef.current) {
                clearTimeout(timer);
                delete element.dataset.agentFocusPulse;
            }
            pulseTimersRef.current.clear();
        };
    }, [projectId, controller]);
}
