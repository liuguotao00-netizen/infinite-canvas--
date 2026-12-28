import type { CanvasSpatialBounds, CanvasSpatialIndex } from "@/features/canvas/lib/canvas-spatial-index";
import type { CanvasConnection, CanvasConnectionStyle, CanvasNodeData, Position } from "@/shared/types/canvas";

export type { CanvasConnectionStyle };

/** 连线样式选项清单：工具栏与渲染层共用的单一权威定义。 */
export const CANVAS_CONNECTION_STYLE_OPTIONS: ReadonlyArray<{
    value: CanvasConnectionStyle;
    label: string;
}> = [
    { value: "bezier", label: "曲线" },
    { value: "step", label: "折线" },
    { value: "straight", label: "直线" },
];

/** 连线几何命中的基础屏幕像素容差（与旧 SVG strokeWidth=16 的半宽一致）。 */
export const CANVAS_CONNECTION_HIT_TOLERANCE_PX = 8;

/** 连线悬停/点击/右键命中的唯一权威屏蔽选择器：放行 Group 空白背板以允许组内与穿组连线交互，同时屏蔽普通节点、分组标题栏与浮层控件。 */
export const CANVAS_CONNECTION_HIT_BLOCKER_SELECTOR =
    '[data-node-id]:not([data-node-type="group"]), [data-canvas-no-zoom], [data-group-header]';

const STEP_CORNER_RADIUS = 8;
const STEP_STUB_LENGTH = 28;
const STEP_LOOPBACK_CLEARANCE = 72;
const BEZIER_HIT_SEGMENTS = 16;

type Point2D = { x: number; y: number };

/** 规范化任意外部/远端输入为合法连线样式，非法或空值统一兜底 "bezier"。 */
export function normalizeCanvasConnectionStyle(value: unknown): CanvasConnectionStyle {
    if (value === "step" || value === "straight" || value === "bezier") return value;
    return "bezier";
}

function dedupeCollinearPoints(raw: readonly Point2D[]): Point2D[] {
    const deduped: Point2D[] = [];
    for (const point of raw) {
        const previous = deduped[deduped.length - 1];
        if (previous && Math.hypot(point.x - previous.x, point.y - previous.y) < 0.01) continue;
        deduped.push(point);
    }
    if (deduped.length <= 2) return deduped;
    const simplified: Point2D[] = [deduped[0]!];
    for (let i = 1; i < deduped.length - 1; i += 1) {
        const prev = simplified[simplified.length - 1]!;
        const curr = deduped[i]!;
        const next = deduped[i + 1]!;
        const cross = (curr.x - prev.x) * (next.y - curr.y) - (curr.y - prev.y) * (next.x - curr.x);
        if (Math.abs(cross) < 0.01) continue;
        simplified.push(curr);
    }
    simplified.push(deduped[deduped.length - 1]!);
    return simplified;
}

function buildRoundedPolylinePath(points: readonly Point2D[], cornerRadius: number): string {
    const clean = dedupeCollinearPoints(points);
    if (clean.length === 0) return "";
    if (clean.length === 1) return `M ${clean[0]!.x} ${clean[0]!.y}`;
    if (clean.length === 2) return `M ${clean[0]!.x} ${clean[0]!.y} L ${clean[1]!.x} ${clean[1]!.y}`;

    const segments: string[] = [`M ${clean[0]!.x} ${clean[0]!.y}`];
    for (let i = 1; i < clean.length - 1; i += 1) {
        const prev = clean[i - 1]!;
        const curr = clean[i]!;
        const next = clean[i + 1]!;
        const dx1 = curr.x - prev.x;
        const dy1 = curr.y - prev.y;
        const dx2 = next.x - curr.x;
        const dy2 = next.y - curr.y;
        const len1 = Math.hypot(dx1, dy1);
        const len2 = Math.hypot(dx2, dy2);
        const radius = Math.min(cornerRadius, len1 / 2, len2 / 2);
        if (radius <= 0.01) {
            segments.push(`L ${curr.x} ${curr.y}`);
            continue;
        }
        const beforeX = curr.x - (dx1 / len1) * radius;
        const beforeY = curr.y - (dy1 / len1) * radius;
        const afterX = curr.x + (dx2 / len2) * radius;
        const afterY = curr.y + (dy2 / len2) * radius;
        segments.push(`L ${beforeX} ${beforeY} Q ${curr.x} ${curr.y} ${afterX} ${afterY}`);
    }
    const last = clean[clean.length - 1]!;
    segments.push(`L ${last.x} ${last.y}`);
    return segments.join(" ");
}

/** 计算正交折线（step）连线的唯一权威折点序列，供路径渲染与几何命中测试共用。 */
export function buildStepConnectionPoints(startX: number, startY: number, endX: number, endY: number): Point2D[] {
    const dx = endX - startX;
    const dy = endY - startY;
    if (Math.abs(dy) < 1 && dx >= 0) {
        return [
            { x: startX, y: startY },
            { x: endX, y: endY },
        ];
    }
    if (dx >= STEP_STUB_LENGTH * 2) {
        const midX = startX + dx / 2;
        return dedupeCollinearPoints([
            { x: startX, y: startY },
            { x: midX, y: startY },
            { x: midX, y: endY },
            { x: endX, y: endY },
        ]);
    }
    // 反向回连或水平间距过窄：从端口向外引出短臂并沿外侧通道绕行，避开源/目标节点本体。
    const outX = startX + STEP_STUB_LENGTH;
    const inX = endX - STEP_STUB_LENGTH;
    const midY =
        Math.abs(dy) >= STEP_LOOPBACK_CLEARANCE * 2
            ? startY + dy / 2
            : dy < 0
              ? Math.min(startY, endY) - STEP_LOOPBACK_CLEARANCE
              : Math.max(startY, endY) + STEP_LOOPBACK_CLEARANCE;
    return dedupeCollinearPoints([
        { x: startX, y: startY },
        { x: outX, y: startY },
        { x: outX, y: midY },
        { x: inX, y: midY },
        { x: inX, y: endY },
        { x: endX, y: endY },
    ]);
}

function buildStepConnectionPath(startX: number, startY: number, endX: number, endY: number): string {
    return buildRoundedPolylinePath(buildStepConnectionPoints(startX, startY, endX, endY), STEP_CORNER_RADIUS);
}

/**
 * 唯一连线 SVG Path 几何引擎（SVG 层 / Leafer 图形层 / 连线草稿层三层共用）：
 * - bezier：平滑三次贝塞尔曲线（默认）；
 * - straight：两点直线；
 * - step：8px 圆角正交折线，反向回连时自动绕行避开节点本体。
 */
export function buildCanvasConnectionPathD(
    startX: number,
    startY: number,
    endX: number,
    endY: number,
    style?: CanvasConnectionStyle,
): string {
    const resolved = normalizeCanvasConnectionStyle(style);
    if (resolved === "straight") {
        return `M ${startX} ${startY} L ${endX} ${endY}`;
    }
    if (resolved === "step") {
        return buildStepConnectionPath(startX, startY, endX, endY);
    }
    const curvature = Math.max(Math.abs(endX - startX) * 0.5, 50);
    return `M ${startX} ${startY} C ${startX + curvature} ${startY}, ${endX - curvature} ${endY}, ${endX} ${endY}`;
}

function distancePointToSegmentSq(px: number, py: number, x1: number, y1: number, x2: number, y2: number): number {
    const dx = x2 - x1;
    const dy = y2 - y1;
    const lenSq = dx * dx + dy * dy;
    if (lenSq <= 1e-9) {
        const ox = px - x1;
        const oy = py - y1;
        return ox * ox + oy * oy;
    }
    const t = Math.max(0, Math.min(1, ((px - x1) * dx + (py - y1) * dy) / lenSq));
    const projX = x1 + t * dx;
    const projY = y1 + t * dy;
    const ox = px - projX;
    const oy = py - projY;
    return ox * ox + oy * oy;
}

function distancePointToPolylineSq(px: number, py: number, points: readonly Point2D[], tolerance: number): number {
    if (points.length === 0) return Infinity;
    if (points.length === 1) {
        const ox = px - points[0]!.x;
        const oy = py - points[0]!.y;
        return ox * ox + oy * oy;
    }
    let minX = points[0]!.x;
    let maxX = minX;
    let minY = points[0]!.y;
    let maxY = minY;
    for (let i = 1; i < points.length; i += 1) {
        const pt = points[i]!;
        if (pt.x < minX) minX = pt.x;
        if (pt.x > maxX) maxX = pt.x;
        if (pt.y < minY) minY = pt.y;
        if (pt.y > maxY) maxY = pt.y;
    }
    if (px < minX - tolerance || px > maxX + tolerance || py < minY - tolerance || py > maxY + tolerance) {
        return Infinity;
    }
    let best = Infinity;
    for (let i = 0; i < points.length - 1; i += 1) {
        const a = points[i]!;
        const b = points[i + 1]!;
        const dSq = distancePointToSegmentSq(px, py, a.x, a.y, b.x, b.y);
        if (dSq < best) best = dSq;
    }
    return best;
}

function distancePointToCubicBezierSq(
    px: number,
    py: number,
    startX: number,
    startY: number,
    endX: number,
    endY: number,
    tolerance: number,
): number {
    const curvature = Math.max(Math.abs(endX - startX) * 0.5, 50);
    const cp1x = startX + curvature;
    const cp1y = startY;
    const cp2x = endX - curvature;
    const cp2y = endY;

    // 控制点凸包 AABB 粗筛：三次贝塞尔曲线必位于 4 个控制点的凸包之内，零漏判快速剔除远处候选。
    const minX = Math.min(startX, cp1x, cp2x, endX) - tolerance;
    const maxX = Math.max(startX, cp1x, cp2x, endX) + tolerance;
    const minY = Math.min(startY, cp1y, cp2y, endY) - tolerance;
    const maxY = Math.max(startY, cp1y, cp2y, endY) + tolerance;
    if (px < minX || px > maxX || py < minY || py > maxY) return Infinity;

    let prevX = startX;
    let prevY = startY;
    let best = Infinity;
    for (let i = 1; i <= BEZIER_HIT_SEGMENTS; i += 1) {
        const t = i / BEZIER_HIT_SEGMENTS;
        const u = 1 - t;
        const u2 = u * u;
        const t2 = t * t;
        const curX = u2 * u * startX + 3 * u2 * t * cp1x + 3 * u * t2 * cp2x + t2 * t * endX;
        const curY = u2 * u * startY + 3 * u2 * t * cp1y + 3 * u * t2 * cp2y + t2 * t * endY;
        const dSq = distancePointToSegmentSq(px, py, prevX, prevY, curX, curY);
        if (dSq < best) best = dSq;
        prevX = curX;
        prevY = curY;
    }
    return best;
}

function unionBounds(a: CanvasSpatialBounds, b: CanvasSpatialBounds): CanvasSpatialBounds {
    return {
        left: Math.min(a.left, b.left),
        top: Math.min(a.top, b.top),
        right: Math.max(a.right, b.right),
        bottom: Math.max(a.bottom, b.bottom),
    };
}

function bezierControlBounds(startX: number, startY: number, endX: number, endY: number): CanvasSpatialBounds {
    const curvature = Math.max(Math.abs(endX - startX) * 0.5, 50);
    const cp1x = startX + curvature;
    const cp2x = endX - curvature;
    return {
        left: Math.min(startX, cp1x, cp2x, endX),
        top: Math.min(startY, endY),
        right: Math.max(startX, cp1x, cp2x, endX),
        bottom: Math.max(startY, endY),
    };
}

function stepPolylineBounds(startX: number, startY: number, endX: number, endY: number): CanvasSpatialBounds {
    const points = buildStepConnectionPoints(startX, startY, endX, endY);
    let left = startX;
    let right = startX;
    let top = startY;
    let bottom = startY;
    for (const point of points) {
        if (point.x < left) left = point.x;
        if (point.x > right) right = point.x;
        if (point.y < top) top = point.y;
        if (point.y > bottom) bottom = point.y;
    }
    return { left, top, right, bottom };
}

function ensureNonDegenerateBounds(bounds: CanvasSpatialBounds): CanvasSpatialBounds {
    // 水平或垂直连线可能产生零厚度包围盒，而空间索引要求 right > left && bottom > top；
    // 为退化轴补充 1px 最小线宽半厚（±0.5），避免被 normalizeBounds 丢弃。
    const halfStroke = 0.5;
    return {
        left: bounds.right <= bounds.left ? bounds.left - halfStroke : bounds.left,
        right: bounds.right <= bounds.left ? bounds.right + halfStroke : bounds.right,
        top: bounds.bottom <= bounds.top ? bounds.top - halfStroke : bounds.top,
        bottom: bounds.bottom <= bounds.top ? bounds.bottom + halfStroke : bounds.bottom,
    };
}

/**
 * 精确计算连线的几何空间包络（供空间索引建桶使用）：
 * - straight：两端点精确包围盒；
 * - step：基于 buildStepConnectionPoints 全部折点极值（覆盖任意反向回连外绕通道）；
 * - bezier：基于端点与两控制点凸包极值（覆盖任意跨度反向回连外凸段）；
 * - 未指定 style 时返回 bezier 与 step 的精确联合包络，支持零重建动态切换连线样式且 100% 必中零漏判。
 */
export function connectionGeometryBounds(
    from: Pick<CanvasNodeData, "position" | "width" | "height">,
    to: Pick<CanvasNodeData, "position" | "width" | "height">,
    style?: CanvasConnectionStyle,
): CanvasSpatialBounds {
    const startX = from.position.x + from.width;
    const startY = from.position.y + from.height / 2;
    const endX = to.position.x;
    const endY = to.position.y + to.height / 2;

    if (style === "straight") {
        return ensureNonDegenerateBounds({
            left: Math.min(startX, endX),
            top: Math.min(startY, endY),
            right: Math.max(startX, endX),
            bottom: Math.max(startY, endY),
        });
    }
    if (style === "step") {
        return ensureNonDegenerateBounds(stepPolylineBounds(startX, startY, endX, endY));
    }
    if (style === "bezier") {
        return ensureNonDegenerateBounds(bezierControlBounds(startX, startY, endX, endY));
    }
    return ensureNonDegenerateBounds(
        unionBounds(
            bezierControlBounds(startX, startY, endX, endY),
            stepPolylineBounds(startX, startY, endX, endY),
        ),
    );
}

/**
 * 连线纯数学几何命中检测（零 DOM 依赖，与路径生成共用唯一几何源）：
 * - 先由 connectionSpatialIndex 粗筛候选连线（空间索引已按精确控制点/折点包络建桶，直接以 tolerance 扩边即零漏判）；
 * - 按 straight / step / bezier 精确求点到曲线最短距离；
 * - 返回距离 <= tolerance 且距离最近的单条 connectionId，未命中返回 null。
 */
export function hitTestCanvasConnections(params: {
    point: Position;
    tolerance: number;
    connectionSpatialIndex: CanvasSpatialIndex<{ connection: CanvasConnection }>;
    connectionsById: ReadonlyMap<string, CanvasConnection>;
    nodeById: ReadonlyMap<string, CanvasNodeData>;
    connectionStyle?: CanvasConnectionStyle;
}): string | null {
    const { point, tolerance, connectionSpatialIndex, connectionsById, nodeById, connectionStyle } = params;
    if (!Number.isFinite(point.x) || !Number.isFinite(point.y) || !Number.isFinite(tolerance) || tolerance <= 0) {
        return null;
    }
    if (connectionsById.size === 0) return null;

    const style = normalizeCanvasConnectionStyle(connectionStyle);
    const candidates = connectionSpatialIndex.query({
        left: point.x - tolerance,
        top: point.y - tolerance,
        right: point.x + tolerance,
        bottom: point.y + tolerance,
    });
    if (candidates.length === 0) return null;

    const toleranceSq = tolerance * tolerance;
    let bestId: string | null = null;
    let bestDistanceSq = toleranceSq;

    for (const candidate of candidates) {
        const connection = connectionsById.get(candidate.connection.id);
        if (!connection) continue;
        const from = nodeById.get(connection.fromNodeId);
        const to = nodeById.get(connection.toNodeId);
        if (!from || !to) continue;

        const startX = from.position.x + from.width;
        const startY = from.position.y + from.height / 2;
        const endX = to.position.x;
        const endY = to.position.y + to.height / 2;

        let distSq: number;
        if (style === "straight") {
            const minX = Math.min(startX, endX) - tolerance;
            const maxX = Math.max(startX, endX) + tolerance;
            const minY = Math.min(startY, endY) - tolerance;
            const maxY = Math.max(startY, endY) + tolerance;
            if (point.x < minX || point.x > maxX || point.y < minY || point.y > maxY) continue;
            distSq = distancePointToSegmentSq(point.x, point.y, startX, startY, endX, endY);
        } else if (style === "step") {
            distSq = distancePointToPolylineSq(point.x, point.y, buildStepConnectionPoints(startX, startY, endX, endY), tolerance);
        } else {
            distSq = distancePointToCubicBezierSq(point.x, point.y, startX, startY, endX, endY, tolerance);
        }

        if (distSq <= bestDistanceSq) {
            // 严格距离更近优先，或首次恰好落在容差边界上（bestId === null）时命中。
            if (bestId === null || distSq < bestDistanceSq) {
                bestDistanceSq = distSq;
                bestId = connection.id;
            }
        }
    }

    return bestId;
}
