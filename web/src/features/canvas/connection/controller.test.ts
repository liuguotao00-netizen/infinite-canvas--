import { expect, test, vi } from "vitest";
import { CanvasNodeType as Type, type CanvasConnection, type CanvasNodeData, type CanvasProject } from "@/shared/types/canvas";
import { InteractionCoordinator } from "../interaction/coordinator";
import { ConnectionController } from "./controller";
import { connectionPolicy } from "./policy";
import { hitConnection, placeConnectedNode, type PendingConnectionCreate } from "./draft";
import { snapNodesIntoGroup } from "../workspace/utils/canvas-group";

const handle = { nodeId: "a", handleType: "source" } as const;
const node = (id: string, type = Type.Image, x = 100): CanvasNodeData => ({ id, title: id, type, width: 100, height: 100, position: { x, y: 0 } });

test("DOM 最上层非法节点优先，锚点以 56 屏幕像素为界，非法锚点不穿透", () => {
    const nodes = [node("a", Type.Image, -300), node("valid"), node("blocked", Type.Group)];
    const point = { world: { x: 72, y: 50 }, scale: 2 };
    expect(hitConnection(nodes, handle, point).id).toBe("blocked");
    expect(hitConnection(nodes, handle, { ...point, scale: 2.01 }).id).toBeUndefined();
    expect(hitConnection(nodes, handle, { ...point, body: "valid" }).id).toBe("valid");
    expect(hitConnection(nodes, handle, { ...point, blocked: true }).reason).toBeTruthy();
    expect(connectionPolicy({ nodes, connections: [] }, handle, "blocked")).toContain("分组");
});

test("反向端口按实际输入方向验证，提交重读目标类型，不合法不写入也不弹菜单", () => {
    const nodes = [node("a", Type.Video, -300), node("b", Type.Video)];
    const interaction = new InteractionCoordinator();
    const commit = vi.fn();
    const controller = new ConnectionController({ read: () => ({ nodes, connections: [] }) as unknown as CanvasProject, commit }, interaction);
    const warning = vi.fn(), menu = vi.fn();
    controller.begin(handle, { pointerId: 1, x: 0, y: 0 }, {
        frame: vi.fn(), preview: vi.fn(), clear: vi.fn(), release: vi.fn(), menu, warning,
        point: (world) => ({ world, scale: 1, body: "b" }),
    });
    nodes[1] = node("b", Type.Image);
    expect(controller.reason({ nodeId: "b", handleType: "target" }, "a")).toContain("参考视频");
    interaction.pointer("up", { x: 100, y: 50, pointerId: 3 });
    expect(interaction.current?.kind).toBe("connection");
    interaction.pointer("up", { x: 100, y: 50, pointerId: 1 });
    expect(warning).toHaveBeenCalledOnce();
    expect(commit).not.toHaveBeenCalled();
    expect(menu).not.toHaveBeenCalled();
});

test.each([5, 6])("移动 %i px 区分快捷菜单和落点菜单，旧菜单不能关闭新菜单", (x) => {
    const interaction = new InteractionCoordinator();
    const nodes = [node("a", Type.Text, -300)];
    const controller = new ConnectionController({ read: () => ({ nodes, connections: [] }) as unknown as CanvasProject, commit: vi.fn() }, interaction);
    const menu = vi.fn<(pending: PendingConnectionCreate) => void>();
    const start = () => {
        controller.begin(handle, { pointerId: 1, x: 0, y: 0 }, {
            frame: vi.fn(), preview: vi.fn(), clear: vi.fn(), release: vi.fn(), menu, warning: vi.fn(),
            point: (world) => ({ world, scale: 1 }),
        });
        interaction.pointer("up", { x, y: 0, pointerId: 1 });
    };
    start();
    const old = menu.mock.calls[0][0];
    expect(old.quick).toBe(x === 5);
    interaction.cancel();
    start();
    controller.close(old);
    expect(interaction.current?.kind).toBe("connection-menu");
});

test("分组吸附即使收到过期移动列表也保留锁定节点的坐标和尺寸", () => {
    const locked = { ...node("locked"), metadata: { locked: true } };
    const next = snapNodesIntoGroup(new Set(["locked", "other"]), [locked, node("other")], node("group", Type.Group, 400));
    expect(next[0]).toBe(locked);
    expect(next[1].position.x).not.toBe(100);
});

test("端点拖拽重连源端与目标端：保留 connection.id、目标未变保留 referenceOrder、一次 commit", () => {
    const nodes = [node("a", Type.Image, 0), node("b", Type.Image, 300), node("c", Type.Image, 0), node("d", Type.Image, 300)];
    let connections: CanvasConnection[] = [{ id: "edge-1", fromNodeId: "a", toNodeId: "b", referenceOrder: 2 }];
    const interaction = new InteractionCoordinator();
    const commit = vi.fn((patch: Partial<CanvasProject>) => {
        if (patch.connections) connections = patch.connections;
        return {} as never;
    });
    const controller = new ConnectionController({ read: () => ({ nodes, connections }) as unknown as CanvasProject, commit }, interaction);
    const warning = vi.fn(), clear = vi.fn(), preview = vi.fn();

    // 1. 拖拽源端从 a 改接到 c：目标端 b 未变，保留原 id 与 referenceOrder
    const startedSource = controller.beginReconnect("edge-1", "source", { pointerId: 1, x: 100, y: 50 }, {
        frame: (cb) => { cb(); return () => undefined; },
        preview,
        clear,
        release: vi.fn(),
        warning,
        point: ({ x, y }) => ({ world: { x, y }, scale: 1, body: "c" }),
    });
    expect(startedSource).toBe(true);
    interaction.pointer("move", { pointerId: 1, x: 50, y: 50 });
    expect(preview).toHaveBeenLastCalledWith({ x: 50, y: 50 }, "c");
    interaction.pointer("up", { pointerId: 1, x: 50, y: 50 });
    expect(warning).not.toHaveBeenCalled();
    expect(commit).toHaveBeenCalledTimes(1);
    expect(connections).toEqual([{ id: "edge-1", fromNodeId: "c", toNodeId: "b", referenceOrder: 2 }]);

    // 2. 拖拽目标端从 b 改接到 d：保留原 id，目标改变则不继承旧 referenceOrder
    const startedTarget = controller.beginReconnect("edge-1", "target", { pointerId: 2, x: 300, y: 50 }, {
        frame: (cb) => { cb(); return () => undefined; },
        preview,
        clear,
        release: vi.fn(),
        warning,
        point: (world) => ({ world, scale: 1, body: "d" }),
    });
    expect(startedTarget).toBe(true);
    interaction.pointer("up", { pointerId: 2, x: 350, y: 50 });
    expect(warning).not.toHaveBeenCalled();
    expect(commit).toHaveBeenCalledTimes(2);
    expect(connections).toEqual([{ id: "edge-1", fromNodeId: "c", toNodeId: "d" }]);
});

test("端点拖拽重连落空白、原端节点或非法目标时均自动弹回原边且绝不误删", () => {
    const nodes = [node("a", Type.Image, 0), node("b", Type.Image, 300), node("grp", Type.Group, 500)];
    const connections = [{ id: "edge-1", fromNodeId: "a", toNodeId: "b" }];
    const interaction = new InteractionCoordinator();
    const commit = vi.fn();
    const controller = new ConnectionController({ read: () => ({ nodes, connections }) as unknown as CanvasProject, commit }, interaction);
    const warning = vi.fn();

    // 1. 落空白处：静默弹回原边，不警告、不提交、不删边
    controller.beginReconnect("edge-1", "target", { pointerId: 1, x: 300, y: 50 }, {
        frame: vi.fn(), preview: vi.fn(), clear: vi.fn(), release: vi.fn(), warning,
        point: (world) => ({ world, scale: 1 }),
    });
    interaction.pointer("up", { pointerId: 1, x: 900, y: 900 });
    expect(warning).not.toHaveBeenCalled();
    expect(commit).not.toHaveBeenCalled();

    // 2. 落回原端节点 b：静默弹回，不提交
    controller.beginReconnect("edge-1", "target", { pointerId: 2, x: 300, y: 50 }, {
        frame: vi.fn(), preview: vi.fn(), clear: vi.fn(), release: vi.fn(), warning,
        point: (world) => ({ world, scale: 1, body: "b" }),
    });
    interaction.pointer("up", { pointerId: 2, x: 320, y: 50 });
    expect(warning).not.toHaveBeenCalled();
    expect(commit).not.toHaveBeenCalled();

    // 3. 落到非法目标（Group）：告警并弹回原边，绝不误删
    controller.beginReconnect("edge-1", "target", { pointerId: 3, x: 300, y: 50 }, {
        frame: vi.fn(), preview: vi.fn(), clear: vi.fn(), release: vi.fn(), warning,
        point: (world) => ({ world, scale: 1, body: "grp" }),
    });
    interaction.pointer("up", { pointerId: 3, x: 520, y: 50 });
    expect(warning).toHaveBeenCalledOnce();
    expect(warning.mock.calls[0]?.[0]).toContain("分组");
    expect(commit).not.toHaveBeenCalled();
    expect(connections).toHaveLength(1);
});

test("placeConnectedNode 贴边防重叠顺排：避开非 Group 可见节点（含 12px 边距），忽略 Group 背景", () => {
    const source = node("src", Type.Image, 0);
    const existing = [
        source,
        node("blocker-1", Type.Image, 196),
        { ...node("blocker-2", Type.Image, 196), position: { x: 196, y: 112 } },
        { ...node("group-bg", Type.Group, 196), width: 400, height: 600, position: { x: 180, y: -20 } },
    ];
    const pending: PendingConnectionCreate = {
        connection: { nodeId: "src", handleType: "source" },
        position: { x: 196, y: 50 },
        quick: true,
    };
    const placed = placeConnectedNode(node("created", Type.Image, 0), source, pending, existing);
    expect(placed.position.x).toBe(196);
    expect(placed.position.y).toBe(224);
});
