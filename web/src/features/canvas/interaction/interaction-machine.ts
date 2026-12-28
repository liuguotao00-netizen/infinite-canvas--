import { assign, setup, type SnapshotFrom } from "xstate";

import type { PendingConnectionCreate } from "@/features/canvas/connection/draft";
import type { CanvasConnectionApproach } from "@/features/canvas/lib/canvas-connection-tilt";
import type { ConnectionHandle, ContextMenuState, Position, SelectionBox } from "@/shared/types/canvas";

/** 画布互斥 UI 交互模态（同一时刻至多处于其一；focusMode 保持正交，不纳入此状态机）。 */
export type CanvasInteractionMode =
    | "idle"
    | "selecting"
    | "draggingNodes"
    | "connecting"
    | "pendingConnectionMenu"
    | "batchConnecting"
    | "contextMenu"
    | "creatingNode"
    | "pickingReference";

/** 画布互斥交互模态上下文：进入任意新模态前先以 EMPTY_INTERACTION_CONTEXT 归零，杜绝悬空残留态。 */
export type CanvasInteractionContext = {
    connectingParams: ConnectionHandle | null;
    reconnectingConnectionId: string | null;
    connectionTargetNodeId: string | null;
    connectionApproach: CanvasConnectionApproach;
    pendingConnectionCreate: PendingConnectionCreate | null;
    selectionBox: SelectionBox | null;
    contextMenu: ContextMenuState | null;
    nodeCreatePosition: Position | null;
    dropTargetGroupId: string | null;
    referencePickerNodeId: string | null;
};

/** 画布互斥交互状态机输入事件集合。 */
export type CanvasInteractionEvent =
    | { type: "SET_SELECTION_BOX"; value: SelectionBox | null }
    | { type: "SET_NODE_DRAGGING"; active: boolean }
    | { type: "SET_DROP_TARGET_GROUP"; groupId: string | null }
    | { type: "SET_CONNECTING"; value: ConnectionHandle | null; reconnectingConnectionId?: string | null }
    | { type: "SET_CONNECTION_TARGET"; nodeId: string | null }
    | { type: "SET_CONNECTION_APPROACH"; value: CanvasConnectionApproach }
    | { type: "SET_PENDING_CONNECTION_CREATE"; value: PendingConnectionCreate | null }
    | { type: "SET_BATCH_CONNECT"; active: boolean }
    | { type: "SET_CONTEXT_MENU"; value: ContextMenuState | null }
    | { type: "SET_NODE_CREATE_POSITION"; value: Position | null }
    | { type: "SET_REFERENCE_PICKER"; nodeId: string | null }
    | { type: "CANCEL_INTERACTION" };

const EMPTY_INTERACTION_CONTEXT: CanvasInteractionContext = {
    connectingParams: null,
    reconnectingConnectionId: null,
    connectionTargetNodeId: null,
    connectionApproach: null,
    pendingConnectionCreate: null,
    selectionBox: null,
    contextMenu: null,
    nodeCreatePosition: null,
    dropTargetGroupId: null,
    referencePickerNodeId: null,
};

const CANCEL_TO_IDLE = {
    target: "idle",
    actions: "resetContext",
} as const;

/**
 * 画布互斥 UI 交互状态机（基于 xstate v5，唯一权威交互态源）：
 * - 任意非空进入事件在任意态均允许合法抢占进入对应模态，并在进入前用 EMPTY_INTERACTION_CONTEXT 归零其他互斥字段；
 * - 任意置空事件（null / false）仅在当前正处于对应状态时才清空并退回 idle，在其他状态被安全忽略，
 *   防止拖线松手切入 pendingConnectionMenu 后紧随的 SET_CONNECTING(null) 误关创建菜单，或选框期间被 SET_CONTEXT_MENU(null) 打断；
 * - SET_DROP_TARGET_GROUP 仅在 draggingNodes 态生效；SET_CONNECTION_TARGET / SET_CONNECTION_APPROACH 仅在 connecting 态生效；
 * - CANCEL_INTERACTION 从任意非 idle 状态一键清空上下文并回到 idle（idle 态自动忽略，不产生冗余快照）。
 */
export const canvasInteractionMachine = setup({
    types: {
        context: {} as CanvasInteractionContext,
        events: {} as CanvasInteractionEvent,
    },
    actions: {
        resetContext: assign(() => ({ ...EMPTY_INTERACTION_CONTEXT })),
        enterSelecting: assign(({ event }) => ({
            ...EMPTY_INTERACTION_CONTEXT,
            selectionBox: event.type === "SET_SELECTION_BOX" ? event.value : null,
        })),
        enterConnecting: assign(({ event }) => ({
            ...EMPTY_INTERACTION_CONTEXT,
            connectingParams: event.type === "SET_CONNECTING" ? event.value : null,
            reconnectingConnectionId: event.type === "SET_CONNECTING" ? (event.reconnectingConnectionId ?? null) : null,
        })),
        enterPendingConnectionMenu: assign(({ event }) => ({
            ...EMPTY_INTERACTION_CONTEXT,
            pendingConnectionCreate: event.type === "SET_PENDING_CONNECTION_CREATE" ? event.value : null,
        })),
        enterContextMenu: assign(({ event }) => ({
            ...EMPTY_INTERACTION_CONTEXT,
            contextMenu: event.type === "SET_CONTEXT_MENU" ? event.value : null,
        })),
        enterCreatingNode: assign(({ event }) => ({
            ...EMPTY_INTERACTION_CONTEXT,
            nodeCreatePosition: event.type === "SET_NODE_CREATE_POSITION" ? event.value : null,
        })),
        enterPickingReference: assign(({ event }) => ({
            ...EMPTY_INTERACTION_CONTEXT,
            referencePickerNodeId: event.type === "SET_REFERENCE_PICKER" ? event.nodeId : null,
        })),
        updateDropTargetGroup: assign(({ event }) => ({
            dropTargetGroupId: event.type === "SET_DROP_TARGET_GROUP" ? event.groupId : null,
        })),
        updateConnectionTarget: assign(({ event }) => ({
            connectionTargetNodeId: event.type === "SET_CONNECTION_TARGET" ? event.nodeId : null,
        })),
        updateConnectionApproach: assign(({ event }) => ({
            connectionApproach: event.type === "SET_CONNECTION_APPROACH" ? event.value : null,
        })),
    },
}).createMachine({
    id: "canvas-interaction",
    initial: "idle",
    context: () => ({ ...EMPTY_INTERACTION_CONTEXT }),
    on: {
        SET_SELECTION_BOX: {
            guard: ({ context, event }) => event.value !== null && !Object.is(context.selectionBox, event.value),
            target: ".selecting",
            actions: "enterSelecting",
        },
        SET_NODE_DRAGGING: {
            guard: ({ event }) => event.active,
            target: ".draggingNodes",
            actions: "resetContext",
        },
        SET_CONNECTING: {
            guard: ({ context, event }) =>
                event.value !== null &&
                (!Object.is(context.connectingParams, event.value) ||
                    context.reconnectingConnectionId !== (event.reconnectingConnectionId ?? null)),
            target: ".connecting",
            actions: "enterConnecting",
        },
        SET_PENDING_CONNECTION_CREATE: {
            guard: ({ context, event }) =>
                event.value !== null && !Object.is(context.pendingConnectionCreate, event.value),
            target: ".pendingConnectionMenu",
            actions: "enterPendingConnectionMenu",
        },
        SET_BATCH_CONNECT: {
            guard: ({ event }) => event.active,
            target: ".batchConnecting",
            actions: "resetContext",
        },
        SET_CONTEXT_MENU: {
            guard: ({ context, event }) => event.value !== null && !Object.is(context.contextMenu, event.value),
            target: ".contextMenu",
            actions: "enterContextMenu",
        },
        SET_NODE_CREATE_POSITION: {
            guard: ({ context, event }) => event.value !== null && !Object.is(context.nodeCreatePosition, event.value),
            target: ".creatingNode",
            actions: "enterCreatingNode",
        },
        SET_REFERENCE_PICKER: {
            guard: ({ context, event }) => event.nodeId !== null && context.referencePickerNodeId !== event.nodeId,
            target: ".pickingReference",
            actions: "enterPickingReference",
        },
    },
    states: {
        idle: {},
        selecting: {
            on: {
                SET_SELECTION_BOX: {
                    guard: ({ event }) => event.value === null,
                    target: "idle",
                    actions: "resetContext",
                },
                CANCEL_INTERACTION: CANCEL_TO_IDLE,
            },
        },
        draggingNodes: {
            on: {
                SET_NODE_DRAGGING: [
                    {
                        guard: ({ event }) => !event.active,
                        target: "idle",
                        actions: "resetContext",
                    },
                    // 已在拖拽态时重复收到 active=true 保持当前态与 dropTargetGroupId，不冒泡重置。
                    {
                        guard: ({ event }) => event.active,
                    },
                ],
                SET_DROP_TARGET_GROUP: {
                    guard: ({ context, event }) => context.dropTargetGroupId !== event.groupId,
                    actions: "updateDropTargetGroup",
                },
                CANCEL_INTERACTION: CANCEL_TO_IDLE,
            },
        },
        connecting: {
            on: {
                SET_CONNECTING: {
                    guard: ({ event }) => event.value === null,
                    target: "idle",
                    actions: "resetContext",
                },
                SET_CONNECTION_TARGET: {
                    guard: ({ context, event }) => context.connectionTargetNodeId !== event.nodeId,
                    actions: "updateConnectionTarget",
                },
                SET_CONNECTION_APPROACH: {
                    guard: ({ context, event }) => !Object.is(context.connectionApproach, event.value),
                    actions: "updateConnectionApproach",
                },
                CANCEL_INTERACTION: CANCEL_TO_IDLE,
            },
        },
        pendingConnectionMenu: {
            on: {
                SET_PENDING_CONNECTION_CREATE: {
                    guard: ({ event }) => event.value === null,
                    target: "idle",
                    actions: "resetContext",
                },
                CANCEL_INTERACTION: CANCEL_TO_IDLE,
            },
        },
        batchConnecting: {
            on: {
                SET_BATCH_CONNECT: [
                    {
                        guard: ({ event }) => !event.active,
                        target: "idle",
                        actions: "resetContext",
                    },
                    {
                        guard: ({ event }) => event.active,
                    },
                ],
                CANCEL_INTERACTION: CANCEL_TO_IDLE,
            },
        },
        contextMenu: {
            on: {
                SET_CONTEXT_MENU: {
                    guard: ({ event }) => event.value === null,
                    target: "idle",
                    actions: "resetContext",
                },
                CANCEL_INTERACTION: CANCEL_TO_IDLE,
            },
        },
        creatingNode: {
            on: {
                SET_NODE_CREATE_POSITION: {
                    guard: ({ event }) => event.value === null,
                    target: "idle",
                    actions: "resetContext",
                },
                CANCEL_INTERACTION: CANCEL_TO_IDLE,
            },
        },
        pickingReference: {
            on: {
                SET_REFERENCE_PICKER: {
                    guard: ({ event }) => event.nodeId === null,
                    target: "idle",
                    actions: "resetContext",
                },
                CANCEL_INTERACTION: CANCEL_TO_IDLE,
            },
        },
    },
});

/** 从 xstate 快照读取当前画布交互模态与负载字段（布尔态由 mode 单源派生，零双轨）。 */
export function readCanvasInteractionState(
    snapshot: SnapshotFrom<typeof canvasInteractionMachine>,
): CanvasInteractionContext & {
    interactionMode: CanvasInteractionMode;
    isNodeDragging: boolean;
    batchConnectActive: boolean;
} {
    const interactionMode = snapshot.value as CanvasInteractionMode;
    return {
        interactionMode,
        ...snapshot.context,
        isNodeDragging: interactionMode === "draggingNodes",
        batchConnectActive: interactionMode === "batchConnecting",
    };
}
