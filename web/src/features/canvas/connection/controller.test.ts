import { expect, test, vi } from "vitest";
import { CanvasNodeType as Type, type CanvasNodeData, type CanvasProject } from "@/shared/types/canvas";
import { InteractionCoordinator } from "../interaction/coordinator";
import { ConnectionController } from "./controller";
import { connectionPolicy } from "./policy";
import { hitConnection, type PendingConnectionCreate } from "./draft";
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
