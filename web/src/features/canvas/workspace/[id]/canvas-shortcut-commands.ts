import type { CanvasToolRegistry } from "../../editor/tool-registry";

type ShortcutActions = {
    zoomIn: () => void;
    zoomOut: () => void;
    zoomActual: () => void;
    fitContent: () => void;
    fitSelection: () => void;
    createGroup: () => void;
    deleteConnection: () => void;
};

/** 工作区快捷键命令：统一登记到命令注册表，由快捷键与菜单共用定义、快捷键与执行入口。 */
export function registerCanvasShortcutCommands(tools: CanvasToolRegistry, actions: ShortcutActions) {
    const run = (action: () => void) => () => {
        action();
        return { ok: true };
    };
    const registers = [
        tools.register("zoomIn", () => run(actions.zoomIn), {
            definition: { title: "放大画布", category: "view", shortcut: "Mod+Plus" },
            presentation: { label: "放大", priority: 60 },
            layout: { group: "view", order: 30 },
        }),
        tools.register("zoomOut", () => run(actions.zoomOut), {
            definition: { title: "缩小画布", category: "view", shortcut: "Mod+-" },
            presentation: { label: "缩小", priority: 70 },
            layout: { group: "view", order: 40 },
        }),
        tools.register("zoomActual", () => run(actions.zoomActual), {
            definition: { title: "实际大小", category: "view", shortcut: "Mod+0" },
            presentation: { label: "100%", priority: 80 },
            layout: { group: "view", order: 50 },
        }),
        tools.register("fitContent", () => run(actions.fitContent), {
            definition: { title: "适应画布内容", category: "view", shortcut: "Mod+2" },
            presentation: { label: "适应内容", priority: 90 },
            layout: { group: "view", order: 60 },
        }),
        tools.register("fitSelection", () => run(actions.fitSelection), {
            definition: { title: "聚焦选中内容", category: "view", shortcut: "Mod+3" },
            presentation: { label: "聚焦选中", priority: 100 },
            layout: { group: "view", order: 70 },
        }),
        tools.register("createGroup", () => run(actions.createGroup), {
            definition: { title: "分组选中节点", category: "edit", shortcut: "Mod+G" },
            presentation: { label: "分组", priority: 50 },
            layout: { group: "edit", order: 50 },
        }),
        tools.register("deleteConnection", ({ ids }) => (ids.size ? null : run(actions.deleteConnection)), {
            definition: { title: "删除选中连线", category: "edit", shortcut: "Delete" },
            presentation: { label: "删除连线", priority: 60 },
            layout: { group: "edit", order: 60 },
        }),
    ];
    return () => {
        for (const unregister of registers) unregister();
    };
}
