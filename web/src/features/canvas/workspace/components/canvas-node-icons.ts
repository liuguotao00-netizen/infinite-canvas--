import {
    FolderOpen,
    Globe2,
    Image as ImageIcon,
    Layers3,
    Music2,
    Palette,
    Settings2,
    ShoppingBag,
    StickyNote,
    Type,
    UserRound,
    Video,
    WandSparkles,
    type LucideIcon,
} from "lucide-react";

import { CanvasNodeType } from "@/shared/types/canvas";

/**
 * 画布节点类型 -> Lucide 图标的唯一编译期映射：
 * - 独立于纯数据层 editor/node-registry.ts，保持注册表零 React/Lucide 依赖；
 * - 通过 `satisfies Record<CanvasNodeType, LucideIcon>` 强制新增节点类型时编译期补齐图标。
 */
const CANVAS_NODE_TYPE_ICONS = {
    [CanvasNodeType.Text]: Type,
    [CanvasNodeType.Note]: StickyNote,
    [CanvasNodeType.Image]: ImageIcon,
    [CanvasNodeType.Video]: Video,
    [CanvasNodeType.Audio]: Music2,
    [CanvasNodeType.Panorama]: Globe2,
    [CanvasNodeType.Character]: UserRound,
    [CanvasNodeType.Product]: ShoppingBag,
    [CanvasNodeType.ColorGrade]: Palette,
    [CanvasNodeType.MediaConversion]: WandSparkles,
    [CanvasNodeType.Director]: Layers3,
    [CanvasNodeType.Config]: Settings2,
    [CanvasNodeType.Group]: FolderOpen,
} as const satisfies Record<CanvasNodeType, LucideIcon>;

/** 读取节点类型对应的权威展示图标。 */
export function getCanvasNodeIcon(type: CanvasNodeType): LucideIcon {
    return CANVAS_NODE_TYPE_ICONS[type] ?? ImageIcon;
}
