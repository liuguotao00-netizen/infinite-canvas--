import { describe, expect, it } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { getCanvasHiddenNodeIds } from "./canvas-selection";
import {
    STACK_MAX_COUNT,
    addNodesToStack,
    buildStackCoverKey,
    createStackFromSelectionNodes,
    expandNodesWithStackMembers,
    getStackCoverMembers,
    getStackMembers,
    isFrameGroupNode,
    isGroupHidingChildren,
    isStackGroupNode,
    setStackCoverMember,
    takeNodeFromStack,
    unstackNodes,
} from "./canvas-stack";

function makeNode(id: string, x: number, y: number, extra?: Partial<CanvasNodeData>): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Image,
        title: `图-${id}`,
        position: { x, y },
        width: 300,
        height: 200,
        metadata: { status: "idle", content: `https://example.com/${id}.png` },
        ...extra,
    };
}

describe("canvas-stack 纯域状态转换", () => {
    it("建叠继承首节点位置与比例，隐藏叠内成员，并支持设封面与取消堆叠", () => {
        const nodes = [
            makeNode("n2", 500, 120, { width: 400, height: 300 }),
            makeNode("n1", 100, 80, { width: 320, height: 180 }),
            makeNode("n3", 200, 80),
        ];
        const created = createStackFromSelectionNodes(nodes, new Set(["n1", "n2", "n3"]), () => "stk-1");
        expect(created.ok).toBe(true);
        if (!created.ok) return;

        const stack = created.nodes.find((n) => n.id === "stk-1");
        expect(isStackGroupNode(stack)).toBe(true);
        expect(isFrameGroupNode(stack)).toBe(false);
        expect(isGroupHidingChildren(stack)).toBe(true);
        expect(stack?.position).toEqual({ x: 100, y: 80 });
        expect(stack?.width).toBe(320);
        expect(stack?.height).toBe(180);

        const members = getStackMembers(created.nodes, "stk-1");
        expect(members.map((m) => m.id)).toEqual(["n1", "n3", "n2"]);

        // 隐藏节点单源立即隐藏全部成员，但不隐藏堆叠容器本身。
        const hidden = getCanvasHiddenNodeIds(created.nodes);
        expect(hidden.has("stk-1")).toBe(false);
        expect(hidden.has("n1")).toBe(true);
        expect(hidden.has("n2")).toBe(true);
        expect(hidden.has("n3")).toBe(true);

        // 设封面后 n2 排到首位，封面指纹发生变化。
        const beforeKey = buildStackCoverKey(stack!, getStackCoverMembers(created.nodes, "stk-1"), 3);
        const promoted = setStackCoverMember(created.nodes, "stk-1", "n2");
        expect(getStackMembers(promoted, "stk-1").map((m) => m.id)).toEqual(["n2", "n1", "n3"]);
        const afterKey = buildStackCoverKey(stack!, getStackCoverMembers(promoted, "stk-1"), 3);
        expect(afterKey).not.toBe(beforeKey);

        // 穿透展开将堆叠替换为有序成员列表。
        const expanded = expandNodesWithStackMembers(promoted, [stack!]);
        expect(expanded.map((n) => n.id)).toEqual(["n2", "n1", "n3"]);

        // 取消堆叠释放成员回画布。
        const unstacked = unstackNodes(promoted, "stk-1");
        expect(unstacked.releasedIds).toHaveLength(3);
        expect(unstacked.nodes.some((n) => n.id === "stk-1")).toBe(false);
        expect(unstacked.nodes.every((n) => !n.metadata?.groupId && n.metadata?.stackOrder === undefined)).toBe(true);
    });

    it("移出成员到指定坐标，且剩余不足 2 个时自动解散堆叠", () => {
        const nodes = [makeNode("a", 0, 0), makeNode("b", 400, 0)];
        const created = createStackFromSelectionNodes(nodes, new Set(["a", "b"]), () => "stk-2");
        expect(created.ok).toBe(true);
        if (!created.ok) return;

        const taken = takeNodeFromStack(created.nodes, "stk-2", "a", { x: 888, y: 666 });
        expect(taken.dissolved).toBe(true);
        expect(taken.releasedIds.sort()).toEqual(["a", "b"]);
        expect(taken.nodes.some((n) => n.id === "stk-2")).toBe(false);
        const movedA = taken.nodes.find((n) => n.id === "a");
        expect(movedA?.position).toEqual({ x: 888, y: 666 });
        expect(movedA?.metadata?.groupId).toBeUndefined();
    });

    it("支持拖入追加节点并守卫 2~50 数量上限与不可叠分组/锁定节点", () => {
        const nodes = [
            makeNode("n1", 0, 0),
            makeNode("n2", 100, 0),
            makeNode("n3", 200, 0),
            makeNode("locked", 300, 0, { metadata: { locked: true } }),
        ];
        const tooFew = createStackFromSelectionNodes(nodes, new Set(["n1", "locked"]), () => "stk-x");
        expect(tooFew.ok).toBe(false);

        const created = createStackFromSelectionNodes(nodes, new Set(["n1", "n2"]), () => "stk-3");
        expect(created.ok).toBe(true);
        if (!created.ok) return;

        const added = addNodesToStack(created.nodes, "stk-3", ["n3", "locked"]);
        expect(added.ok).toBe(true);
        if (!added.ok) return;
        expect(added.addedCount).toBe(1);
        expect(getStackMembers(added.nodes, "stk-3").map((m) => m.id)).toEqual(["n1", "n2", "n3"]);

        // 超过 50 上限拒绝。
        const many = Array.from({ length: STACK_MAX_COUNT + 1 }, (_, i) => makeNode(`m-${i}`, i * 10, 0));
        const overflow = createStackFromSelectionNodes(many, new Set(many.map((n) => n.id)), () => "stk-big");
        expect(overflow.ok).toBe(false);
    });
});
