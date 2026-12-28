import { describe, expect, test } from "vitest";
import { createActor } from "xstate";

import type { PendingConnectionCreate } from "@/features/canvas/connection/draft";
import type { CanvasConnectionApproach } from "@/features/canvas/lib/canvas-connection-tilt";
import type { ConnectionHandle, ContextMenuState, Position, SelectionBox } from "@/shared/types/canvas";
import {
    canvasInteractionMachine,
    readCanvasInteractionState,
    type CanvasInteractionEvent,
    type CanvasInteractionMode,
} from "./interaction-machine";

const SAMPLE_SELECTION_BOX: SelectionBox = {
    startWorldX: 10,
    startWorldY: 20,
    currentWorldX: 110,
    currentWorldY: 140,
    strategy: "replace",
    hitMode: "contain",
    initialSelectedNodeIds: [],
};

const SAMPLE_CONNECTING: ConnectionHandle = {
    nodeId: "node-1",
    handleType: "source",
};

const SAMPLE_APPROACH: CanvasConnectionApproach = {
    nodeId: "node-2",
    point: { x: 240, y: 120 },
};

const SAMPLE_PENDING_CONNECTION: PendingConnectionCreate = {
    connection: SAMPLE_CONNECTING,
    position: { x: 320, y: 180 },
    quick: false,
};

const SAMPLE_CONTEXT_MENU: ContextMenuState = {
    type: "node",
    x: 400,
    y: 260,
    nodeId: "node-1",
};

const SAMPLE_CREATE_POSITION: Position = { x: 520, y: 310 };

function createStartedActor() {
    return createActor(canvasInteractionMachine).start();
}

function expectIdleAndEmpty(actor: ReturnType<typeof createStartedActor>) {
    const state = readCanvasInteractionState(actor.getSnapshot());
    expect(state).toEqual({
        interactionMode: "idle",
        isNodeDragging: false,
        batchConnectActive: false,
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
    });
}

describe("canvasInteractionMachine", () => {
    test("初始处于 idle 且全部负载字段归零", () => {
        const actor = createStartedActor();
        expectIdleAndEmpty(actor);
        actor.stop();
    });

    test("全部 9 个互斥状态可正常进入并通过对应置空事件退回 idle", () => {
        const cases: Array<{
            mode: Exclude<CanvasInteractionMode, "idle">;
            enter: CanvasInteractionEvent;
            exit: CanvasInteractionEvent;
            assertActive: (state: ReturnType<typeof readCanvasInteractionState>) => void;
        }> = [
            {
                mode: "selecting",
                enter: { type: "SET_SELECTION_BOX", value: SAMPLE_SELECTION_BOX },
                exit: { type: "SET_SELECTION_BOX", value: null },
                assertActive: (s) => expect(s.selectionBox).toEqual(SAMPLE_SELECTION_BOX),
            },
            {
                mode: "draggingNodes",
                enter: { type: "SET_NODE_DRAGGING", active: true },
                exit: { type: "SET_NODE_DRAGGING", active: false },
                assertActive: (s) => expect(s.isNodeDragging).toBe(true),
            },
            {
                mode: "connecting",
                enter: { type: "SET_CONNECTING", value: SAMPLE_CONNECTING },
                exit: { type: "SET_CONNECTING", value: null },
                assertActive: (s) => expect(s.connectingParams).toEqual(SAMPLE_CONNECTING),
            },
            {
                mode: "pendingConnectionMenu",
                enter: { type: "SET_PENDING_CONNECTION_CREATE", value: SAMPLE_PENDING_CONNECTION },
                exit: { type: "SET_PENDING_CONNECTION_CREATE", value: null },
                assertActive: (s) => expect(s.pendingConnectionCreate).toEqual(SAMPLE_PENDING_CONNECTION),
            },
            {
                mode: "batchConnecting",
                enter: { type: "SET_BATCH_CONNECT", active: true },
                exit: { type: "SET_BATCH_CONNECT", active: false },
                assertActive: (s) => expect(s.batchConnectActive).toBe(true),
            },
            {
                mode: "contextMenu",
                enter: { type: "SET_CONTEXT_MENU", value: SAMPLE_CONTEXT_MENU },
                exit: { type: "SET_CONTEXT_MENU", value: null },
                assertActive: (s) => expect(s.contextMenu).toEqual(SAMPLE_CONTEXT_MENU),
            },
            {
                mode: "creatingNode",
                enter: { type: "SET_NODE_CREATE_POSITION", value: SAMPLE_CREATE_POSITION },
                exit: { type: "SET_NODE_CREATE_POSITION", value: null },
                assertActive: (s) => expect(s.nodeCreatePosition).toEqual(SAMPLE_CREATE_POSITION),
            },
            {
                mode: "pickingReference",
                enter: { type: "SET_REFERENCE_PICKER", nodeId: "node-ref-1" },
                exit: { type: "SET_REFERENCE_PICKER", nodeId: null },
                assertActive: (s) => expect(s.referencePickerNodeId).toBe("node-ref-1"),
            },
        ];

        for (const item of cases) {
            const actor = createStartedActor();
            actor.send(item.enter);
            const activeState = readCanvasInteractionState(actor.getSnapshot());
            expect(activeState.interactionMode).toBe(item.mode);
            item.assertActive(activeState);

            actor.send(item.exit);
            expectIdleAndEmpty(actor);
            actor.stop();
        }
    });

    test("互斥抢占：进入任意新模态时自动清空前一个模态的负载与布尔态", () => {
        const actor = createStartedActor();

        // batchConnecting -> contextMenu 自动关闭 batchConnectActive
        actor.send({ type: "SET_BATCH_CONNECT", active: true });
        expect(readCanvasInteractionState(actor.getSnapshot()).batchConnectActive).toBe(true);

        actor.send({ type: "SET_CONTEXT_MENU", value: SAMPLE_CONTEXT_MENU });
        let state = readCanvasInteractionState(actor.getSnapshot());
        expect(state.interactionMode).toBe("contextMenu");
        expect(state.batchConnectActive).toBe(false);
        expect(state.contextMenu).toEqual(SAMPLE_CONTEXT_MENU);

        // contextMenu -> selecting 自动关闭右键菜单
        actor.send({ type: "SET_SELECTION_BOX", value: SAMPLE_SELECTION_BOX });
        state = readCanvasInteractionState(actor.getSnapshot());
        expect(state.interactionMode).toBe("selecting");
        expect(state.contextMenu).toBeNull();
        expect(state.selectionBox).toEqual(SAMPLE_SELECTION_BOX);

        // selecting -> pickingReference 自动关闭选框
        actor.send({ type: "SET_REFERENCE_PICKER", nodeId: "node-ref-2" });
        state = readCanvasInteractionState(actor.getSnapshot());
        expect(state.interactionMode).toBe("pickingReference");
        expect(state.selectionBox).toBeNull();
        expect(state.referencePickerNodeId).toBe("node-ref-2");

        // pickingReference -> creatingNode 自动退出参考拾取
        actor.send({ type: "SET_NODE_CREATE_POSITION", value: SAMPLE_CREATE_POSITION });
        state = readCanvasInteractionState(actor.getSnapshot());
        expect(state.interactionMode).toBe("creatingNode");
        expect(state.referencePickerNodeId).toBeNull();
        expect(state.nodeCreatePosition).toEqual(SAMPLE_CREATE_POSITION);

        actor.stop();
    });

    test("防误杀不变量：拖线松手切入 pendingConnectionMenu 后紧随 SET_CONNECTING(null) 不误关菜单", () => {
        const actor = createStartedActor();

        actor.send({ type: "SET_CONNECTING", value: SAMPLE_CONNECTING });
        actor.send({ type: "SET_CONNECTION_TARGET", nodeId: "node-2" });
        actor.send({ type: "SET_CONNECTION_APPROACH", value: SAMPLE_APPROACH });

        let state = readCanvasInteractionState(actor.getSnapshot());
        expect(state.interactionMode).toBe("connecting");
        expect(state.connectionTargetNodeId).toBe("node-2");
        expect(state.connectionApproach).toEqual(SAMPLE_APPROACH);

        // 连线落空白处切入 pendingConnectionMenu，清空原连线字段
        actor.send({ type: "SET_PENDING_CONNECTION_CREATE", value: SAMPLE_PENDING_CONNECTION });
        state = readCanvasInteractionState(actor.getSnapshot());
        expect(state.interactionMode).toBe("pendingConnectionMenu");
        expect(state.pendingConnectionCreate).toEqual(SAMPLE_PENDING_CONNECTION);
        expect(state.connectingParams).toBeNull();
        expect(state.connectionTargetNodeId).toBeNull();
        expect(state.connectionApproach).toBeNull();

        // 紧随的 SET_CONNECTING(null) / SET_CONTEXT_MENU(null) / SET_NODE_DRAGGING(false) 必须被安全忽略
        actor.send({ type: "SET_CONNECTING", value: null });
        actor.send({ type: "SET_CONTEXT_MENU", value: null });
        actor.send({ type: "SET_NODE_DRAGGING", active: false });
        state = readCanvasInteractionState(actor.getSnapshot());
        expect(state.interactionMode).toBe("pendingConnectionMenu");
        expect(state.pendingConnectionCreate).toEqual(SAMPLE_PENDING_CONNECTION);

        // 仅当收到对应的 SET_PENDING_CONNECTION_CREATE(null) 才关闭回 idle
        actor.send({ type: "SET_PENDING_CONNECTION_CREATE", value: null });
        expectIdleAndEmpty(actor);
        actor.stop();
    });

    test("防误杀不变量：selecting 中收到其他模态置空事件不打断选框", () => {
        const actor = createStartedActor();
        actor.send({ type: "SET_SELECTION_BOX", value: SAMPLE_SELECTION_BOX });

        actor.send({ type: "SET_CONTEXT_MENU", value: null });
        actor.send({ type: "SET_NODE_CREATE_POSITION", value: null });
        actor.send({ type: "SET_NODE_DRAGGING", active: false });
        actor.send({ type: "SET_CONNECTING", value: null });
        actor.send({ type: "SET_PENDING_CONNECTION_CREATE", value: null });
        actor.send({ type: "SET_BATCH_CONNECT", active: false });
        actor.send({ type: "SET_REFERENCE_PICKER", nodeId: null });

        const state = readCanvasInteractionState(actor.getSnapshot());
        expect(state.interactionMode).toBe("selecting");
        expect(state.selectionBox).toEqual(SAMPLE_SELECTION_BOX);
        actor.stop();
    });

    test("draggingNodes 态更新 dropTargetGroupId，重复 active=true 不清空，退出后自动归零；非拖拽态忽略 SET_DROP_TARGET_GROUP", () => {
        const actor = createStartedActor();

        // idle 态忽略 SET_DROP_TARGET_GROUP
        actor.send({ type: "SET_DROP_TARGET_GROUP", groupId: "group-1" });
        expectIdleAndEmpty(actor);

        // 进入 draggingNodes 后允许更新 dropTargetGroupId
        actor.send({ type: "SET_NODE_DRAGGING", active: true });
        actor.send({ type: "SET_DROP_TARGET_GROUP", groupId: "group-1" });
        let state = readCanvasInteractionState(actor.getSnapshot());
        expect(state.interactionMode).toBe("draggingNodes");
        expect(state.isNodeDragging).toBe(true);
        expect(state.dropTargetGroupId).toBe("group-1");

        // 重复收到 SET_NODE_DRAGGING(true) 保持 dropTargetGroupId 不被误清空
        actor.send({ type: "SET_NODE_DRAGGING", active: true });
        state = readCanvasInteractionState(actor.getSnapshot());
        expect(state.interactionMode).toBe("draggingNodes");
        expect(state.dropTargetGroupId).toBe("group-1");

        // 退出拖拽后 dropTargetGroupId 自动归零
        actor.send({ type: "SET_NODE_DRAGGING", active: false });
        expectIdleAndEmpty(actor);
        actor.stop();
    });

    test("SET_CONNECTION_TARGET 与 SET_CONNECTION_APPROACH 仅在 connecting 态生效", () => {
        const actor = createStartedActor();

        actor.send({ type: "SET_CONNECTION_TARGET", nodeId: "node-2" });
        actor.send({ type: "SET_CONNECTION_APPROACH", value: SAMPLE_APPROACH });
        expectIdleAndEmpty(actor);

        actor.send({ type: "SET_CONNECTING", value: SAMPLE_CONNECTING });
        actor.send({ type: "SET_CONNECTION_TARGET", nodeId: "node-2" });
        actor.send({ type: "SET_CONNECTION_APPROACH", value: SAMPLE_APPROACH });
        const active = readCanvasInteractionState(actor.getSnapshot());
        expect(active.interactionMode).toBe("connecting");
        expect(active.connectionTargetNodeId).toBe("node-2");
        expect(active.connectionApproach).toEqual(SAMPLE_APPROACH);

        actor.send({ type: "SET_CONNECTING", value: null });
        expectIdleAndEmpty(actor);
        actor.stop();
    });

    test("reconnectingConnectionId 归属 connecting 状态上下文：退出、被抢占或取消时自动原子归零", () => {
        const actor = createStartedActor();

        // 以重连模式进入 connecting
        actor.send({ type: "SET_CONNECTING", value: SAMPLE_CONNECTING, reconnectingConnectionId: "edge-1" });
        let state = readCanvasInteractionState(actor.getSnapshot());
        expect(state.interactionMode).toBe("connecting");
        expect(state.connectingParams).toEqual(SAMPLE_CONNECTING);
        expect(state.reconnectingConnectionId).toBe("edge-1");

        // 同锚点切换为普通新建连线时原子清空 reconnectingConnectionId
        actor.send({ type: "SET_CONNECTING", value: SAMPLE_CONNECTING, reconnectingConnectionId: null });
        state = readCanvasInteractionState(actor.getSnapshot());
        expect(state.interactionMode).toBe("connecting");
        expect(state.reconnectingConnectionId).toBeNull();

        // 再次进入重连态并被其他互斥模态（contextMenu）抢占：reconnectingConnectionId 必须自动归零
        actor.send({ type: "SET_CONNECTING", value: SAMPLE_CONNECTING, reconnectingConnectionId: "edge-2" });
        expect(readCanvasInteractionState(actor.getSnapshot()).reconnectingConnectionId).toBe("edge-2");
        actor.send({ type: "SET_CONTEXT_MENU", value: SAMPLE_CONTEXT_MENU });
        state = readCanvasInteractionState(actor.getSnapshot());
        expect(state.interactionMode).toBe("contextMenu");
        expect(state.connectingParams).toBeNull();
        expect(state.reconnectingConnectionId).toBeNull();

        // 重连态收到 CANCEL_INTERACTION 或 SET_CONNECTING(null) 均原子归零
        actor.send({ type: "SET_CONNECTING", value: SAMPLE_CONNECTING, reconnectingConnectionId: "edge-3" });
        actor.send({ type: "CANCEL_INTERACTION" });
        expectIdleAndEmpty(actor);

        actor.send({ type: "SET_CONNECTING", value: SAMPLE_CONNECTING, reconnectingConnectionId: "edge-4" });
        actor.send({ type: "SET_CONNECTING", value: null });
        expectIdleAndEmpty(actor);
        actor.stop();
    });

    test("CANCEL_INTERACTION 从任意非 idle 状态一键归零回 idle，在 idle 态为空操作", () => {
        const enterEvents: Array<{ mode: Exclude<CanvasInteractionMode, "idle">; setup: CanvasInteractionEvent[] }> = [
            { mode: "selecting", setup: [{ type: "SET_SELECTION_BOX", value: SAMPLE_SELECTION_BOX }] },
            {
                mode: "draggingNodes",
                setup: [
                    { type: "SET_NODE_DRAGGING", active: true },
                    { type: "SET_DROP_TARGET_GROUP", groupId: "group-9" },
                ],
            },
            {
                mode: "connecting",
                setup: [
                    { type: "SET_CONNECTING", value: SAMPLE_CONNECTING },
                    { type: "SET_CONNECTION_TARGET", nodeId: "node-2" },
                    { type: "SET_CONNECTION_APPROACH", value: SAMPLE_APPROACH },
                ],
            },
            {
                mode: "pendingConnectionMenu",
                setup: [{ type: "SET_PENDING_CONNECTION_CREATE", value: SAMPLE_PENDING_CONNECTION }],
            },
            { mode: "batchConnecting", setup: [{ type: "SET_BATCH_CONNECT", active: true }] },
            { mode: "contextMenu", setup: [{ type: "SET_CONTEXT_MENU", value: SAMPLE_CONTEXT_MENU }] },
            { mode: "creatingNode", setup: [{ type: "SET_NODE_CREATE_POSITION", value: SAMPLE_CREATE_POSITION }] },
            { mode: "pickingReference", setup: [{ type: "SET_REFERENCE_PICKER", nodeId: "node-ref-3" }] },
        ];

        for (const item of enterEvents) {
            const actor = createStartedActor();
            for (const event of item.setup) actor.send(event);
            expect(readCanvasInteractionState(actor.getSnapshot()).interactionMode).toBe(item.mode);

            actor.send({ type: "CANCEL_INTERACTION" });
            expectIdleAndEmpty(actor);

            // idle 态再次 CANCEL_INTERACTION 保持稳定快照不出错
            const idleSnapshot = actor.getSnapshot();
            actor.send({ type: "CANCEL_INTERACTION" });
            expect(actor.getSnapshot()).toBe(idleSnapshot);
            actor.stop();
        }
    });
});
