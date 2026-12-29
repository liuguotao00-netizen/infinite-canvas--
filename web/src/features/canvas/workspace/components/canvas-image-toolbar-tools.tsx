import type { ReactNode } from "react";
import { Camera, FileText, Globe2, Grid2x2, Layers3, Maximize2, PenTool, RefreshCw, RotateCcw, RotateCw, Scan, Scissors, SlidersHorizontal, Smile, Sparkles, Sun, Upload, ZoomIn } from "lucide-react";

import { canRotateCanvasImage, currentImageRotation } from "@/features/canvas/lib/canvas-image-rotation";
import type { CanvasNodeData } from "@/shared/types/canvas";

export type ImageNodeActionToolId = "reversePrompt" | "replace" | "regionEdit" | "annotationEdit" | "textEdit" | "annotation" | "crop" | "split" | "layerDecomposition" | "upscale" | "angle" | "panorama" | "lighting" | "emotion" | "portraitTexture" | "view" | "rotateClockwise" | "rotateCounterclockwise" | "restoreImageOrientation";

/** 收敛在「画面调整」二级菜单内的 AI 画面调整操作。 */
export const IMAGE_ADJUST_SUBMENU_IDS = [
    "emotion",
    "portraitTexture",
    "lighting",
    "layerDecomposition",
] as const satisfies readonly ImageNodeActionToolId[];

/** 收敛在「镜头」二级菜单内的视角与空间操作。 */
export const IMAGE_ANGLE_SUBMENU_IDS = [
    "angle",
    "panorama",
] as const satisfies readonly ImageNodeActionToolId[];

/** 收敛在「工具」二级菜单内的纯本地图片处理操作。 */
export const IMAGE_TOOLS_SUBMENU_IDS = [
    "rotateCounterclockwise",
    "rotateClockwise",
    "crop",
    "annotation",
    "split",
    "upscale",
    "view",
    "restoreImageOrientation",
] as const satisfies readonly ImageNodeActionToolId[];

export type ImageToolbarSubmenuTool = {
    id: string;
    label: string;
    title: string;
    icon: ReactNode;
    active?: boolean;
    disabled?: boolean;
    disabledReason?: string;
    onClick: () => void;
};

/** 「画面调整」下拉内的分组与顺序（人像 / 光影 / 主体）。 */
const IMAGE_ADJUST_MENU_GROUPS: { label: string; toolIds: readonly ImageNodeActionToolId[] }[] = [
    { label: "人像", toolIds: ["emotion", "portraitTexture"] },
    { label: "光影", toolIds: ["lighting"] },
    { label: "主体", toolIds: ["layerDecomposition"] },
];

/** 「镜头」下拉内的分组与顺序。 */
const IMAGE_ANGLE_MENU_GROUPS: { label: string; toolIds: readonly ImageNodeActionToolId[] }[] = [
    { label: "视角", toolIds: ["angle", "panorama"] },
];

/** 「工具」下拉内的分组与顺序（构图/方向/画质/拆分与标记）。 */
const IMAGE_TOOLS_MENU_GROUPS: { label: string; toolIds: readonly ImageNodeActionToolId[] }[] = [
    { label: "构图与尺寸", toolIds: ["crop"] },
    { label: "方向校正", toolIds: ["rotateCounterclockwise", "rotateClockwise", "restoreImageOrientation"] },
    { label: "画质增强", toolIds: ["upscale"] },
    { label: "拆分与标记", toolIds: ["annotation", "split", "view"] },
];

function groupSubmenuTools(
    items: ImageToolbarSubmenuTool[],
    groups: readonly { label: string; toolIds: readonly ImageNodeActionToolId[] }[],
) {
    const byId = new Map(items.map((item) => [item.id, item]));
    return groups
        .map((group) => ({
            label: group.label,
            items: group.toolIds.map((id) => byId.get(id)).filter((item): item is ImageToolbarSubmenuTool => Boolean(item)),
        }))
        .filter((group) => group.items.length > 0);
}

export function groupImageToolbarAdjustTools(items: ImageToolbarSubmenuTool[]) {
    return groupSubmenuTools(items, IMAGE_ADJUST_MENU_GROUPS);
}

export function groupImageToolbarAngleTools(items: ImageToolbarSubmenuTool[]) {
    return groupSubmenuTools(items, IMAGE_ANGLE_MENU_GROUPS);
}

export function groupImageToolbarSubmenuTools(items: ImageToolbarSubmenuTool[]) {
    return groupSubmenuTools(items, IMAGE_TOOLS_MENU_GROUPS);
}

type ImageToolHandlers = {
    onUpload: (node: CanvasNodeData) => void;
    onRegionEdit: (node: CanvasNodeData) => void;
    onTextEdit: (node: CanvasNodeData) => void;
    onAnnotation: (node: CanvasNodeData) => void;
    onAnnotationEdit: (node: CanvasNodeData) => void;
    onLayerDecomposition: (node: CanvasNodeData) => void;
    onCrop: (node: CanvasNodeData) => void;
    onSplit: (node: CanvasNodeData) => void;
    onUpscale: (node: CanvasNodeData) => void;
    onAngle: (node: CanvasNodeData) => void;
    onPanorama?: (node: CanvasNodeData) => void;
    onLighting: (node: CanvasNodeData) => void;
    onEmotion?: (node: CanvasNodeData) => void;
    onPortraitTexture?: (node: CanvasNodeData) => void;
    onViewImage: (node: CanvasNodeData) => void;
    onReversePrompt: (node: CanvasNodeData) => void;
    onRotateImage: (node: CanvasNodeData, direction: -1 | 0 | 1) => void;
    imageToolReasons?: Partial<Record<ImageNodeActionToolId, string>>;
};

type ImageToolDefinition = {
    id: ImageNodeActionToolId;
    label: string | ((node: CanvasNodeData) => string);
    title: string | ((node: CanvasNodeData) => string);
    icon: (node: CanvasNodeData) => ReactNode;
    active?: (node: CanvasNodeData) => boolean;
    run: (node: CanvasNodeData, handlers: ImageToolHandlers) => void;
};

const imageToolDefinitions: ImageToolDefinition[] = [
    {
        id: "reversePrompt",
        label: "反推提示词",
        title: "创建反推提示词的文本和配置节点",
        icon: () => <FileText className="size-4" />,
        run: (node, handlers) => handlers.onReversePrompt(node),
    },
    {
        id: "replace",
        label: "替换图片",
        title: "替换图片",
        icon: () => <Upload className="size-4" />,
        run: (node, handlers) => handlers.onUpload(node),
    },
    {
        id: "regionEdit",
        label: "区域标注",
        title: "框选图片多个区域并用 @区域 精准修改",
        icon: () => <Scan className="size-4" />,
        run: (node, handlers) => handlers.onRegionEdit(node),
    },
    {
        id: "annotationEdit",
        label: "标注编辑",
        title: "用多色涂鸦标记区域并让 AI 按标注改图",
        icon: () => <Sparkles className="size-4" />,
        run: (node, handlers) => handlers.onAnnotationEdit(node),
    },
    {
        id: "textEdit",
        label: "文字编辑",
        title: "识别图片文字并修改",
        icon: () => <FileText className="size-4" />,
        run: (node, handlers) => handlers.onTextEdit(node),
    },
    {
        id: "annotation",
        label: "标注",
        title: "用多色画笔涂鸦标注并保存为新图片节点",
        icon: () => <PenTool className="size-4" />,
        run: (node, handlers) => handlers.onAnnotation(node),
    },
    {
        id: "crop",
        label: "裁剪",
        title: "裁剪并生成新节点",
        icon: () => <Scissors className="size-4" />,
        run: (node, handlers) => handlers.onCrop(node),
    },
    {
        id: "split",
        label: "切图",
        title: "按行列切分图片",
        icon: () => <Grid2x2 className="size-4" />,
        run: (node, handlers) => handlers.onSplit(node),
    },
    {
        id: "layerDecomposition",
        label: "分解图层",
        title: "AI 拆分图片图层",
        icon: () => <Layers3 className="size-4" />,
        run: (node, handlers) => handlers.onLayerDecomposition(node),
    },
    {
        id: "upscale",
        label: "放大",
        title: "放大图片分辨率",
        icon: () => <ZoomIn className="size-4" />,
        run: (node, handlers) => handlers.onUpscale(node),
    },
    {
        id: "angle",
        label: "多角度",
        title: "生成多角度视角",
        icon: () => <Camera className="size-4" />,
        run: (node, handlers) => handlers.onAngle(node),
    },
    {
        id: "panorama",
        label: "全景图",
        title: "以当前图片为参考创建全景图节点",
        icon: () => <Globe2 className="size-4" />,
        run: (node, handlers) => handlers.onPanorama?.(node),
    },
    {
        id: "lighting",
        label: "AI 打光",
        title: "AI 打光：调整光源方向、光色与影视光影预设",
        icon: () => <Sun className="size-4" />,
        run: (node, handlers) => handlers.onLighting(node),
    },
    {
        id: "emotion",
        label: "表情精调",
        title: "微调人物面部表情与眼神情绪",
        icon: () => <Smile className="size-4" />,
        run: (node, handlers) => handlers.onEmotion?.(node),
    },
    {
        id: "portraitTexture",
        label: "人像质感",
        title: "精细调节人景融合、光影、肤质、纹理与锐度",
        icon: () => <SlidersHorizontal className="size-4" />,
        run: (node, handlers) => handlers.onPortraitTexture?.(node),
    },
    {
        id: "view",
        label: "查看大图",
        title: "查看图片详情",
        icon: () => <Maximize2 className="size-4" />,
        run: (node, handlers) => handlers.onViewImage(node),
    },
    {
        id: "rotateClockwise",
        label: "向右转 90°",
        title: "向右转 90°",
        icon: () => <RotateCw className="size-4" />,
        run: (node, handlers) => handlers.onRotateImage(node, 1),
    },
    {
        id: "rotateCounterclockwise",
        label: "向左转 90°",
        title: "向左转 90°",
        icon: () => <RotateCcw className="size-4" />,
        run: (node, handlers) => handlers.onRotateImage(node, -1),
    },
    {
        id: "restoreImageOrientation",
        label: "恢复原方向",
        title: "恢复原方向",
        icon: () => <RefreshCw className="size-4" />,
        run: (node, handlers) => handlers.onRotateImage(node, 0),
    },
];

export function buildImageToolbarTools(node: CanvasNodeData, handlers: ImageToolHandlers) {
    return imageToolDefinitions.filter((tool) => {
        if (tool.id === "rotateClockwise" || tool.id === "rotateCounterclockwise") return canRotateCanvasImage(node);
        if (tool.id === "restoreImageOrientation") return canRotateCanvasImage(node) && Boolean(currentImageRotation(node)?.quarterTurns);
        return true;
    }).map((tool) => ({
        id: tool.id,
        label: resolveToolText(tool.label, node),
        title: resolveToolText(tool.title, node),
        icon: tool.icon(node),
        active: tool.active?.(node),
        disabled: Boolean(handlers.imageToolReasons?.[tool.id]),
        disabledReason: handlers.imageToolReasons?.[tool.id],
        onClick: () => tool.run(node, handlers),
    }));
}

function resolveToolText(value: string | ((node: CanvasNodeData) => string), node: CanvasNodeData) {
    return typeof value === "function" ? value(node) : value;
}