import type { CanvasToolRegistry } from "../../editor/tool-registry";

type ShortcutActions = {
    zoomIn: () => void;
    zoomOut: () => void;
    zoomActual: () => void;
    fitContent: () => void;
    fitSelection: () => void;
    createGroup: () => void;
    createStack?: () => void;
    deleteConnection: () => void;
    searchNodes?: () => void;
    toggleFocusMode?: () => void;
    startBatchConnect?: () => void;
    toggleAgent?: () => void;
    saveCanvas?: () => void;
    openShortcuts?: () => void;
    duplicateVariant?: () => void;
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
        ...(actions.createStack
            ? [
                  tools.register("createStack", () => run(actions.createStack!), {
                      definition: { title: "堆叠选中节点", category: "edit", shortcut: "Shift+S" },
                      presentation: { label: "堆叠", priority: 52 },
                      layout: { group: "edit", order: 52 },
                  }),
              ]
            : []),
        tools.register("deleteConnection", ({ ids }) => (ids.size ? null : run(actions.deleteConnection)), {
            definition: { title: "删除选中连线", category: "edit", shortcut: "Delete" },
            presentation: { label: "删除连线", priority: 60 },
            layout: { group: "edit", order: 60 },
        }),
        ...(actions.searchNodes
            ? [
                  tools.register("searchNodes", () => run(actions.searchNodes!), {
                      definition: { title: "搜索画布节点", category: "view", shortcut: "Mod+F" },
                      presentation: { label: "搜索节点", priority: 110 },
                      layout: { group: "view", order: 110 },
                  }),
              ]
            : []),
        ...(actions.toggleFocusMode
            ? [
                  tools.register("toggleFocusMode", () => run(actions.toggleFocusMode!), {
                      definition: { title: "切换专注模式", category: "view", shortcut: "Shift+Mod+F" },
                      presentation: { label: "专注模式", priority: 120 },
                      layout: { group: "view", order: 120 },
                  }),
              ]
            : []),
        ...(actions.startBatchConnect
            ? [
                  tools.register("startBatchConnect", () => run(actions.startBatchConnect!), {
                      definition: { title: "批量连线", category: "edit", shortcut: "Alt+L" },
                      presentation: { label: "批量连线", priority: 70 },
                      layout: { group: "edit", order: 70 },
                  }),
              ]
            : []),
        ...(actions.toggleAgent
            ? [
                  tools.register("toggleAgent", () => run(actions.toggleAgent!), {
                      definition: { title: "打开或收起 Agent", category: "view", shortcut: "Mod+J" },
                      presentation: { label: "Agent", priority: 130 },
                      layout: { group: "view", order: 130 },
                  }),
              ]
            : []),
        ...(actions.saveCanvas
            ? [
                  tools.register("saveCanvas", () => run(actions.saveCanvas!), {
                      definition: { title: "保存画布", category: "edit", shortcut: "Mod+S" },
                      presentation: { label: "保存画布", priority: 80 },
                      layout: { group: "edit", order: 80 },
                  }),
              ]
            : []),
        ...(actions.openShortcuts
            ? [
                  tools.register("openShortcuts", () => run(actions.openShortcuts!), {
                      definition: { title: "打开快捷键中心", category: "view", shortcut: "?" },
                      presentation: { label: "快捷键中心", priority: 140 },
                      layout: { group: "view", order: 140 },
                  }),
              ]
            : []),
        ...(actions.duplicateVariant
            ? [
                  tools.register("duplicateVariant", () => run(actions.duplicateVariant!), {
                      definition: { title: "创建参数变体", category: "edit", shortcut: "Mod+D" },
                      presentation: { label: "创建参数变体", priority: 90 },
                      layout: { group: "edit", order: 90 },
                  }),
              ]
            : []),
    ];
    return () => {
        for (const unregister of registers) unregister();
    };
}
