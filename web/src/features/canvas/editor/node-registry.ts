/**
 * 画布节点编译期唯一声明式注册表（对标 tldraw / Tiptap 声明式 Spec）：
 * - 统一收口全部 12 个 CanvasNodeType 的默认尺寸、初始 metadata、展示标签、筛选下拉选项、
 *   创建菜单分区与排序，以及工具条静态能力声明；
 * - 纯 TypeScript 领域数据模块：严禁导入 React / Lucide / UI 组件（不破坏 React.lazy 代码分割），
 *   不提供运行时可变 register() API，保留 TypeScript 编译期穷尽检查；
 * - 依赖方向严格单向：仅依赖 @/shared/types/canvas 与 @/features/canvas/generation/domain/config，
 *   严禁反向引用 workspace/，杜绝循环依赖。
 */
import { CanvasNodeType, type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";
import { PANORAMA_IMAGE_SIZE } from "@/features/canvas/generation/domain/config";
import {
    extractCharacterSearchableText,
    extractCharacterVisualList,
    extractDefaultSearchableText,
    extractProductSearchableText,
    extractProductVisualList,
    extractStandardVisualList,
    extractTextSearchableText,
    type CanvasNodeVisualSource,
} from "../lib/canvas-node-visual";

export type { CanvasNodeVisualSource };

/** 全景图节点默认画布尺寸（2:1 球形全景展示比例）；workspace/utils/canvas-panorama.ts 单向重导出本常量。 */
export const PANORAMA_NODE_SIZE = { width: 340, height: 170 } as const;

/** 节点语义分类：媒体节点 / 文本节点 / 控制配置节点 / 容器节点。 */
type CanvasNodeCategory = "media" | "text" | "control" | "container";

/** 节点小地图色阶角色（单源驱动 canvas-minimap.tsx 配色）。 */
export type CanvasNodeMinimapRole = "image" | "text" | "video" | "audio" | "anchor" | "control" | "group";

/** 节点生成设置入口位置：主工具条 / ⋯ 更多菜单 / 无生成设置入口。 */
type CanvasNodeGenerationEntry = "primary-toolbar" | "more-menu" | "none";

/** 节点「保存到素材」静态策略。 */
type CanvasNodeSaveToAssetPolicy = "never" | "when-has-source" | "editable-text";

/** 节点在画布空白处「添加节点」菜单中的分区归属。 */
type CanvasNodeMenuSlot = "generate-submenu" | "top-level" | "hidden";

/** 节点静态工具条与 ⋯ 菜单能力声明（运行时状态如 hasSource / 角色卡文本由工具条规则叠加）。 */
type CanvasNodeCapabilities = {
    readonly generationEntry: CanvasNodeGenerationEntry;
    readonly aspectLock: boolean;
    readonly uploadReplace: boolean;
    readonly reversePrompt: boolean;
    readonly saveToAsset: CanvasNodeSaveToAssetPolicy;
    readonly preview: boolean;
    readonly download: boolean;
    /** 是否支持“创建参数变体”（Cmd+D 变体复制）；锚点卡/调色/预处理/导演台/分组为 false，复制时走完整深拷贝。 */
    readonly supportsVariant: boolean;
};

/** 节点在连线释放菜单与空白处添加节点菜单中的声明式元信息。 */
type CanvasNodeCreateMenuSpec = {
    /** 是否展示在拖线落空白处后的「引用该节点生成」菜单。 */
    readonly inConnectionMenu: boolean;
    /** 在空白处「添加节点」菜单中的分区归属。 */
    readonly slot: CanvasNodeMenuSlot;
    /** 菜单展示排序权重（升序）。 */
    readonly order: number;
    /** 菜单项标题。 */
    readonly title: string;
    /** 菜单项副标题描述（可选）。 */
    readonly description?: string;
};

/** 单个画布节点类型的完整编译期声明规格。 */
type CanvasNodeSpec = {
    readonly type: CanvasNodeType;
    /** 节点默认宽度（画布世界坐标）。 */
    readonly width: number;
    /** 节点默认高度（画布世界坐标）。 */
    readonly height: number;
    /** 节点创建时的默认标题。 */
    readonly title: string;
    /** 侧栏节点列表等完整展示名称。 */
    readonly label: string;
    /** 命令搜索弹窗等紧凑徽章简称。 */
    readonly shortLabel: string;
    /** 侧栏类型筛选下拉文案（缺省时回退 label）。 */
    readonly filterLabel?: string;
    /** 节点语义大类。 */
    readonly category: CanvasNodeCategory;
    /** 小地图色阶角色。 */
    readonly minimapRole: CanvasNodeMinimapRole;
    /** 新建节点时的初始 metadata 模板。 */
    readonly metadata?: CanvasNodeMetadata;
    /** 节点静态能力声明。 */
    readonly capabilities: CanvasNodeCapabilities;
    /** 节点创建菜单元信息。 */
    readonly createMenu: CanvasNodeCreateMenuSpec;
    /** 提取该节点的全部激活视觉图列表（空数组表示该节点当前无视觉输出）。 */
    readonly extractVisualList: (node: CanvasNodeData) => CanvasNodeVisualSource[];
    /** 提取该节点的主视觉图（默认取 extractVisualList 首项）。 */
    readonly extractPrimaryVisual: (node: CanvasNodeData) => CanvasNodeVisualSource | null;
    /** 提取该节点可供画布命令搜索（Mod+F）检索的纯文本摘要。 */
    readonly extractSearchableText: (node: CanvasNodeData) => string;
};

function extractStandardPrimaryVisual(node: CanvasNodeData): CanvasNodeVisualSource | null {
    return extractStandardVisualList(node)[0] ?? null;
}

function extractEmptyVisualList(): CanvasNodeVisualSource[] {
    return [];
}

function extractEmptyPrimaryVisual(): CanvasNodeVisualSource | null {
    return null;
}

/**
 * 全仓唯一编译期节点注册表。
 * 通过 `satisfies Record<CanvasNodeType, CanvasNodeSpec>` 保证新增或修改节点类型时在编译期强制补齐全部元数据。
 */
export const CANVAS_NODE_REGISTRY = {
    [CanvasNodeType.Image]: {
        type: CanvasNodeType.Image,
        width: 420,
        height: 236,
        title: "图片",
        label: "图片",
        shortLabel: "图片",
        category: "media",
        minimapRole: "image",
        metadata: { content: "", status: "idle" },
        capabilities: {
            generationEntry: "more-menu",
            aspectLock: true,
            uploadReplace: true,
            reversePrompt: true,
            saveToAsset: "when-has-source",
            preview: true,
            download: true,
            supportsVariant: true,
        },
        createMenu: {
            inConnectionMenu: true,
            slot: "generate-submenu",
            order: 2,
            title: "图片生成",
        },
        extractVisualList: extractStandardVisualList,
        extractPrimaryVisual: extractStandardPrimaryVisual,
        extractSearchableText: extractDefaultSearchableText,
    },
    [CanvasNodeType.Panorama]: {
        type: CanvasNodeType.Panorama,
        ...PANORAMA_NODE_SIZE,
        title: "全景图",
        label: "全景图",
        shortLabel: "全景",
        category: "media",
        minimapRole: "image",
        metadata: { content: "", status: "idle", size: PANORAMA_IMAGE_SIZE, panoramaSourcePrompt: "" },
        capabilities: {
            generationEntry: "more-menu",
            aspectLock: false,
            uploadReplace: false,
            reversePrompt: false,
            saveToAsset: "when-has-source",
            preview: true,
            download: true,
            supportsVariant: true,
        },
        createMenu: {
            inConnectionMenu: true,
            slot: "top-level",
            order: 5,
            title: "全景图",
            description: "文生全景、图生全景",
        },
        extractVisualList: extractStandardVisualList,
        extractPrimaryVisual: extractStandardPrimaryVisual,
        extractSearchableText: extractDefaultSearchableText,
    },
    [CanvasNodeType.Text]: {
        type: CanvasNodeType.Text,
        width: 340,
        height: 240,
        title: "文本",
        label: "文本",
        shortLabel: "文本",
        category: "text",
        minimapRole: "text",
        metadata: { content: "", status: "idle", fontSize: 14 },
        capabilities: {
            generationEntry: "primary-toolbar",
            aspectLock: false,
            uploadReplace: false,
            reversePrompt: false,
            saveToAsset: "editable-text",
            preview: false,
            download: false,
            supportsVariant: true,
        },
        createMenu: {
            inConnectionMenu: true,
            slot: "generate-submenu",
            order: 1,
            title: "文本生成",
        },
        extractVisualList: extractEmptyVisualList,
        extractPrimaryVisual: extractEmptyPrimaryVisual,
        extractSearchableText: extractTextSearchableText,
    },
    [CanvasNodeType.Note]: {
        type: CanvasNodeType.Note,
        width: 260,
        height: 220,
        title: "便笺",
        label: "便笺",
        shortLabel: "便笺",
        category: "text",
        minimapRole: "text",
        metadata: { content: "", status: "idle", accentColor: "amber", fontSize: 15 },
        capabilities: {
            generationEntry: "none",
            aspectLock: false,
            uploadReplace: false,
            reversePrompt: false,
            saveToAsset: "never",
            preview: false,
            download: false,
            supportsVariant: false,
        },
        createMenu: {
            inConnectionMenu: false,
            slot: "top-level",
            order: 2.5,
            title: "便笺",
            description: "随手批注、灵感与分镜备注",
        },
        extractVisualList: extractEmptyVisualList,
        extractPrimaryVisual: extractEmptyPrimaryVisual,
        extractSearchableText: extractTextSearchableText,
    },
    [CanvasNodeType.Character]: {
        type: CanvasNodeType.Character,
        width: 280,
        height: 360,
        title: "角色卡",
        label: "角色卡",
        shortLabel: "角色",
        category: "media",
        minimapRole: "anchor",
        metadata: {
            content: "",
            status: "idle",
            characterCard: {
                name: "",
                selectedOutfitId: "outfit-default",
                outfits: [{ id: "outfit-default", label: "默认造型" }],
            },
        },
        capabilities: {
            generationEntry: "none",
            aspectLock: false,
            uploadReplace: false,
            reversePrompt: false,
            saveToAsset: "never",
            preview: true,
            download: false,
            supportsVariant: false,
        },
        createMenu: {
            inConnectionMenu: false,
            slot: "top-level",
            order: 3.1,
            title: "角色卡",
            description: "主角 / 模特 / 换装",
        },
        extractVisualList: extractCharacterVisualList,
        extractPrimaryVisual: (node) => extractCharacterVisualList(node)[0] ?? null,
        extractSearchableText: extractCharacterSearchableText,
    },
    [CanvasNodeType.Product]: {
        type: CanvasNodeType.Product,
        width: 280,
        height: 360,
        title: "商品卡",
        label: "商品卡",
        shortLabel: "商品",
        category: "media",
        minimapRole: "anchor",
        metadata: {
            content: "",
            status: "idle",
            productCard: {
                name: "",
                sellingPoints: [],
                activeImageIds: [],
                images: [],
            },
        },
        capabilities: {
            generationEntry: "none",
            aspectLock: false,
            uploadReplace: false,
            reversePrompt: false,
            saveToAsset: "never",
            preview: true,
            download: false,
            supportsVariant: false,
        },
        createMenu: {
            inConnectionMenu: false,
            slot: "top-level",
            order: 3.2,
            title: "商品卡",
            description: "商品图 / 卖点事实",
        },
        extractVisualList: extractProductVisualList,
        extractPrimaryVisual: (node) => extractProductVisualList(node)[0] ?? null,
        extractSearchableText: extractProductSearchableText,
    },
    [CanvasNodeType.Config]: {
        type: CanvasNodeType.Config,
        width: 440,
        height: 240,
        title: "生成配置",
        label: "生成配置",
        shortLabel: "配置",
        filterLabel: "配置",
        category: "control",
        minimapRole: "control",
        metadata: { content: "", status: "idle", generationMode: "image", imageSizeSource: "default" },
        capabilities: {
            generationEntry: "primary-toolbar",
            aspectLock: false,
            uploadReplace: false,
            reversePrompt: false,
            saveToAsset: "never",
            preview: false,
            download: false,
            supportsVariant: true,
        },
        createMenu: {
            inConnectionMenu: true,
            slot: "top-level",
            order: 7,
            title: "配置节点",
            description: "模型、尺寸、数量和输入顺序",
        },
        extractVisualList: extractEmptyVisualList,
        extractPrimaryVisual: extractEmptyPrimaryVisual,
        extractSearchableText: extractDefaultSearchableText,
    },
    [CanvasNodeType.Video]: {
        type: CanvasNodeType.Video,
        width: 420,
        height: 236,
        title: "视频",
        label: "视频",
        shortLabel: "视频",
        category: "media",
        minimapRole: "video",
        metadata: { content: "", status: "idle" },
        capabilities: {
            generationEntry: "more-menu",
            aspectLock: false,
            uploadReplace: true,
            reversePrompt: false,
            saveToAsset: "when-has-source",
            preview: true,
            download: true,
            supportsVariant: true,
        },
        createMenu: {
            inConnectionMenu: true,
            slot: "generate-submenu",
            order: 3,
            title: "视频生成",
        },
        extractVisualList: extractEmptyVisualList,
        extractPrimaryVisual: extractEmptyPrimaryVisual,
        extractSearchableText: extractDefaultSearchableText,
    },
    [CanvasNodeType.Audio]: {
        type: CanvasNodeType.Audio,
        width: 340,
        height: 160,
        title: "音频",
        label: "音频",
        shortLabel: "音频",
        category: "media",
        minimapRole: "audio",
        metadata: { content: "", status: "idle" },
        capabilities: {
            generationEntry: "primary-toolbar",
            aspectLock: false,
            uploadReplace: true,
            reversePrompt: false,
            saveToAsset: "when-has-source",
            preview: false,
            download: true,
            supportsVariant: true,
        },
        createMenu: {
            inConnectionMenu: true,
            slot: "top-level",
            order: 4,
            title: "音频参考",
        },
        extractVisualList: extractEmptyVisualList,
        extractPrimaryVisual: extractEmptyPrimaryVisual,
        extractSearchableText: extractDefaultSearchableText,
    },
    [CanvasNodeType.ColorGrade]: {
        type: CanvasNodeType.ColorGrade,
        width: 320,
        height: 340,
        title: "调色",
        label: "调色",
        shortLabel: "调色",
        category: "media",
        minimapRole: "image",
        metadata: { status: "idle", colorGrade: { brightness: 100, contrast: 100, saturate: 100, hueRotate: 0 } },
        capabilities: {
            generationEntry: "none",
            aspectLock: false,
            uploadReplace: false,
            reversePrompt: false,
            saveToAsset: "never",
            preview: false,
            download: false,
            supportsVariant: false,
        },
        createMenu: {
            inConnectionMenu: true,
            slot: "top-level",
            order: 6,
            title: "实时调色",
            description: "无损亮度/对比度/饱和度/色相",
        },
        extractVisualList: extractEmptyVisualList,
        extractPrimaryVisual: extractEmptyPrimaryVisual,
        extractSearchableText: extractDefaultSearchableText,
    },
    [CanvasNodeType.MediaConversion]: {
        type: CanvasNodeType.MediaConversion,
        width: 340,
        height: 320,
        title: "图像预处理",
        label: "图像预处理",
        shortLabel: "预处理",
        category: "media",
        minimapRole: "image",
        metadata: { status: "idle", mediaConversion: { operation: "edge-canny", status: "idle" } },
        capabilities: {
            generationEntry: "none",
            aspectLock: false,
            uploadReplace: false,
            reversePrompt: false,
            saveToAsset: "when-has-source",
            preview: true,
            download: true,
            supportsVariant: false,
        },
        createMenu: {
            inConnectionMenu: true,
            slot: "top-level",
            order: 7,
            title: "图像预处理",
            description: "本地灰度 / Canny 边缘 / 线稿",
        },
        extractVisualList: extractStandardVisualList,
        extractPrimaryVisual: extractStandardPrimaryVisual,
        extractSearchableText: extractDefaultSearchableText,
    },
    [CanvasNodeType.Director]: {
        type: CanvasNodeType.Director,
        width: 360,
        height: 320,
        title: "导演台",
        label: "导演台",
        shortLabel: "导演",
        category: "control",
        minimapRole: "control",
        metadata: { status: "idle" },
        capabilities: {
            generationEntry: "none",
            aspectLock: false,
            uploadReplace: false,
            reversePrompt: false,
            saveToAsset: "never",
            preview: false,
            download: false,
            supportsVariant: false,
        },
        createMenu: {
            inConnectionMenu: true,
            slot: "top-level",
            order: 8,
            title: "3D 导演台",
            description: "3D场景、角色、机位",
        },
        extractVisualList: extractEmptyVisualList,
        extractPrimaryVisual: extractEmptyPrimaryVisual,
        extractSearchableText: extractDefaultSearchableText,
    },
    [CanvasNodeType.Group]: {
        type: CanvasNodeType.Group,
        width: 760,
        height: 480,
        title: "组",
        label: "组",
        shortLabel: "分组",
        category: "container",
        minimapRole: "group",
        metadata: { status: "idle" },
        capabilities: {
            generationEntry: "none",
            aspectLock: false,
            uploadReplace: false,
            reversePrompt: false,
            saveToAsset: "never",
            preview: false,
            download: false,
            supportsVariant: false,
        },
        createMenu: {
            inConnectionMenu: false,
            slot: "hidden",
            order: 9,
            title: "组",
        },
        extractVisualList: extractEmptyVisualList,
        extractPrimaryVisual: extractEmptyPrimaryVisual,
        extractSearchableText: extractDefaultSearchableText,
    },
} satisfies Record<CanvasNodeType, CanvasNodeSpec>;

/** 各节点类型的默认尺寸与默认标题映射（直接派生自 CANVAS_NODE_REGISTRY，避免维护第二份尺寸表）。 */
export const NODE_DEFAULT_SIZE = {
    [CanvasNodeType.Image]: {
        width: CANVAS_NODE_REGISTRY[CanvasNodeType.Image].width,
        height: CANVAS_NODE_REGISTRY[CanvasNodeType.Image].height,
        title: CANVAS_NODE_REGISTRY[CanvasNodeType.Image].title,
    },
    [CanvasNodeType.Panorama]: {
        width: CANVAS_NODE_REGISTRY[CanvasNodeType.Panorama].width,
        height: CANVAS_NODE_REGISTRY[CanvasNodeType.Panorama].height,
        title: CANVAS_NODE_REGISTRY[CanvasNodeType.Panorama].title,
    },
    [CanvasNodeType.Text]: {
        width: CANVAS_NODE_REGISTRY[CanvasNodeType.Text].width,
        height: CANVAS_NODE_REGISTRY[CanvasNodeType.Text].height,
        title: CANVAS_NODE_REGISTRY[CanvasNodeType.Text].title,
    },
    [CanvasNodeType.Note]: {
        width: CANVAS_NODE_REGISTRY[CanvasNodeType.Note].width,
        height: CANVAS_NODE_REGISTRY[CanvasNodeType.Note].height,
        title: CANVAS_NODE_REGISTRY[CanvasNodeType.Note].title,
    },
    [CanvasNodeType.Character]: {
        width: CANVAS_NODE_REGISTRY[CanvasNodeType.Character].width,
        height: CANVAS_NODE_REGISTRY[CanvasNodeType.Character].height,
        title: CANVAS_NODE_REGISTRY[CanvasNodeType.Character].title,
    },
    [CanvasNodeType.Product]: {
        width: CANVAS_NODE_REGISTRY[CanvasNodeType.Product].width,
        height: CANVAS_NODE_REGISTRY[CanvasNodeType.Product].height,
        title: CANVAS_NODE_REGISTRY[CanvasNodeType.Product].title,
    },
    [CanvasNodeType.Config]: {
        width: CANVAS_NODE_REGISTRY[CanvasNodeType.Config].width,
        height: CANVAS_NODE_REGISTRY[CanvasNodeType.Config].height,
        title: CANVAS_NODE_REGISTRY[CanvasNodeType.Config].title,
    },
    [CanvasNodeType.Video]: {
        width: CANVAS_NODE_REGISTRY[CanvasNodeType.Video].width,
        height: CANVAS_NODE_REGISTRY[CanvasNodeType.Video].height,
        title: CANVAS_NODE_REGISTRY[CanvasNodeType.Video].title,
    },
    [CanvasNodeType.Audio]: {
        width: CANVAS_NODE_REGISTRY[CanvasNodeType.Audio].width,
        height: CANVAS_NODE_REGISTRY[CanvasNodeType.Audio].height,
        title: CANVAS_NODE_REGISTRY[CanvasNodeType.Audio].title,
    },
    [CanvasNodeType.ColorGrade]: {
        width: CANVAS_NODE_REGISTRY[CanvasNodeType.ColorGrade].width,
        height: CANVAS_NODE_REGISTRY[CanvasNodeType.ColorGrade].height,
        title: CANVAS_NODE_REGISTRY[CanvasNodeType.ColorGrade].title,
    },
    [CanvasNodeType.MediaConversion]: {
        width: CANVAS_NODE_REGISTRY[CanvasNodeType.MediaConversion].width,
        height: CANVAS_NODE_REGISTRY[CanvasNodeType.MediaConversion].height,
        title: CANVAS_NODE_REGISTRY[CanvasNodeType.MediaConversion].title,
    },
    [CanvasNodeType.Director]: {
        width: CANVAS_NODE_REGISTRY[CanvasNodeType.Director].width,
        height: CANVAS_NODE_REGISTRY[CanvasNodeType.Director].height,
        title: CANVAS_NODE_REGISTRY[CanvasNodeType.Director].title,
    },
    [CanvasNodeType.Group]: {
        width: CANVAS_NODE_REGISTRY[CanvasNodeType.Group].width,
        height: CANVAS_NODE_REGISTRY[CanvasNodeType.Group].height,
        title: CANVAS_NODE_REGISTRY[CanvasNodeType.Group].title,
    },
} satisfies Record<CanvasNodeType, { width: number; height: number; title: string }>;

/** 按节点类型获取唯一注册规格（包含默认宽高、标题、初始 metadata、标签与静态能力）。 */
export function getNodeSpec(type: CanvasNodeType) {
    return CANVAS_NODE_REGISTRY[type];
}

/** 单源判断节点是否支持“创建参数变体”（锚点卡/调色/预处理/导演台/分组走完整深拷贝而非参数变体）。 */
export function nodeSupportsVariant(type: CanvasNodeType | undefined): boolean {
    return Boolean(type && CANVAS_NODE_REGISTRY[type]?.capabilities.supportsVariant);
}

/** 单源获取节点在小地图中的色阶角色。 */
export function nodeMinimapRole(type: CanvasNodeType): CanvasNodeMinimapRole {
    return CANVAS_NODE_REGISTRY[type].minimapRole;
}

/** 单源提取节点全部激活视觉源列表（统一打通普通图、全景图、预处理结果、角色卡造型图与商品卡多图）。 */
export function extractNodeVisualList(node: CanvasNodeData | undefined | null): CanvasNodeVisualSource[] {
    if (!node) return [];
    return CANVAS_NODE_REGISTRY[node.type]?.extractVisualList(node) ?? [];
}

/** 单源提取节点的主视觉图（无视觉图时返回 null）。 */
export function extractNodePrimaryVisual(node: CanvasNodeData | undefined | null): CanvasNodeVisualSource | null {
    if (!node) return null;
    return CANVAS_NODE_REGISTRY[node.type]?.extractPrimaryVisual(node) ?? null;
}

/** 单源提取节点可供命令搜索（Mod+F）命中的文本摘要。 */
export function extractNodeSearchableText(node: CanvasNodeData | undefined | null): string {
    if (!node) return "";
    return CANVAS_NODE_REGISTRY[node.type]?.extractSearchableText(node) ?? "";
}

/**
 * 判断节点类型是否支持底部编辑/生成浮层面板（CanvasNodePromptPanel 或 CanvasConfigComposer）。
 * 与注册表 capabilities.generationEntry 严格同源：
 * - Image / Panorama / Text / Config / Video / Audio 支持底部浮层面板；
 * - Character / Product / ColorGrade / MediaConversion / Director / Group 不支持，
 *   避免单击、复制、粘贴或拖线创建无底部生成面板的节点时误弹生图浮层。
 */
export function nodeSupportsBottomPanel(type: CanvasNodeType | undefined): boolean {
    return Boolean(type && CANVAS_NODE_REGISTRY[type]?.capabilities.generationEntry !== "none");
}

/** 全部 13 个节点类型的权威展示顺序（用于侧栏筛选下拉及穷尽性校验）。 */
export const CANVAS_NODE_TYPE_ORDER: readonly CanvasNodeType[] = [
    CanvasNodeType.Image,
    CanvasNodeType.Panorama,
    CanvasNodeType.Text,
    CanvasNodeType.Note,
    CanvasNodeType.Character,
    CanvasNodeType.Product,
    CanvasNodeType.Config,
    CanvasNodeType.Video,
    CanvasNodeType.Audio,
    CanvasNodeType.ColorGrade,
    CanvasNodeType.MediaConversion,
    CanvasNodeType.Director,
    CanvasNodeType.Group,
] as const;

/** 侧栏「画布节点」类型筛选下拉选项（由注册表与 CANVAS_NODE_TYPE_ORDER 单源派生）。 */
export const CANVAS_NODE_FILTER_OPTIONS: Array<{ label: string; value: "all" | CanvasNodeType }> = [
    { label: "全部", value: "all" },
    ...CANVAS_NODE_TYPE_ORDER.map((type) => {
        const spec: CanvasNodeSpec = CANVAS_NODE_REGISTRY[type];
        return {
            label: spec.filterLabel ?? spec.label,
            value: type,
        };
    }),
];

const ORDERED_CREATE_MENU_SPECS: readonly CanvasNodeSpec[] = CANVAS_NODE_TYPE_ORDER
    .map((type) => CANVAS_NODE_REGISTRY[type])
    .sort((left, right) => left.createMenu.order - right.createMenu.order);

/** 全部可直接创建的节点有序规格列表（排除 hidden 容器类型，供空画布引导等入口单源复用）。 */
export const CANVAS_CREATABLE_NODE_SPECS: readonly CanvasNodeSpec[] = ORDERED_CREATE_MENU_SPECS.filter(
    (spec) => spec.createMenu.slot !== "hidden",
);

/** 拖线释放后的「引用该节点生成」菜单项有序规格列表。 */
export const CANVAS_CONNECTION_CREATE_SPECS: readonly CanvasNodeSpec[] = ORDERED_CREATE_MENU_SPECS.filter(
    (spec) => spec.createMenu.inConnectionMenu,
);

/** 画布空白处「添加节点 -> 创建节点」二级子菜单的有序规格列表。 */
export const CANVAS_GENERATE_SUBMENU_SPECS: readonly CanvasNodeSpec[] = ORDERED_CREATE_MENU_SPECS.filter(
    (spec) => spec.createMenu.slot === "generate-submenu",
);

/** 画布空白处「添加节点」一级顶层菜单的有序规格列表。 */
export const CANVAS_TOP_LEVEL_CREATE_SPECS: readonly CanvasNodeSpec[] = ORDERED_CREATE_MENU_SPECS.filter(
    (spec) => spec.createMenu.slot === "top-level",
);
