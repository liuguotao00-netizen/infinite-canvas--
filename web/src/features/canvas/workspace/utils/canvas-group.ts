import { getCanvasHiddenNodeIds } from "@/features/canvas/lib/canvas-selection";
import { CanvasNodeType, type CanvasGroupAccentColor, type CanvasNodeData, type Position } from "@/shared/types/canvas";

export { getCanvasHiddenNodeIds };

export const GROUP_PADDING = 24;
/** 分组折叠态固定高度（紧凑标题栏 + 子节点数量徽章）。 */
export const GROUP_COLLAPSED_HEIGHT = 56;
const GROUP_DEFAULT_EXPANDED_HEIGHT = 480;

type CanvasGroupAccentPalette = {
    bg: string;
    border: string;
    headerBg: string;
    title: string;
    badgeBg: string;
    badgeText: string;
};

type CanvasGroupAccentStyle = {
    label: string;
    dot: string;
    light: CanvasGroupAccentPalette;
    dark: CanvasGroupAccentPalette;
};

export const CANVAS_GROUP_ACCENT_ORDER: readonly CanvasGroupAccentColor[] = [
    "blue",
    "green",
    "violet",
    "amber",
    "rose",
    "teal",
    "slate",
];

/** 分组 7 色语义背板样式表（分别提供浅色/深色画布背景、边框、标题强调色与徽章色）。 */
export const CANVAS_GROUP_ACCENT_STYLES: Record<CanvasGroupAccentColor, CanvasGroupAccentStyle> = {
    blue: {
        label: "蓝色",
        dot: "#3b82f6",
        light: {
            bg: "rgba(59, 130, 246, 0.08)",
            border: "rgba(59, 130, 246, 0.36)",
            headerBg: "rgba(59, 130, 246, 0.12)",
            title: "#1d4ed8",
            badgeBg: "rgba(59, 130, 246, 0.16)",
            badgeText: "#1e40af",
        },
        dark: {
            bg: "rgba(59, 130, 246, 0.12)",
            border: "rgba(96, 165, 250, 0.42)",
            headerBg: "rgba(59, 130, 246, 0.18)",
            title: "#93c5fd",
            badgeBg: "rgba(59, 130, 246, 0.24)",
            badgeText: "#bfdbfe",
        },
    },
    green: {
        label: "绿色",
        dot: "#10b981",
        light: {
            bg: "rgba(16, 185, 129, 0.08)",
            border: "rgba(16, 185, 129, 0.36)",
            headerBg: "rgba(16, 185, 129, 0.12)",
            title: "#047857",
            badgeBg: "rgba(16, 185, 129, 0.16)",
            badgeText: "#065f46",
        },
        dark: {
            bg: "rgba(16, 185, 129, 0.12)",
            border: "rgba(52, 211, 153, 0.42)",
            headerBg: "rgba(16, 185, 129, 0.18)",
            title: "#6ee7b7",
            badgeBg: "rgba(16, 185, 129, 0.24)",
            badgeText: "#a7f3d0",
        },
    },
    violet: {
        label: "紫色",
        dot: "#8b5cf6",
        light: {
            bg: "rgba(139, 92, 246, 0.08)",
            border: "rgba(139, 92, 246, 0.36)",
            headerBg: "rgba(139, 92, 246, 0.12)",
            title: "#6d28d9",
            badgeBg: "rgba(139, 92, 246, 0.16)",
            badgeText: "#5b21b6",
        },
        dark: {
            bg: "rgba(139, 92, 246, 0.13)",
            border: "rgba(167, 139, 250, 0.44)",
            headerBg: "rgba(139, 92, 246, 0.2)",
            title: "#c4b5fd",
            badgeBg: "rgba(139, 92, 246, 0.26)",
            badgeText: "#ddd6fe",
        },
    },
    amber: {
        label: "琥珀",
        dot: "#f59e0b",
        light: {
            bg: "rgba(245, 158, 11, 0.09)",
            border: "rgba(245, 158, 11, 0.38)",
            headerBg: "rgba(245, 158, 11, 0.14)",
            title: "#b45309",
            badgeBg: "rgba(245, 158, 11, 0.18)",
            badgeText: "#92400e",
        },
        dark: {
            bg: "rgba(245, 158, 11, 0.12)",
            border: "rgba(251, 191, 36, 0.42)",
            headerBg: "rgba(245, 158, 11, 0.18)",
            title: "#fcd34d",
            badgeBg: "rgba(245, 158, 11, 0.24)",
            badgeText: "#fde68a",
        },
    },
    rose: {
        label: "玫红",
        dot: "#f43f5e",
        light: {
            bg: "rgba(244, 63, 94, 0.08)",
            border: "rgba(244, 63, 94, 0.36)",
            headerBg: "rgba(244, 63, 94, 0.12)",
            title: "#be123c",
            badgeBg: "rgba(244, 63, 94, 0.16)",
            badgeText: "#9f1239",
        },
        dark: {
            bg: "rgba(244, 63, 94, 0.12)",
            border: "rgba(251, 113, 133, 0.42)",
            headerBg: "rgba(244, 63, 94, 0.18)",
            title: "#fda4af",
            badgeBg: "rgba(244, 63, 94, 0.24)",
            badgeText: "#fecdd3",
        },
    },
    teal: {
        label: "青色",
        dot: "#14b8a6",
        light: {
            bg: "rgba(20, 184, 166, 0.08)",
            border: "rgba(20, 184, 166, 0.36)",
            headerBg: "rgba(20, 184, 166, 0.12)",
            title: "#0f766e",
            badgeBg: "rgba(20, 184, 166, 0.16)",
            badgeText: "#115e59",
        },
        dark: {
            bg: "rgba(20, 184, 166, 0.12)",
            border: "rgba(45, 212, 191, 0.42)",
            headerBg: "rgba(20, 184, 166, 0.18)",
            title: "#5eead4",
            badgeBg: "rgba(20, 184, 166, 0.24)",
            badgeText: "#99f6e4",
        },
    },
    slate: {
        label: "石板灰",
        dot: "#64748b",
        light: {
            bg: "rgba(100, 116, 139, 0.08)",
            border: "rgba(100, 116, 139, 0.34)",
            headerBg: "rgba(100, 116, 139, 0.11)",
            title: "#334155",
            badgeBg: "rgba(100, 116, 139, 0.15)",
            badgeText: "#334155",
        },
        dark: {
            bg: "rgba(148, 163, 184, 0.11)",
            border: "rgba(148, 163, 184, 0.36)",
            headerBg: "rgba(148, 163, 184, 0.16)",
            title: "#cbd5e1",
            badgeBg: "rgba(148, 163, 184, 0.22)",
            badgeText: "#e2e8f0",
        },
    },
};

export function resolveCanvasGroupAccentPalette(
    accentColor: CanvasGroupAccentColor | undefined,
    mode: "light" | "dark",
): CanvasGroupAccentPalette | null {
    if (!accentColor) return null;
    const style = CANVAS_GROUP_ACCENT_STYLES[accentColor];
    if (!style) return null;
    return mode === "dark" ? style.dark : style.light;
}

/** 返回所有属于已折叠分组的子节点 ID 集合（不修改节点数据，仅供渲染层与连线层过滤）。 */
export function getHiddenNodeIdsByCollapsedGroups(nodes: CanvasNodeData[]): Set<string> {
    const collapsedGroupIds = new Set<string>();
    for (const node of nodes) {
        if (node.type === CanvasNodeType.Group && node.metadata?.collapsed) {
            collapsedGroupIds.add(node.id);
        }
    }
    const hidden = new Set<string>();
    if (!collapsedGroupIds.size) return hidden;
    for (const node of nodes) {
        if (node.type !== CanvasNodeType.Group && node.metadata?.groupId && collapsedGroupIds.has(node.metadata.groupId)) {
            hidden.add(node.id);
        }
    }
    return hidden;
}

/** 统计指定分组内的子节点数量（不含分组本身）。 */
export function getGroupChildCount(nodes: CanvasNodeData[], groupId: string): number {
    let count = 0;
    for (const node of nodes) {
        if (node.type !== CanvasNodeType.Group && node.metadata?.groupId === groupId) {
            count += 1;
        }
    }
    return count;
}

/**
 * 切换指定分组的折叠/展开态：
 * - 折叠时保存 expandedHeight = group.height，将 height 收起为 GROUP_COLLAPSED_HEIGHT，metadata.collapsed = true；
 * - 展开时优先恢复 expandedHeight，缺失或无效时根据组内子节点边界重算；
 * - 绝不修改或删除任何子节点数据。
 */
export function toggleGroupCollapsedNodes(nodes: CanvasNodeData[], groupId: string): CanvasNodeData[] {
    const target = nodes.find((node) => node.id === groupId && node.type === CanvasNodeType.Group);
    if (!target) return nodes;
    const collapsing = !target.metadata?.collapsed;
    if (collapsing) {
        const savedHeight = Number.isFinite(target.height) && target.height > GROUP_COLLAPSED_HEIGHT
            ? target.height
            : target.metadata?.expandedHeight && target.metadata.expandedHeight > GROUP_COLLAPSED_HEIGHT
                ? target.metadata.expandedHeight
                : GROUP_DEFAULT_EXPANDED_HEIGHT;
        return nodes.map((node) => {
            if (node.id !== groupId) return node;
            return {
                ...node,
                height: GROUP_COLLAPSED_HEIGHT,
                metadata: {
                    ...node.metadata,
                    collapsed: true,
                    expandedHeight: savedHeight,
                },
            };
        });
    }

    const storedExpandedHeight = target.metadata?.expandedHeight;
    let restoredHeight: number;
    if (typeof storedExpandedHeight === "number" && Number.isFinite(storedExpandedHeight) && storedExpandedHeight > GROUP_COLLAPSED_HEIGHT) {
        restoredHeight = storedExpandedHeight;
    } else {
        const children = nodes.filter((node) => node.type !== CanvasNodeType.Group && node.metadata?.groupId === groupId);
        if (children.length > 0) {
            const bounds = getNodeBounds(children);
            restoredHeight = Math.max(GROUP_COLLAPSED_HEIGHT + GROUP_PADDING * 2, Math.ceil(bounds.bottom - target.position.y + GROUP_PADDING));
        } else {
            restoredHeight = GROUP_DEFAULT_EXPANDED_HEIGHT;
        }
    }

    return nodes.map((node) => {
        if (node.id !== groupId) return node;
        return {
            ...node,
            height: restoredHeight,
            metadata: {
                ...node.metadata,
                collapsed: false,
            },
        };
    });
}

/**
 * 平移指定分组及其全部未锁定子节点（无论分组当前是否处于折叠态，隐藏子节点均同步平移，
 * 确保展开后组内所有节点相对位置 100% 不偏移）。
 */
export function moveGroupWithChildren(nodes: CanvasNodeData[], groupId: string, dx: number, dy: number): CanvasNodeData[] {
    if (dx === 0 && dy === 0) return nodes;
    const target = nodes.find((node) => node.id === groupId && node.type === CanvasNodeType.Group);
    if (!target || target.metadata?.locked) return nodes;
    return nodes.map((node) => {
        const isTargetGroup = node.id === groupId;
        const isGroupChild = node.type !== CanvasNodeType.Group && node.metadata?.groupId === groupId && !node.metadata?.locked;
        if (!isTargetGroup && !isGroupChild) return node;
        return {
            ...node,
            position: {
                x: node.position.x + dx,
                y: node.position.y + dy,
            },
        };
    });
}

export type CanvasGroupDropIndex = {
    groups: CanvasNodeData[];
};

/** 拖动开始时一次性构建分组索引，避免每次鼠标事件全量扫描节点（跳过已折叠分组）。 */
export function buildCanvasGroupDropIndex(nodes: CanvasNodeData[]): CanvasGroupDropIndex {
    return {
        groups: nodes.filter((node) => node.type === CanvasNodeType.Group && !node.metadata?.collapsed).reverse(),
    };
}

export function findGroupDropTargetFromIndex(
    index: CanvasGroupDropIndex | null,
    draggedNodes: CanvasNodeData[],
    movedIds: ReadonlySet<string>,
    offset: Position,
): CanvasNodeData | null {
    if (!index || !index.groups.length) return null;
    if (draggedNodes.some((node) => movedIds.has(node.id) && node.type === CanvasNodeType.Group)) return null;
    const movingNodes = draggedNodes.filter((node) => movedIds.has(node.id) && !node.metadata?.locked && node.type !== CanvasNodeType.Group);
    if (!movingNodes.length) return null;
    return index.groups.find((group) => {
        if (movedIds.has(group.id) || group.metadata?.collapsed) return false;
        return movingNodes.some((node) => {
            const centerX = node.position.x + offset.x + node.width / 2;
            const centerY = node.position.y + offset.y + node.height / 2;
            return centerX >= group.position.x && centerX <= group.position.x + group.width && centerY >= group.position.y && centerY <= group.position.y + group.height;
        });
    }) || null;
}

export function getNodeBounds(nodes: CanvasNodeData[]) {
    return nodes.reduce(
        (bounds, node) => ({
            left: Math.min(bounds.left, node.position.x),
            top: Math.min(bounds.top, node.position.y),
            right: Math.max(bounds.right, node.position.x + node.width),
            bottom: Math.max(bounds.bottom, node.position.y + node.height),
        }),
        { left: Infinity, top: Infinity, right: -Infinity, bottom: -Infinity },
    );
}

export function snapNodesIntoGroup(movedIds: Set<string>, nodes: CanvasNodeData[], group: CanvasNodeData) {
    const movingNodes = nodes.filter((node) => movedIds.has(node.id) && !node.metadata?.locked && node.type !== CanvasNodeType.Group);
    if (!movingNodes.length) return nodes;

    const bounds = getNodeBounds(movingNodes);
    const left = group.position.x + GROUP_PADDING;
    const top = group.position.y + GROUP_PADDING;
    const right = group.position.x + group.width - GROUP_PADDING;
    const bottom = group.position.y + group.height - GROUP_PADDING;
    const dx = bounds.left < left ? left - bounds.left : bounds.right > right ? right - bounds.right : 0;
    const dy = bounds.top < top ? top - bounds.top : bounds.bottom > bottom ? bottom - bounds.bottom : 0;

    return nodes.map((node) => {
        if (node.metadata?.locked || !movedIds.has(node.id) || node.type === CanvasNodeType.Group) return node;
        return {
            ...node,
            position: { x: node.position.x + dx, y: node.position.y + dy },
            metadata: { ...node.metadata, groupId: group.id },
        };
    });
}

export function findContainingGroupId(node: CanvasNodeData, nodes: CanvasNodeData[]) {
    const centerX = node.position.x + node.width / 2;
    const centerY = node.position.y + node.height / 2;
    return [...nodes]
        .reverse()
        .find(
            (group) =>
                group.type === CanvasNodeType.Group &&
                !group.metadata?.collapsed &&
                centerX >= group.position.x &&
                centerX <= group.position.x + group.width &&
                centerY >= group.position.y &&
                centerY <= group.position.y + group.height,
        )?.id;
}

/**
 * 判断节点是否归属任意分组（包含已折叠分组）：
 * 优先按显式 metadata.groupId 核验目标分组存在性，再回退展开态几何包含判定，
 * 避免自动整理等操作误把折叠分组内的隐藏子节点当成组外自由节点甩飞。
 */
export function isNodeInsideAnyGroup(node: CanvasNodeData, nodes: readonly CanvasNodeData[]): boolean {
    if (node.type === CanvasNodeType.Group) return false;
    const explicitGroupId = node.metadata?.groupId;
    if (explicitGroupId && nodes.some((item) => item.id === explicitGroupId && item.type === CanvasNodeType.Group)) {
        return true;
    }
    return Boolean(findContainingGroupId(node, nodes as CanvasNodeData[]));
}
