import { expect, test } from "vitest";
import type { CanvasProject } from "@/shared/types/canvas";
import { CanvasToolRegistry, type CommandAvailability, type CommandDefinition, type ToolPresentation, type ToolbarLayout } from "./tool-registry";

const project = { id: "p", nodes: [{ id: "n1", type: "image" }], connections: [] } as unknown as CanvasProject;

test("命令定义、展示与布局分离；运行时重读状态并统一可用性判断", () => {
    let canRun = false;
    let executionCalls = 0;
    const registry = new CanvasToolRegistry(() => ({ project, ids: new Set(["n1"]) }));
    const definition: CommandDefinition = { id: "settings", title: "生成设置", category: "edit", shortcut: "S" };
    const presentation: ToolPresentation = { label: "设置", priority: 10, tooltip: "打开生成设置" };
    const layout: ToolbarLayout = { group: "edit", order: 5 };
    registry.register("settings", () => (canRun ? () => ({ ok: ++executionCalls > 0 }) : null), { definition, presentation, layout });
    registry.register("delete", () => () => ({ ok: true, deletedNodeIds: new Set(["n1"]) }), { definition: { title: "删除", category: "edit" }, presentation: { label: "删除", priority: 20 }, layout: { group: "edit", order: 10 } });
    registry.register("undo", () => () => ({ ok: true }), { definition: { title: "撤销", category: "history" }, layout: { group: "history", order: 1 } });

    expect(registry.describe("settings")).toEqual({ definition, presentation, layout });
    expect(registry.layout().map((item) => item.id)).toEqual(["settings", "delete", "undo"]);
    // 缺少可用动作时不能执行，但允许打开配置说明入口；执行前再次重读状态。
    const blocked: CommandAvailability = registry.availability("settings", undefined, { canOpen: true, disabledReason: "尚未选择模型" });
    expect(blocked).toEqual({ visible: true, canOpen: true, canExecute: false, disabledReason: "尚未选择模型" });
    expect(registry.run("settings")).toBe(false);
    expect(executionCalls).toBe(0);
    canRun = true;
    expect(registry.availability("settings")).toMatchObject({ visible: true, canOpen: true, canExecute: true, disabledReason: "" });
    expect(registry.run("settings")).toBe(true);
    expect(executionCalls).toBe(1);
    const deleteOutcome = registry.runCommand("delete");
    expect(deleteOutcome.ok).toBe(true);
    expect([...(deleteOutcome.deletedNodeIds || [])]).toEqual(["n1"]);
    expect(registry.availability("missing", undefined, { visible: false })).toMatchObject({ visible: false, canExecute: false });
});
