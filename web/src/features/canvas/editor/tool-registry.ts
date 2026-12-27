import type { CanvasProject } from "@/shared/types/canvas";

type CanvasToolContext = {
    project: CanvasProject;
    ids: ReadonlySet<string>;
};

/** 命令的业务定义（身份、标题、分类与快捷键），与展示/布局分离。 */
export type CommandDefinition = {
    id: string;
    title: string;
    category: "selection" | "history" | "edit" | "view" | "create" | "clipboard";
    shortcut?: string;
};

/** 展示配置：文案、排序与提示；可由菜单/工具栏/快捷键共用。 */
export type ToolPresentation = {
    label: string;
    priority: number;
    tooltip?: string;
};

/** 布局配置：属于工具条分组与排序，不改变命令可执行性。 */
export type ToolbarLayout = {
    group: string;
    order: number;
};

/** 统一可用性结果：缺模型等场景允许打开说明（canOpen），执行前必须通过 canExecute 拦截。 */
export type CommandAvailability = {
    visible: boolean;
    canOpen: boolean;
    canExecute: boolean;
    disabledReason: string;
};

/** 命令执行结果：统一返回结构化回执（如删除命令附带实际删除节点集合）。 */
type ToolCommandOutcome = {
    ok: boolean;
    deletedNodeIds?: ReadonlySet<string>;
};

type ToolAction = () => ToolCommandOutcome;

/** 预检返回本次调用可执行的同步动作；不能执行时返回 null，预检本身不得修改状态。 */
type PrepareTool = (context: CanvasToolContext) => ToolAction | null;

type RegisteredCommand = {
    prepare: PrepareTool;
    definition: CommandDefinition;
    presentation: ToolPresentation;
    layout: ToolbarLayout;
};

/** 注册表仅持有命令定义与展示/布局元数据。每次执行重新取项目、目标和执行条件，不能复用按钮渲染时的文档。 */
export class CanvasToolRegistry {
    private readonly commands = new Map<string, RegisteredCommand>();

    constructor(private readonly context: (ids?: ReadonlySet<string>) => CanvasToolContext | null) {}

    register(id: string, prepare: PrepareTool, options: { definition?: Partial<CommandDefinition>; presentation?: Partial<ToolPresentation>; layout?: Partial<ToolbarLayout> } = {}) {
        const key = id.trim();
        if (!key || this.commands.has(key)) throw new Error(`无效或重复的画布工具：${id}`);
        this.commands.set(key, {
            prepare,
            definition: { id: key, title: options.definition?.title || key, category: options.definition?.category || "edit", ...(options.definition?.shortcut ? { shortcut: options.definition.shortcut } : {}) },
            presentation: { label: options.presentation?.label || options.definition?.title || key, priority: options.presentation?.priority ?? 50, ...(options.presentation?.tooltip ? { tooltip: options.presentation.tooltip } : {}) },
            layout: { group: options.layout?.group || "more", order: options.layout?.order ?? 100 },
        });
        return () => {
            if (this.commands.get(key)?.prepare === prepare) this.commands.delete(key);
        };
    }

    private prepare(id: string, ids?: ReadonlySet<string>) {
        const command = this.commands.get(id);
        if (!command) return null;
        const context = this.context(ids);
        return context && { command, context, action: command.prepare(context) };
    }

    canRun(id: string, ids?: ReadonlySet<string>) {
        return Boolean(this.prepare(id, ids)?.action);
    }

    run(id: string, ids?: ReadonlySet<string>) {
        return this.runCommand(id, ids).ok;
    }

    /** 执行命令并返回结构化回执（例如删除命令返回实际删除节点集合）。 */
    runCommand(id: string, ids?: ReadonlySet<string>): ToolCommandOutcome {
        const action = this.prepare(id, ids)?.action;
        if (!action) return { ok: false };
        return action();
    }

    /** 返回命令定义、展示与布局的组合；布局只决定展示顺序与分组，不参与执行校验。 */
    describe(id: string) {
        const command = this.commands.get(id);
        if (!command) return null;
        return { definition: { ...command.definition }, presentation: { ...command.presentation }, layout: { ...command.layout } };
    }

    /** 按分组与排序输出稳定布局清单（供菜单/工具栏渲染）。 */
    layout() {
        return [...this.commands.values()]
            .map((command) => ({ id: command.definition.id, group: command.layout.group, order: command.layout.order, priority: command.presentation.priority }))
            .sort((left, right) => left.group.localeCompare(right.group) || left.order - right.order || left.priority - right.priority || left.id.localeCompare(right.id));
    }

    /** 统一可用性判断：visible/canOpen/canExecute/disabledReason；执行时仍由 run 重新读取状态拦截。 */
    availability(id: string, ids?: ReadonlySet<string>, options: { visible?: boolean; canOpen?: boolean; disabledReason?: string } = {}): CommandAvailability {
        const visible = options.visible ?? true;
        const resolved = this.prepare(id, ids);
        if (!resolved) {
            const canOpen = options.canOpen ?? false;
            const reason = options.disabledReason || (this.commands.has(id) ? "当前状态不可用" : "未知画布命令");
            return { visible, canOpen, canExecute: false, disabledReason: canOpen ? "" : reason };
        }
        const canExecute = Boolean(resolved.action);
        const canOpen = options.canOpen ?? canExecute;
        return { visible, canOpen, canExecute, disabledReason: canExecute ? "" : options.disabledReason || (canOpen ? "" : "当前选择不支持该操作") };
    }
}
