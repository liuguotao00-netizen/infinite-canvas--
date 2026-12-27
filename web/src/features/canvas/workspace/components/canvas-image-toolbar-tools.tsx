import type { ReactNode } from "react";
import { Brush, Camera, FileText, Grid2x2, Layers3, Lock, LockOpen, Maximize2, RefreshCw, RotateCcw, RotateCw, Scissors, Upload, ZoomIn } from "lucide-react";

import { canRotateCanvasImage, currentImageRotation } from "@/features/canvas/lib/canvas-image-rotation";
import type { CanvasNodeData } from "@/shared/types/canvas";

export type ImageNodeActionToolId = "reversePrompt" | "replace" | "resize" | "maskEdit" | "textEdit" | "crop" | "split" | "layerDecomposition" | "upscale" | "angle" | "view" | "rotateClockwise" | "rotateCounterclockwise" | "restoreImageOrientation";

/** 收敛在「工具」二级菜单内的图片操作。 */
export const IMAGE_TOOLS_SUBMENU_IDS = [
    "rotateCounterclockwise",
    "rotateClockwise",
    "crop",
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

/** 「工具」下拉内的分组与顺序（参考构图/方向/画质/拆分）。 */
const IMAGE_TOOLS_MENU_GROUPS: { label: string; toolIds: readonly ImageNodeActionToolId[] }[] = [
    { label: "构图与尺寸", toolIds: ["crop"] },
    { label: "方向校正", toolIds: ["rotateCounterclockwise", "rotateClockwise", "restoreImageOrientation"] },
    { label: "画质增强", toolIds: ["upscale"] },
    { label: "拆分与查看", toolIds: ["split", "view"] },
];

export function groupImageToolbarSubmenuTools(items: ImageToolbarSubmenuTool[]) {
    const byId = new Map(items.map((item) => [item.id, item]));
    return IMAGE_TOOLS_MENU_GROUPS.map((group) => ({
        label: group.label,
        items: group.toolIds.map((id) => byId.get(id)).filter((item): item is ImageToolbarSubmenuTool => Boolean(item)),
    })).filter((group) => group.items.length > 0);
}

type ImageToolHandlers = {
    onUpload: (node: CanvasNodeData) => void;
    onToggleFreeResize: (node: CanvasNodeData) => void;
    onMaskEdit: (node: CanvasNodeData) => void;
    onTextEdit: (node: CanvasNodeData) => void;
    onLayerDecomposition: (node: CanvasNodeData) => void;
    onCrop: (node: CanvasNodeData) => void;
    onSplit: (node: CanvasNodeData) => void;
    onUpscale: (node: CanvasNodeData) => void;
    onAngle: (node: CanvasNodeData) => void;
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
        id: "resize",
        label: (node) => (node.metadata?.freeResize ? "自由比例" : "锁定比例"),
        title: (node) => (node.metadata?.freeResize ? "切换为等比缩放" : "切换为自由比例"),
        icon: (node) => (node.metadata?.freeResize ? <LockOpen className="size-4" /> : <Lock className="size-4" />),
        active: (node) => Boolean(node.metadata?.freeResize),
        run: (node, handlers) => handlers.onToggleFreeResize(node),
    },
    {
        id: "maskEdit",
        label: "局部编辑",
        title: "对图片进行局部修改",
        icon: () => <Brush className="size-4" />,
        run: (node, handlers) => handlers.onMaskEdit(node),
    },
    {
        id: "textEdit",
        label: "文字编辑",
        title: "识别图片文字并修改",
        icon: () => <FileText className="size-4" />,
        run: (node, handlers) => handlers.onTextEdit(node),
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
        title: "生成角度",
        icon: () => <Camera className="size-4" />,
        run: (node, handlers) => handlers.onAngle(node),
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