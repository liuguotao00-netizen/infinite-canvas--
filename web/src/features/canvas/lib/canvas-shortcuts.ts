/** 画布快捷键数据与检索纯域（零 DOM 依赖，4 分类检索体系）。 */

export type CanvasShortcutCategoryId = "common" | "navigation" | "selection" | "editing";

type CanvasShortcutCategory = {
    id: CanvasShortcutCategoryId;
    label: string;
    description: string;
};

export type CanvasShortcutItem = {
    id: string;
    category: CanvasShortcutCategoryId;
    title: string;
    description: string;
    keys: string[][];
    keywords?: string[];
};

const CANVAS_MODIFIER_KEY = "Ctrl / Cmd";

export const CANVAS_SHORTCUT_CATEGORIES: readonly CanvasShortcutCategory[] = [
    { id: "common", label: "常用", description: "搜索、保存与界面" },
    { id: "navigation", label: "视图与导航", description: "平移、缩放与定位" },
    { id: "selection", label: "选择与连接", description: "批量选择和节点连接" },
    { id: "editing", label: "编辑与文件", description: "编辑、撤销与导入" },
];

export const CANVAS_SHORTCUTS: readonly CanvasShortcutItem[] = [
    {
        id: "search",
        category: "common",
        title: "搜索画布节点",
        description: "按名称或内容快速搜索并飞镜定位节点",
        keys: [[CANVAS_MODIFIER_KEY, "F"]],
        keywords: ["查找", "定位", "find", "search"],
    },
    {
        id: "shortcuts",
        category: "common",
        title: "打开快捷键中心",
        description: "查看画布中的全部键盘和鼠标操作",
        keys: [["?"]],
        keywords: ["帮助", "说明", "help"],
    },
    {
        id: "agent",
        category: "common",
        title: "打开或收起 Agent",
        description: "展开后光标直接落入输入框；焦点已在 Agent 内时再按一次收起",
        keys: [[CANVAS_MODIFIER_KEY, "J"]],
        keywords: ["助手", "AI", "对话", "agent"],
    },
    {
        id: "save",
        category: "common",
        title: "保存画布",
        description: "立即同步并保存当前画布布局与节点数据",
        keys: [[CANVAS_MODIFIER_KEY, "S"]],
        keywords: ["存储", "同步", "save"],
    },
    {
        id: "focus",
        category: "common",
        title: "进入或退出专注模式",
        description: "隐藏顶栏、侧栏与助手面板，聚焦画布创作",
        keys: [["Shift", CANVAS_MODIFIER_KEY, "F"]],
        keywords: ["沉浸", "全屏", "focus"],
    },
    {
        id: "pan",
        category: "navigation",
        title: "平移视图",
        description: "触控板双指滑动，按住空格键 / 中键拖动，或切换抓手工具拖动画布",
        keys: [["触控板双指"], ["Space", "左键拖动"], ["中键拖动"]],
        keywords: ["移动", "画布", "触控板", "pan"],
    },
    {
        id: "zoom-wheel",
        category: "navigation",
        title: "缩放画布",
        description: "以鼠标光标位置为中心缩放（路过长文本不抢滚轮，停稳后滚动文本）",
        keys: [["滚轮"]],
        keywords: ["放大", "缩小", "zoom"],
    },
    {
        id: "resize-selected-image",
        category: "navigation",
        title: "等比例调整选中图片大小",
        description: "单选未锁定图片时按住 Ctrl 滚动滚轮，等比缩放画布显示尺寸",
        keys: [["Ctrl", "滚轮"]],
        keywords: ["图片", "节点", "大小", "比例"],
    },
    {
        id: "zoom-steps",
        category: "navigation",
        title: "步进缩放画布",
        description: "按固定步长放大或缩小画布",
        keys: [
            [CANVAS_MODIFIER_KEY, "+"],
            [CANVAS_MODIFIER_KEY, "-"],
        ],
        keywords: ["放大", "缩小", "zoom"],
    },
    {
        id: "zoom-presets",
        category: "navigation",
        title: "快速调整视图",
        description: "0 / 1 恢复 100%，2 适应全部内容，3 聚焦当前选区",
        keys: [
            [CANVAS_MODIFIER_KEY, "0"],
            [CANVAS_MODIFIER_KEY, "1"],
            [CANVAS_MODIFIER_KEY, "2"],
            [CANVAS_MODIFIER_KEY, "3"],
        ],
        keywords: ["100%", "适应", "居中", "fit"],
    },
    {
        id: "box-select",
        category: "selection",
        title: "框选多个节点",
        description: "空白处左键拖动框选；Shift 追加、Ctrl/Cmd 切换、Alt 减选",
        keys: [["空白处左键拖动"], ["Shift", "拖动"], [CANVAS_MODIFIER_KEY, "拖动"], ["Alt", "拖动"]],
        keywords: ["多选", "范围", "selection"],
    },
    {
        id: "add-selection",
        category: "selection",
        title: "追加或切换选中节点",
        description: "保留已有选区并加入或切换点击的节点",
        keys: [
            ["Shift", "点击"],
            [CANVAS_MODIFIER_KEY, "点击"],
        ],
        keywords: ["多选", "添加", "selection"],
    },
    {
        id: "select-all",
        category: "selection",
        title: "全选节点",
        description: "选择画布中的全部节点",
        keys: [[CANVAS_MODIFIER_KEY, "A"]],
        keywords: ["全部", "select all"],
    },
    {
        id: "group",
        category: "selection",
        title: "编组选中节点",
        description: "将已选节点打包为可折叠、可配色的分组节点",
        keys: [[CANVAS_MODIFIER_KEY, "G"]],
        keywords: ["分组", "组合", "group"],
    },
    {
        id: "batch-connect",
        category: "selection",
        title: "批量连接节点",
        description: "为已选多个节点进入批量连线模式，点击目标节点一次性连线",
        keys: [["Alt", "L"]],
        keywords: ["连线", "连接", "link"],
    },
    {
        id: "quick-create",
        category: "editing",
        title: "空白处快速新建或右键菜单",
        description: "双击画布空白处添加节点；空白处右键呼出新建、粘贴与撤销菜单",
        keys: [["双击空白处"], ["空白处右键"]],
        keywords: ["新建", "添加", "右键", "menu"],
    },
    {
        id: "copy",
        category: "editing",
        title: "复制节点",
        description: "复制当前选中的节点及内部连线",
        keys: [[CANVAS_MODIFIER_KEY, "C"]],
        keywords: ["copy"],
    },
    {
        id: "duplicate-variant",
        category: "editing",
        title: "创建参数变体",
        description: "复制选中节点及其上游连线与参数，快速做对照生成",
        keys: [[CANVAS_MODIFIER_KEY, "D"]],
        keywords: ["变体", "复制", "duplicate", "variant"],
    },
    {
        id: "paste",
        category: "editing",
        title: "粘贴节点或系统剪贴板",
        description: "粘贴已复制节点，或直接粘贴剪贴板文本与图片",
        keys: [[CANVAS_MODIFIER_KEY, "V"]],
        keywords: ["剪贴板", "paste"],
    },
    {
        id: "delete",
        category: "editing",
        title: "删除选中内容",
        description: "删除当前选中的节点或连线",
        keys: [["Delete"], ["Backspace"]],
        keywords: ["移除", "delete"],
    },
    {
        id: "undo",
        category: "editing",
        title: "撤销",
        description: "撤销上一步画布编辑",
        keys: [[CANVAS_MODIFIER_KEY, "Z"]],
        keywords: ["undo"],
    },
    {
        id: "redo",
        category: "editing",
        title: "重做",
        description: "恢复刚刚撤销的画布编辑",
        keys: [
            [CANVAS_MODIFIER_KEY, "Shift", "Z"],
            [CANVAS_MODIFIER_KEY, "Y"],
        ],
        keywords: ["恢复", "redo"],
    },
    {
        id: "escape",
        category: "editing",
        title: "取消当前操作",
        description: "逐层关闭浮层、取消选择、退出批量连线或专注模式",
        keys: [["Esc"]],
        keywords: ["关闭", "退出", "cancel"],
    },
    {
        id: "import-media",
        category: "editing",
        title: "拖拽导入媒体",
        description: "将本地图片、视频或音频文件直接拖入画布创建节点",
        keys: [["拖入媒体"]],
        keywords: ["上传", "文件", "图片", "视频", "音频", "upload"],
    },
];

export function filterCanvasShortcuts(query: string, category?: CanvasShortcutCategoryId | "all"): CanvasShortcutItem[] {
    const normalizedQuery = query.trim().toLocaleLowerCase();
    const terms = normalizedQuery.split(/\s+/).filter(Boolean);

    return CANVAS_SHORTCUTS.filter((shortcut) => {
        if (category && category !== "all" && shortcut.category !== category) return false;
        if (!terms.length) return true;

        const categoryLabel = CANVAS_SHORTCUT_CATEGORIES.find((entry) => entry.id === shortcut.category)?.label || "";
        const searchableText = [
            shortcut.title,
            shortcut.description,
            categoryLabel,
            shortcut.keys.flat().join(" "),
            ...(shortcut.keywords || []),
        ]
            .join(" ")
            .toLocaleLowerCase();
        return terms.every((term) => searchableText.includes(term));
    });
}
