import type { CanvasSpatialBounds, CanvasSpatialIndex } from "@/features/canvas/lib/canvas-spatial-index";
import type { CanvasNodeData, Position, ViewportTransform } from "@/shared/types/canvas";
import { getHiddenNodeIdsByCollapsedGroups, getNodeBounds } from "./canvas-group";

export type CanvasAlignmentBounds = CanvasSpatialBounds;

/** 精准区间对齐参考线（绝不贯穿全屏，带所有接触锚点用于绘制端点小叉）。 */
export type CanvasAlignmentGuideLine = {
    orientation: "vertical" | "horizontal";
    position: number;
    start: number;
    end: number;
    anchors: Position[];
};

/** 等距间距引导线与洋红胶囊数据（bandStart/bandEnd 供高亮带精准贴合相邻节点面对面重叠区间）。 */
export type CanvasSpacingGuide = {
    orientation: "horizontal" | "vertical";
    start: number;
    end: number;
    cross: number;
    gap: number;
    bandStart?: number;
    bandEnd?: number;
};

/** 推送给 Leafer 渲染层的对齐参考覆盖层。 */
export type CanvasAlignmentOverlay = {
    lines: CanvasAlignmentGuideLine[];
    spacings: CanvasSpacingGuide[];
};

type CanvasAlignmentTarget = {
    id: string;
    left: number;
    top: number;
    right: number;
    bottom: number;
    centerX: number;
    centerY: number;
};

export type CanvasAlignmentContextOptions = {
    spatialIndex?: CanvasSpatialIndex<string> | null;
    nodeById?: ReadonlyMap<string, CanvasNodeData> | null;
    viewport?: ViewportTransform | null;
    viewportSize?: { width: number; height: number } | null;
    activeBounds?: CanvasAlignmentBounds | null;
    hiddenIds?: ReadonlySet<string> | null;
};

export type CanvasAlignmentContext = {
    movingBounds: CanvasAlignmentBounds;
    targets: CanvasAlignmentTarget[];
};

type CanvasDragAlignmentResult = {
    delta: Position;
    snappedBounds: CanvasAlignmentBounds;
    overlay: CanvasAlignmentOverlay;
};

export type CanvasResizeCorner = "top-left" | "top-right" | "bottom-left" | "bottom-right";

type CanvasResizeRect = {
    position: Position;
    width: number;
    height: number;
};

type CanvasResizeAlignmentResult = {
    rect: CanvasResizeRect;
    overlay: CanvasAlignmentOverlay;
};

/** 单次对齐最多保留的邻近候选数，确保千节点画布单帧计算严格低于 0.2ms。 */
export const MAX_ALIGNMENT_TARGETS = 120;
const SNAP_THRESHOLD_PX = 7;
const MATCH_EPSILON = 0.5;
const MIN_SPACING_GAP = 0.5;
const MIN_SCALE = 0.05;
const MIN_QUERY_PADDING = 240;

const EMPTY_OVERLAY: CanvasAlignmentOverlay = { lines: [], spacings: [] };

type RectGeometry = {
    id: string;
    left: number;
    top: number;
    right: number;
    bottom: number;
    centerX: number;
    centerY: number;
};

type GuideMatchKind = "edge" | "center";

function isValidBounds(bounds: CanvasAlignmentBounds | null | undefined): bounds is CanvasAlignmentBounds {
    if (!bounds) return false;
    return (
        Number.isFinite(bounds.left) &&
        Number.isFinite(bounds.top) &&
        Number.isFinite(bounds.right) &&
        Number.isFinite(bounds.bottom) &&
        bounds.right > bounds.left &&
        bounds.bottom > bounds.top
    );
}

function expandBounds(bounds: CanvasAlignmentBounds, pad: number): CanvasAlignmentBounds {
    return {
        left: bounds.left - pad,
        top: bounds.top - pad,
        right: bounds.right + pad,
        bottom: bounds.bottom + pad,
    };
}

function unionBounds(a: CanvasAlignmentBounds, b: CanvasAlignmentBounds): CanvasAlignmentBounds {
    return {
        left: Math.min(a.left, b.left),
        top: Math.min(a.top, b.top),
        right: Math.max(a.right, b.right),
        bottom: Math.max(a.bottom, b.bottom),
    };
}

function toTarget(node: CanvasNodeData): CanvasAlignmentTarget | null {
    const left = node.position.x;
    const top = node.position.y;
    const width = node.width;
    const height = node.height;
    if (![left, top, width, height].every(Number.isFinite) || width <= 0 || height <= 0) return null;
    const right = left + width;
    const bottom = top + height;
    return {
        id: node.id,
        left,
        top,
        right,
        bottom,
        centerX: (left + right) / 2,
        centerY: (top + bottom) / 2,
    };
}

function boundsToRectGeometry(bounds: CanvasAlignmentBounds): RectGeometry {
    return {
        id: "__active__",
        left: bounds.left,
        top: bounds.top,
        right: bounds.right,
        bottom: bounds.bottom,
        centerX: (bounds.left + bounds.right) / 2,
        centerY: (bounds.top + bounds.bottom) / 2,
    };
}

function resizeRectToBounds(rect: CanvasResizeRect): CanvasAlignmentBounds {
    return {
        left: rect.position.x,
        top: rect.position.y,
        right: rect.position.x + rect.width,
        bottom: rect.position.y + rect.height,
    };
}

function isHiddenBatchChildFast(node: CanvasNodeData, nodeById: ReadonlyMap<string, CanvasNodeData>): boolean {
    const rootId = node.metadata?.batchRootId;
    if (!rootId) return false;
    const root = nodeById.get(rootId);
    return Boolean(root && !root.metadata?.imageBatchExpanded);
}

/**
 * 构造拖拽/缩放共用的对齐查询上下文：
 * - 统一排除 excludedIds、外部 hiddenIds、折叠分组隐藏子节点与未展开批量图子节点（根治幽灵吸附）；
 * - 具备空间索引 + 视口信息时以扩展视口与活跃包围盒的并集做 O(1) 网格裁剪；
 * - 候选超限时按距 activeBounds 中心距离截取最近的 MAX_ALIGNMENT_TARGETS 个。
 */
export function createCanvasAlignmentContext(
    nodes: CanvasNodeData[],
    excludedIds: ReadonlySet<string>,
    options?: CanvasAlignmentContextOptions,
): CanvasAlignmentContext | null {
    const nodeById: ReadonlyMap<string, CanvasNodeData> = options?.nodeById ?? new Map(nodes.map((node) => [node.id, node]));
    const collapsedHiddenIds = getHiddenNodeIdsByCollapsedGroups(nodes);
    const extraHiddenIds = options?.hiddenIds ?? null;

    const isHiddenNode = (node: CanvasNodeData) =>
        Boolean(extraHiddenIds?.has(node.id)) || collapsedHiddenIds.has(node.id) || isHiddenBatchChildFast(node, nodeById);

    let activeBounds: CanvasAlignmentBounds | null = isValidBounds(options?.activeBounds) ? options.activeBounds : null;
    if (!activeBounds) {
        const movingVisibleNodes = nodes.filter((node) => excludedIds.has(node.id) && !isHiddenNode(node));
        if (!movingVisibleNodes.length) return null;
        const computed = getNodeBounds(movingVisibleNodes);
        if (!isValidBounds(computed)) return null;
        activeBounds = computed;
    }

    let candidateNodes: CanvasNodeData[];
    const spatialIndex = options?.spatialIndex;
    const viewport = options?.viewport;
    const viewportSize = options?.viewportSize;
    if (spatialIndex && viewport && viewportSize && viewportSize.width > 0 && viewportSize.height > 0) {
        const scale = Math.max(viewport.k || 1, MIN_SCALE);
        const pad = Math.max(MIN_QUERY_PADDING / scale, MIN_QUERY_PADDING);
        const vLeft = -(viewport.x || 0) / scale;
        const vTop = -(viewport.y || 0) / scale;
        const viewportWorld: CanvasAlignmentBounds = {
            left: vLeft,
            top: vTop,
            right: vLeft + viewportSize.width / scale,
            bottom: vTop + viewportSize.height / scale,
        };
        const queryBounds = unionBounds(expandBounds(viewportWorld, pad), expandBounds(activeBounds, pad));
        const seen = new Set<string>();
        candidateNodes = [];
        for (const id of spatialIndex.query(queryBounds)) {
            if (seen.has(id)) continue;
            seen.add(id);
            const node = nodeById.get(id);
            if (node) candidateNodes.push(node);
        }
    } else {
        candidateNodes = nodes;
    }

    const targets: CanvasAlignmentTarget[] = [];
    for (const node of candidateNodes) {
        if (excludedIds.has(node.id) || isHiddenNode(node)) continue;
        const target = toTarget(node);
        if (target) targets.push(target);
    }

    if (targets.length > MAX_ALIGNMENT_TARGETS) {
        const refX = (activeBounds.left + activeBounds.right) / 2;
        const refY = (activeBounds.top + activeBounds.bottom) / 2;
        targets.sort((a, b) => {
            const distA = (a.centerX - refX) ** 2 + (a.centerY - refY) ** 2;
            const distB = (b.centerX - refX) ** 2 + (b.centerY - refY) ** 2;
            return distA - distB;
        });
        targets.length = MAX_ALIGNMENT_TARGETS;
    }

    return { movingBounds: activeBounds, targets };
}

/** 投影是否有正区间重叠（用于同排/同列等距过滤）。 */
function overlapSpan(startA: number, endA: number, startB: number, endB: number): [number, number] | null {
    const start = Math.max(startA, startB);
    const end = Math.min(endA, endB);
    return end > start ? [start, end] : null;
}

/** 检测两节点之间在同一投影带内是否存在其他目标遮挡，避免跨越中间节点误连远端等距。 */
function hasBetweenBlocker(
    targets: readonly CanvasAlignmentTarget[],
    axis: "x" | "y",
    gapStart: number,
    gapEnd: number,
    bandStart: number,
    bandEnd: number,
    ignoreA: string,
    ignoreB: string,
): boolean {
    for (const other of targets) {
        if (other.id === ignoreA || other.id === ignoreB) continue;
        if (axis === "x") {
            if (other.right <= gapStart + MATCH_EPSILON || other.left >= gapEnd - MATCH_EPSILON) continue;
            if (Math.min(other.bottom, bandEnd) > Math.max(other.top, bandStart)) return true;
        } else {
            if (other.bottom <= gapStart + MATCH_EPSILON || other.top >= gapEnd - MATCH_EPSILON) continue;
            if (Math.min(other.right, bandEnd) > Math.max(other.left, bandStart)) return true;
        }
    }
    return false;
}

/** 在指定方向上寻找距参考矩形无遮挡的直接邻居（最多取最近的若干个保证复杂度受控）。 */
function findDirectNeighbors(
    allTargets: readonly CanvasAlignmentTarget[],
    ref: RectGeometry,
    axis: "x" | "y",
    side: "before" | "after",
    tolerance: number,
    maxCount = 8,
): CanvasAlignmentTarget[] {
    const candidates: CanvasAlignmentTarget[] = [];
    for (const target of allTargets) {
        if (target.id === ref.id) continue;
        if (axis === "x") {
            if (!overlapSpan(ref.top, ref.bottom, target.top, target.bottom)) continue;
            if (side === "before") {
                if (target.right <= ref.left + tolerance && target.centerX < ref.centerX) candidates.push(target);
            } else {
                if (target.left >= ref.right - tolerance && target.centerX > ref.centerX) candidates.push(target);
            }
        } else {
            if (!overlapSpan(ref.left, ref.right, target.left, target.right)) continue;
            if (side === "before") {
                if (target.bottom <= ref.top + tolerance && target.centerY < ref.centerY) candidates.push(target);
            } else {
                if (target.top >= ref.bottom - tolerance && target.centerY > ref.centerY) candidates.push(target);
            }
        }
    }

    if (axis === "x") {
        candidates.sort((a, b) => (side === "before" ? b.right - a.right : a.left - b.left));
    } else {
        candidates.sort((a, b) => (side === "before" ? b.bottom - a.bottom : a.top - b.top));
    }

    const direct: CanvasAlignmentTarget[] = [];
    for (const target of candidates) {
        const band = axis === "x"
            ? overlapSpan(ref.top, ref.bottom, target.top, target.bottom)
            : overlapSpan(ref.left, ref.right, target.left, target.right);
        if (!band) continue;
        const gapStart = axis === "x" ? (side === "before" ? target.right : ref.right) : (side === "before" ? target.bottom : ref.bottom);
        const gapEnd = axis === "x" ? (side === "before" ? ref.left : target.left) : (side === "before" ? ref.top : target.top);
        if (gapEnd > gapStart + MATCH_EPSILON && hasBetweenBlocker(allTargets, axis, gapStart, gapEnd, band[0], band[1], ref.id, target.id)) {
            continue;
        }
        direct.push(target);
        if (direct.length >= maxCount) break;
    }
    return direct;
}

/** 单轴求解拖拽期边/中线对齐候选（5 组配对：两两跨边 + 中线）。 */
function findBestDragEdgeDelta(moving: RectGeometry, targets: readonly CanvasAlignmentTarget[], axis: "x" | "y", threshold: number): number | undefined {
    const mStart = axis === "x" ? moving.left : moving.top;
    const mEnd = axis === "x" ? moving.right : moving.bottom;
    const mCenter = axis === "x" ? moving.centerX : moving.centerY;
    let best: number | undefined;

    const consider = (delta: number) => {
        const abs = Math.abs(delta);
        if (abs <= threshold && (best === undefined || abs < Math.abs(best))) best = delta;
    };

    for (const target of targets) {
        const tStart = axis === "x" ? target.left : target.top;
        const tEnd = axis === "x" ? target.right : target.bottom;
        const tCenter = axis === "x" ? target.centerX : target.centerY;
        consider(tStart - mStart);
        consider(tEnd - mStart);
        consider(tStart - mEnd);
        consider(tEnd - mEnd);
        consider(tCenter - mCenter);
    }
    return best;
}

/** 单轴求解拖拽期三类等距候选：居中夹缝 L-[M]-R、向右/下延续 A-B-[M]、向左/上延续 [M]-A-B。 */
function findBestDragSpacingDelta(moving: RectGeometry, targets: readonly CanvasAlignmentTarget[], axis: "x" | "y", threshold: number): number | undefined {
    const mStart = axis === "x" ? moving.left : moving.top;
    const mSize = axis === "x" ? moving.right - moving.left : moving.bottom - moving.top;
    const beforeNeighbors = findDirectNeighbors(targets, moving, axis, "before", threshold);
    const afterNeighbors = findDirectNeighbors(targets, moving, axis, "after", threshold);
    let best: number | undefined;

    const consider = (delta: number) => {
        const abs = Math.abs(delta);
        if (abs <= threshold && (best === undefined || abs < Math.abs(best))) best = delta;
    };

    // 1. 居中夹缝 L - [M] - R
    for (const leftNode of beforeNeighbors) {
        const leftEdge = axis === "x" ? leftNode.right : leftNode.bottom;
        for (const rightNode of afterNeighbors) {
            const rightEdge = axis === "x" ? rightNode.left : rightNode.top;
            const gap = (rightEdge - leftEdge - mSize) / 2;
            if (gap <= MIN_SPACING_GAP) continue;
            consider(leftEdge + gap - mStart);
        }
    }

    // 2. 向右/下延续 A - B - [M]
    for (const b of beforeNeighbors) {
        const bStart = axis === "x" ? b.left : b.top;
        const bEnd = axis === "x" ? b.right : b.bottom;
        const aList = findDirectNeighbors(targets, b, axis, "before", 0);
        for (const a of aList) {
            const aEnd = axis === "x" ? a.right : a.bottom;
            const gap = bStart - aEnd;
            if (gap <= MIN_SPACING_GAP) continue;
            consider(bEnd + gap - mStart);
        }
    }

    // 3. 向左/上延续 [M] - A - B
    for (const a of afterNeighbors) {
        const aStart = axis === "x" ? a.left : a.top;
        const aEnd = axis === "x" ? a.right : a.bottom;
        const bList = findDirectNeighbors(targets, a, axis, "after", 0);
        for (const b of bList) {
            const bStart = axis === "x" ? b.left : b.top;
            const gap = bStart - aEnd;
            if (gap <= MIN_SPACING_GAP) continue;
            consider(aStart - gap - mSize - mStart);
        }
    }

    return best;
}

function pickCloserDelta(edgeDelta: number | undefined, spacingDelta: number | undefined): number {
    if (edgeDelta === undefined && spacingDelta === undefined) return 0;
    if (edgeDelta === undefined) return spacingDelta!;
    if (spacingDelta === undefined) return edgeDelta;
    return Math.abs(spacingDelta) < Math.abs(edgeDelta) ? spacingDelta : edgeDelta;
}

function dedupeAnchors(anchors: Position[]): Position[] {
    const unique: Position[] = [];
    for (const point of anchors) {
        if (!unique.some((existing) => Math.abs(existing.x - point.x) <= MATCH_EPSILON && Math.abs(existing.y - point.y) <= MATCH_EPSILON)) {
            unique.push(point);
        }
    }
    return unique;
}

/**
 * 基于最终落定包围盒二次扫描全部候选，合并误差 <= 0.5px 的对齐边到同一条精准区间参考线。
 * allowedX / allowedY 用于缩放模式限制只检测活动边与中线，避免固定边误亮。
 */
function collectAlignmentLines(
    snapped: RectGeometry,
    targets: readonly CanvasAlignmentTarget[],
    options?: {
        activeXEdge?: "left" | "right";
        activeYEdge?: "top" | "bottom";
    },
): CanvasAlignmentGuideLine[] {
    type Bucket = {
        orientation: "vertical" | "horizontal";
        position: number;
        start: number;
        end: number;
        anchors: Position[];
    };

    const buckets: Bucket[] = [];
    const addMatch = (
        orientation: "vertical" | "horizontal",
        position: number,
        target: CanvasAlignmentTarget,
        kind: GuideMatchKind,
    ) => {
        let bucket = buckets.find((item) => item.orientation === orientation && Math.abs(item.position - position) <= MATCH_EPSILON);
        const spanStart = orientation === "vertical" ? Math.min(snapped.top, target.top) : Math.min(snapped.left, target.left);
        const spanEnd = orientation === "vertical" ? Math.max(snapped.bottom, target.bottom) : Math.max(snapped.right, target.right);
        if (!bucket) {
            bucket = { orientation, position, start: spanStart, end: spanEnd, anchors: [] };
            if (orientation === "vertical") {
                if (kind === "edge") bucket.anchors.push({ x: position, y: snapped.top }, { x: position, y: snapped.bottom });
                else bucket.anchors.push({ x: position, y: snapped.centerY });
            } else {
                if (kind === "edge") bucket.anchors.push({ x: snapped.left, y: position }, { x: snapped.right, y: position });
                else bucket.anchors.push({ x: snapped.centerX, y: position });
            }
            buckets.push(bucket);
        } else {
            bucket.start = Math.min(bucket.start, spanStart);
            bucket.end = Math.max(bucket.end, spanEnd);
        }

        if (orientation === "vertical") {
            if (kind === "edge") bucket.anchors.push({ x: bucket.position, y: target.top }, { x: bucket.position, y: target.bottom });
            else bucket.anchors.push({ x: bucket.position, y: target.centerY });
        } else {
            if (kind === "edge") bucket.anchors.push({ x: target.left, y: bucket.position }, { x: target.right, y: bucket.position });
            else bucket.anchors.push({ x: target.centerX, y: bucket.position });
        }
    };

    const checkLeft = !options?.activeXEdge || options.activeXEdge === "left";
    const checkRight = !options?.activeXEdge || options.activeXEdge === "right";
    const checkTop = !options?.activeYEdge || options.activeYEdge === "top";
    const checkBottom = !options?.activeYEdge || options.activeYEdge === "bottom";

    for (const target of targets) {
        if (checkLeft) {
            if (Math.abs(target.left - snapped.left) <= MATCH_EPSILON) addMatch("vertical", target.left, target, "edge");
            if (Math.abs(target.right - snapped.left) <= MATCH_EPSILON) addMatch("vertical", target.right, target, "edge");
        }
        if (checkRight) {
            if (Math.abs(target.left - snapped.right) <= MATCH_EPSILON) addMatch("vertical", target.left, target, "edge");
            if (Math.abs(target.right - snapped.right) <= MATCH_EPSILON) addMatch("vertical", target.right, target, "edge");
        }
        if (Math.abs(target.centerX - snapped.centerX) <= MATCH_EPSILON) {
            addMatch("vertical", target.centerX, target, "center");
        }

        if (checkTop) {
            if (Math.abs(target.top - snapped.top) <= MATCH_EPSILON) addMatch("horizontal", target.top, target, "edge");
            if (Math.abs(target.bottom - snapped.top) <= MATCH_EPSILON) addMatch("horizontal", target.bottom, target, "edge");
        }
        if (checkBottom) {
            if (Math.abs(target.top - snapped.bottom) <= MATCH_EPSILON) addMatch("horizontal", target.top, target, "edge");
            if (Math.abs(target.bottom - snapped.bottom) <= MATCH_EPSILON) addMatch("horizontal", target.bottom, target, "edge");
        }
        if (Math.abs(target.centerY - snapped.centerY) <= MATCH_EPSILON) {
            addMatch("horizontal", target.centerY, target, "center");
        }
    }

    return buckets.map((bucket) => ({
        orientation: bucket.orientation,
        position: bucket.position,
        start: bucket.start,
        end: bucket.end,
        anchors: dedupeAnchors(bucket.anchors),
    }));
}

function makeSpacingGuide(a: RectGeometry, b: RectGeometry, axis: "x" | "y"): CanvasSpacingGuide | null {
    const start = axis === "x" ? a.right : a.bottom;
    const end = axis === "x" ? b.left : b.top;
    const gap = end - start;
    if (gap <= MIN_SPACING_GAP) return null;
    const band = axis === "x"
        ? overlapSpan(a.top, a.bottom, b.top, b.bottom)
        : overlapSpan(a.left, a.right, b.left, b.right);
    if (!band) return null;
    return {
        orientation: axis === "x" ? "horizontal" : "vertical",
        start,
        end,
        cross: (band[0] + band[1]) / 2,
        gap,
        bandStart: band[0],
        bandEnd: band[1],
    };
}

/** 沿同轴向单侧继续展开等距链（如 A0 - A - B - [M] 或 [M] - A - B - B0）。 */
function extendSpacingChain(
    allTargets: readonly CanvasAlignmentTarget[],
    anchor: CanvasAlignmentTarget,
    axis: "x" | "y",
    side: "before" | "after",
    expectedGap: number,
    visited: Set<string>,
    out: CanvasSpacingGuide[],
) {
    const nextList = findDirectNeighbors(allTargets, anchor, axis, side, 0);
    for (const next of nextList) {
        if (visited.has(next.id)) continue;
        const guide = side === "before" ? makeSpacingGuide(next, anchor, axis) : makeSpacingGuide(anchor, next, axis);
        if (!guide || Math.abs(guide.gap - expectedGap) > MATCH_EPSILON) continue;
        visited.add(next.id);
        out.push(guide);
        extendSpacingChain(allTargets, next, axis, side, expectedGap, visited, out);
    }
}

/** 基于最终包围盒收集全部命中的等距链，并做精确去重。 */
function collectSpacingGuides(
    snapped: RectGeometry,
    targets: readonly CanvasAlignmentTarget[],
    options?: {
        activeXEdge?: "left" | "right";
        activeYEdge?: "top" | "bottom";
    },
): CanvasSpacingGuide[] {
    const collected: CanvasSpacingGuide[] = [];

    const collectAxis = (axis: "x" | "y", activeEdge?: "before" | "after") => {
        const beforeNeighbors = findDirectNeighbors(targets, snapped, axis, "before", 0);
        const afterNeighbors = findDirectNeighbors(targets, snapped, axis, "after", 0);
        const allowBefore = !activeEdge || activeEdge === "before";
        const allowAfter = !activeEdge || activeEdge === "after";

        // 1. 居中夹缝 L - [M] - R（左右两侧均有紧邻且间距相等，无论哪条活动边命中都会展示双侧）
        for (const leftNode of beforeNeighbors) {
            const leftGuide = makeSpacingGuide(leftNode, snapped, axis);
            if (!leftGuide) continue;
            for (const rightNode of afterNeighbors) {
                const rightGuide = makeSpacingGuide(snapped, rightNode, axis);
                if (!rightGuide || Math.abs(leftGuide.gap - rightGuide.gap) > MATCH_EPSILON) continue;
                const avgGap = (leftGuide.gap + rightGuide.gap) / 2;
                collected.push(leftGuide, rightGuide);
                extendSpacingChain(targets, leftNode, axis, "before", avgGap, new Set([snapped.id, leftNode.id, rightNode.id]), collected);
                extendSpacingChain(targets, rightNode, axis, "after", avgGap, new Set([snapped.id, leftNode.id, rightNode.id]), collected);
            }
        }

        // 2. 向右/下延续 ... - A - B - [M]
        if (allowBefore) {
            for (const b of beforeNeighbors) {
                const bmGuide = makeSpacingGuide(b, snapped, axis);
                if (!bmGuide) continue;
                const chain: CanvasSpacingGuide[] = [];
                extendSpacingChain(targets, b, axis, "before", bmGuide.gap, new Set([snapped.id, b.id]), chain);
                if (chain.length > 0) collected.push(bmGuide, ...chain);
            }
        }

        // 3. 向左/上延续 [M] - A - B - ...
        if (allowAfter) {
            for (const a of afterNeighbors) {
                const maGuide = makeSpacingGuide(snapped, a, axis);
                if (!maGuide) continue;
                const chain: CanvasSpacingGuide[] = [];
                extendSpacingChain(targets, a, axis, "after", maGuide.gap, new Set([snapped.id, a.id]), chain);
                if (chain.length > 0) collected.push(maGuide, ...chain);
            }
        }
    };

    collectAxis("x", options?.activeXEdge === "left" ? "before" : options?.activeXEdge === "right" ? "after" : undefined);
    collectAxis("y", options?.activeYEdge === "top" ? "before" : options?.activeYEdge === "bottom" ? "after" : undefined);

    const unique: CanvasSpacingGuide[] = [];
    for (const guide of collected) {
        const duplicate = unique.some(
            (existing) =>
                existing.orientation === guide.orientation &&
                Math.abs(existing.start - guide.start) <= MATCH_EPSILON &&
                Math.abs(existing.end - guide.end) <= MATCH_EPSILON &&
                Math.abs(existing.cross - guide.cross) <= MATCH_EPSILON,
        );
        if (!duplicate) unique.push(guide);
    }
    return unique;
}

/**
 * 拖拽期智能对齐与等距吸附计算：
 * - X/Y 双轴均支持 5 组跨边/中线吸附与三类等距吸附（居中夹缝、双向延续链）；
 * - 同轴同时命中边对齐与等距时取 |delta| 更小者；
 * - 落定 snappedBounds 后二次扫描全量候选输出精准区间线、接触锚点与所有等距胶囊。
 */
export function calculateCanvasAlignment(
    movingBounds: CanvasAlignmentBounds,
    context: CanvasAlignmentContext | null,
    scale: number,
): CanvasDragAlignmentResult {
    if (!context || !context.targets.length || !isValidBounds(movingBounds)) {
        return { delta: { x: 0, y: 0 }, snappedBounds: movingBounds, overlay: EMPTY_OVERLAY };
    }

    const threshold = SNAP_THRESHOLD_PX / Math.max(scale || 1, MIN_SCALE);
    const moving = boundsToRectGeometry(movingBounds);

    const edgeDx = findBestDragEdgeDelta(moving, context.targets, "x", threshold);
    const spacingDx = findBestDragSpacingDelta(moving, context.targets, "x", threshold);
    const dx = pickCloserDelta(edgeDx, spacingDx);

    const edgeDy = findBestDragEdgeDelta(moving, context.targets, "y", threshold);
    const spacingDy = findBestDragSpacingDelta(moving, context.targets, "y", threshold);
    const dy = pickCloserDelta(edgeDy, spacingDy);

    const snappedBounds: CanvasAlignmentBounds = {
        left: movingBounds.left + dx,
        top: movingBounds.top + dy,
        right: movingBounds.right + dx,
        bottom: movingBounds.bottom + dy,
    };
    const snapped = boundsToRectGeometry(snappedBounds);
    const lines = collectAlignmentLines(snapped, context.targets);
    const spacings = collectSpacingGuides(snapped, context.targets);

    return {
        delta: { x: dx, y: dy },
        snappedBounds,
        overlay: { lines, spacings },
    };
}

/** 单轴求解缩放期活动边目标坐标（跨边吸附 + 中线反推活动边 + 活动边等距吸附）。 */
function findBestResizeActiveEdge(
    raw: RectGeometry,
    targets: readonly CanvasAlignmentTarget[],
    axis: "x" | "y",
    activeEdge: "before" | "after",
    minSize: number,
    threshold: number,
): number | undefined {
    const rawPos = axis === "x" ? (activeEdge === "before" ? raw.left : raw.right) : (activeEdge === "before" ? raw.top : raw.bottom);
    const anchorPos = axis === "x" ? (activeEdge === "before" ? raw.right : raw.left) : (activeEdge === "before" ? raw.bottom : raw.top);
    let bestEdgePos: number | undefined;
    let bestSpacingPos: number | undefined;

    const isLegal = (candPos: number) => (activeEdge === "before" ? anchorPos - candPos >= minSize - 1e-6 : candPos - anchorPos >= minSize - 1e-6);

    const considerEdge = (candPos: number) => {
        if (!isLegal(candPos)) return;
        const abs = Math.abs(candPos - rawPos);
        if (abs <= threshold && (bestEdgePos === undefined || abs < Math.abs(bestEdgePos - rawPos))) {
            bestEdgePos = candPos;
        }
    };

    const considerSpacing = (candPos: number) => {
        if (!isLegal(candPos)) return;
        const abs = Math.abs(candPos - rawPos);
        if (abs <= threshold && (bestSpacingPos === undefined || abs < Math.abs(bestSpacingPos - rawPos))) {
            bestSpacingPos = candPos;
        }
    };

    // 1. 跨边吸附 + 2. 中线反推活动边
    for (const target of targets) {
        const tStart = axis === "x" ? target.left : target.top;
        const tEnd = axis === "x" ? target.right : target.bottom;
        const tCenter = axis === "x" ? target.centerX : target.centerY;
        considerEdge(tStart);
        considerEdge(tEnd);
        // 新中线 (anchorPos + candPos) / 2 === tCenter  =>  candPos = 2 * tCenter - anchorPos
        considerEdge(2 * tCenter - anchorPos);
    }

    // 3. 活动边等距吸附
    const beforeNeighbors = findDirectNeighbors(targets, raw, axis, "before", activeEdge === "before" ? threshold : 0);
    const afterNeighbors = findDirectNeighbors(targets, raw, axis, "after", activeEdge === "after" ? threshold : 0);

    if (activeEdge === "after") {
        // 固定边在 before（anchorPos），活动边在 after
        // 3a. 居中夹缝 L - [M] - R：利用固定边与 L 的当前间距推导 R 侧活动边位置
        for (const leftNode of beforeNeighbors) {
            const leftEdge = axis === "x" ? leftNode.right : leftNode.bottom;
            const gapL = anchorPos - leftEdge;
            if (gapL <= MIN_SPACING_GAP) continue;
            for (const rightNode of afterNeighbors) {
                const rightEdge = axis === "x" ? rightNode.left : rightNode.top;
                considerSpacing(rightEdge - gapL);
            }
        }
        // 3b. 向左/上延续 [M] - A - B：活动边距 A 的间距等于 A 与 B 的间距
        for (const a of afterNeighbors) {
            const aStart = axis === "x" ? a.left : a.top;
            const aEnd = axis === "x" ? a.right : a.bottom;
            for (const b of findDirectNeighbors(targets, a, axis, "after", 0)) {
                const bStart = axis === "x" ? b.left : b.top;
                const gap = bStart - aEnd;
                if (gap <= MIN_SPACING_GAP) continue;
                considerSpacing(aStart - gap);
            }
        }
    } else {
        // 固定边在 after（anchorPos），活动边在 before
        // 3a. 居中夹缝 L - [M] - R：利用固定边与 R 的当前间距推导 L 侧活动边位置
        for (const rightNode of afterNeighbors) {
            const rightEdge = axis === "x" ? rightNode.left : rightNode.top;
            const gapR = rightEdge - anchorPos;
            if (gapR <= MIN_SPACING_GAP) continue;
            for (const leftNode of beforeNeighbors) {
                const leftEdge = axis === "x" ? leftNode.right : leftNode.bottom;
                considerSpacing(leftEdge + gapR);
            }
        }
        // 3b. 向右/下延续 A - B - [M]：活动边距 B 的间距等于 A 与 B 的间距
        for (const b of beforeNeighbors) {
            const bStart = axis === "x" ? b.left : b.top;
            const bEnd = axis === "x" ? b.right : b.bottom;
            for (const a of findDirectNeighbors(targets, b, axis, "before", 0)) {
                const aEnd = axis === "x" ? a.right : a.bottom;
                const gap = bStart - aEnd;
                if (gap <= MIN_SPACING_GAP) continue;
                considerSpacing(bEnd + gap);
            }
        }
    }

    if (bestEdgePos === undefined && bestSpacingPos === undefined) return undefined;
    if (bestEdgePos === undefined) return bestSpacingPos;
    if (bestSpacingPos === undefined) return bestEdgePos;
    return Math.abs(bestSpacingPos - rawPos) < Math.abs(bestEdgePos - rawPos) ? bestSpacingPos : bestEdgePos;
}

/**
 * 缩放期智能对齐吸附：
 * - 仅吸附拖动手柄对应的活动边，对角固定锚点绝对不变；
 * - 支持自由缩放双轴独立吸附与等比缩放（ratio）双候选最小偏差择优；
 * - 基于最终尺寸合并双轴命中的所有参考线与等距胶囊。
 */
export function calculateResizeAlignment(
    rawRect: CanvasResizeRect,
    corner: CanvasResizeCorner,
    context: CanvasAlignmentContext | null,
    scale: number,
    ratio?: number,
    minWidth = 220,
    minHeight = 160,
): CanvasResizeAlignmentResult {
    if (!context || !context.targets.length || !(rawRect.width > 0) || !(rawRect.height > 0)) {
        return { rect: rawRect, overlay: EMPTY_OVERLAY };
    }

    const threshold = SNAP_THRESHOLD_PX / Math.max(scale || 1, MIN_SCALE);
    const activeXEdge: "left" | "right" = corner.endsWith("left") ? "left" : "right";
    const activeYEdge: "top" | "bottom" = corner.startsWith("top") ? "top" : "bottom";

    const anchorX = activeXEdge === "left" ? rawRect.position.x + rawRect.width : rawRect.position.x;
    const anchorY = activeYEdge === "top" ? rawRect.position.y + rawRect.height : rawRect.position.y;
    const raw = boundsToRectGeometry(resizeRectToBounds(rawRect));

    const snappedX = findBestResizeActiveEdge(raw, context.targets, "x", activeXEdge === "left" ? "before" : "after", minWidth, threshold);
    const snappedY = findBestResizeActiveEdge(raw, context.targets, "y", activeYEdge === "top" ? "before" : "after", minHeight, threshold);

    const buildRectFromSize = (width: number, height: number): CanvasResizeRect => ({
        width,
        height,
        position: {
            x: activeXEdge === "left" ? anchorX - width : anchorX,
            y: activeYEdge === "top" ? anchorY - height : anchorY,
        },
    });

    let finalRect: CanvasResizeRect = rawRect;
    const hasRatio = ratio !== undefined && Number.isFinite(ratio) && ratio > 0;

    if (hasRatio) {
        const candidates: Array<{ rect: CanvasResizeRect; deviation: number }> = [];
        if (snappedX !== undefined) {
            const width = activeXEdge === "left" ? anchorX - snappedX : snappedX - anchorX;
            const height = width / ratio;
            if (width >= minWidth - 1e-6 && height >= minHeight - 1e-6) {
                candidates.push({
                    rect: buildRectFromSize(width, height),
                    deviation: Math.hypot(width - rawRect.width, height - rawRect.height),
                });
            }
        }
        if (snappedY !== undefined) {
            const height = activeYEdge === "top" ? anchorY - snappedY : snappedY - anchorY;
            const width = height * ratio;
            if (width >= minWidth - 1e-6 && height >= minHeight - 1e-6) {
                candidates.push({
                    rect: buildRectFromSize(width, height),
                    deviation: Math.hypot(width - rawRect.width, height - rawRect.height),
                });
            }
        }
        if (candidates.length > 0) {
            candidates.sort((a, b) => a.deviation - b.deviation);
            finalRect = candidates[0].rect;
        }
    } else if (snappedX !== undefined || snappedY !== undefined) {
        const width = snappedX !== undefined ? (activeXEdge === "left" ? anchorX - snappedX : snappedX - anchorX) : rawRect.width;
        const height = snappedY !== undefined ? (activeYEdge === "top" ? anchorY - snappedY : snappedY - anchorY) : rawRect.height;
        finalRect = buildRectFromSize(Math.max(minWidth, width), Math.max(minHeight, height));
    }

    const finalGeo = boundsToRectGeometry(resizeRectToBounds(finalRect));
    const lines = collectAlignmentLines(finalGeo, context.targets, { activeXEdge, activeYEdge });
    const spacings = collectSpacingGuides(finalGeo, context.targets, { activeXEdge, activeYEdge });

    return {
        rect: finalRect,
        overlay: { lines, spacings },
    };
}
