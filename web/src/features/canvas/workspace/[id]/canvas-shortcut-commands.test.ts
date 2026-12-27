import { expect, test, vi } from "vitest";
import type { CanvasProject } from "@/shared/types/canvas";
import { CanvasToolRegistry } from "../../editor/tool-registry";
import { registerCanvasShortcutCommands } from "./canvas-shortcut-commands";

const project = { id: "p", nodes: [], connections: [] } as unknown as CanvasProject;

test("快捷键命令全部登记到统一注册表并可按可用性执行", () => {
    const tools = new CanvasToolRegistry(() => ({ project, ids: new Set(["n1"]) }));
    const actions = { zoomIn: vi.fn(), zoomOut: vi.fn(), zoomActual: vi.fn(), fitContent: vi.fn(), fitSelection: vi.fn(), createGroup: vi.fn(), deleteConnection: vi.fn() };
    const dispose = registerCanvasShortcutCommands(tools, actions);
    expect(tools.describe("zoomIn")?.definition).toMatchObject({ shortcut: "Mod+Plus", category: "view" });
    expect(tools.describe("createGroup")?.definition.shortcut).toBe("Mod+G");
    expect(tools.layout().map((item) => item.id)).toEqual(expect.arrayContaining(["zoomIn", "zoomOut", "zoomActual", "fitContent", "fitSelection", "createGroup", "deleteConnection"]));
    expect(tools.run("zoomIn")).toBe(true);
    expect(tools.run("fitSelection")).toBe(true);
    expect(tools.run("createGroup")).toBe(true);
    // 有节点选择时删除连线命令不可执行，避免和节点删除冲突；节点全清空后仍由外层决定是否执行。
    expect(tools.canRun("deleteConnection")).toBe(false);
    expect(tools.run("deleteConnection")).toBe(false);
    expect(actions.zoomIn).toHaveBeenCalledOnce();
    expect(actions.fitSelection).toHaveBeenCalledOnce();
    expect(actions.createGroup).toHaveBeenCalledOnce();
    expect(actions.deleteConnection).not.toHaveBeenCalled();
    dispose();
    expect(tools.describe("zoomIn")).toBeNull();
});
