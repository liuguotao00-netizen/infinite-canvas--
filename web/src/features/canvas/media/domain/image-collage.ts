export type CanvasCollageImageItem = {
    id: string;
    title: string;
    src: string;
    storageKey?: string;
    width?: number;
    height?: number;
};

export type CollageAspectRatio = "auto" | "1:1" | "4:3" | "3:4" | "16:9" | "9:16";
export type CollageBackgroundId = "white" | "transparent" | "warm" | "charcoal" | "navy" | "black";

type CollageBackgroundSpec = {
    id: CollageBackgroundId;
    label: string;
    fill?: string;
    swatch: string;
};

export const COLLAGE_BACKGROUNDS: readonly CollageBackgroundSpec[] = [
    { id: "white", label: "纯白", fill: "#ffffff", swatch: "#ffffff" },
    { id: "transparent", label: "透明", swatch: "transparent" },
    { id: "warm", label: "暖白", fill: "#f6f2ea", swatch: "#f6f2ea" },
    { id: "charcoal", label: "炭灰", fill: "#27272a", swatch: "#27272a" },
    { id: "navy", label: "藏青", fill: "#0f172a", swatch: "#0f172a" },
    { id: "black", label: "纯黑", fill: "#09090b", swatch: "#09090b" },
] as const;

export const COLLAGE_ASPECT_OPTIONS: ReadonlyArray<{ value: CollageAspectRatio; label: string; ratio?: number }> = [
    { value: "auto", label: "自适应" },
    { value: "1:1", label: "1:1", ratio: 1 },
    { value: "4:3", label: "4:3", ratio: 4 / 3 },
    { value: "3:4", label: "3:4", ratio: 3 / 4 },
    { value: "16:9", label: "16:9", ratio: 16 / 9 },
    { value: "9:16", label: "9:16", ratio: 9 / 16 },
];

type NormalizedSlotRect = {
    x: number;
    y: number;
    width: number;
    height: number;
};

export type CollageLayoutPreset = {
    id: string;
    label: string;
    kind: "grid" | "stitch-vertical" | "stitch-horizontal";
    /** 非长图模式下各槽位在内容区 [0, 1] 内的归一化矩形坐标。 */
    rects?: readonly NormalizedSlotRect[];
};

export type CollageSlotState = {
    itemId: string;
    /** 裁切焦点归一化水平偏移，范围 [-1, 1]。 */
    offsetX: number;
    /** 裁切焦点归一化垂直偏移，范围 [-1, 1]。 */
    offsetY: number;
    /** 格内额外缩放倍率，范围 [1, 3]。 */
    zoom: number;
};

type CollagePlanOptions = {
    layout: CollageLayoutPreset;
    aspectRatio: CollageAspectRatio;
    padding: number;
    gap: number;
    baseWidth: number;
    maxLongEdge?: number;
};

type CollageSlotPlan = {
    slotIndex: number;
    itemId: string;
    x: number;
    y: number;
    width: number;
    height: number;
};

export type CollageCanvasPlan = {
    width: number;
    height: number;
    slots: CollageSlotPlan[];
};

const MAX_COLLAGE_LONG_EDGE = 4096;
export const MIN_COLLAGE_ZOOM = 1;
export const MAX_COLLAGE_ZOOM = 3;

export function isStitchLayout(layout: Pick<CollageLayoutPreset, "kind"> | undefined): boolean {
    return layout?.kind === "stitch-vertical" || layout?.kind === "stitch-horizontal";
}

function buildUniformGridRects(count: number, columns: number): NormalizedSlotRect[] {
    const cols = Math.max(1, Math.min(columns, count));
    const rows = Math.max(1, Math.ceil(count / cols));
    const rects: NormalizedSlotRect[] = [];
    for (let i = 0; i < count; i += 1) {
        const row = Math.floor(i / cols);
        const isLastRow = row === rows - 1;
        const itemsInRow = isLastRow ? count - row * cols : cols;
        const col = i - row * cols;
        rects.push({
            x: col / itemsInRow,
            y: row / rows,
            width: 1 / itemsInRow,
            height: 1 / rows,
        });
    }
    return rects;
}

/** 按实际图片张数（2–9+）返回可用版式模板：含杂志不对称版式、等分宫格及竖向/横向无缝长图拼接。 */
export function getCollageLayoutsForCount(rawCount: number): CollageLayoutPreset[] {
    const count = Math.max(2, Math.floor(rawCount));
    const presets: CollageLayoutPreset[] = [];

    if (count === 2) {
        presets.push(
            { id: "2-side", label: "左右双图", kind: "grid", rects: [{ x: 0, y: 0, width: 0.5, height: 1 }, { x: 0.5, y: 0, width: 0.5, height: 1 }] },
            { id: "2-stack", label: "上下双图", kind: "grid", rects: [{ x: 0, y: 0, width: 1, height: 0.5 }, { x: 0, y: 0.5, width: 1, height: 0.5 }] },
            { id: "2-focus", label: "左主右副", kind: "grid", rects: [{ x: 0, y: 0, width: 0.65, height: 1 }, { x: 0.65, y: 0, width: 0.35, height: 1 }] },
        );
    } else if (count === 3) {
        presets.push(
            { id: "3-left-hero", label: "左大右二", kind: "grid", rects: [{ x: 0, y: 0, width: 0.58, height: 1 }, { x: 0.58, y: 0, width: 0.42, height: 0.5 }, { x: 0.58, y: 0.5, width: 0.42, height: 0.5 }] },
            { id: "3-top-hero", label: "上大下二", kind: "grid", rects: [{ x: 0, y: 0, width: 1, height: 0.58 }, { x: 0, y: 0.58, width: 0.5, height: 0.42 }, { x: 0.5, y: 0.58, width: 0.5, height: 0.42 }] },
            { id: "3-columns", label: "三列横排", kind: "grid", rects: buildUniformGridRects(3, 3) },
        );
    } else if (count === 4) {
        presets.push(
            { id: "4-grid", label: "四宫格", kind: "grid", rects: buildUniformGridRects(4, 2) },
            { id: "4-left-hero", label: "左一右三", kind: "grid", rects: [{ x: 0, y: 0, width: 0.56, height: 1 }, { x: 0.56, y: 0, width: 0.44, height: 1 / 3 }, { x: 0.56, y: 1 / 3, width: 0.44, height: 1 / 3 }, { x: 0.56, y: 2 / 3, width: 0.44, height: 1 / 3 }] },
            { id: "4-top-hero", label: "上一底三", kind: "grid", rects: [{ x: 0, y: 0, width: 1, height: 0.6 }, { x: 0, y: 0.6, width: 1 / 3, height: 0.4 }, { x: 1 / 3, y: 0.6, width: 1 / 3, height: 0.4 }, { x: 2 / 3, y: 0.6, width: 1 / 3, height: 0.4 }] },
        );
    } else if (count === 5) {
        presets.push(
            {
                id: "5-top-two",
                label: "上二下三",
                kind: "grid",
                rects: [
                    { x: 0, y: 0, width: 0.5, height: 0.54 },
                    { x: 0.5, y: 0, width: 0.5, height: 0.54 },
                    { x: 0, y: 0.54, width: 1 / 3, height: 0.46 },
                    { x: 1 / 3, y: 0.54, width: 1 / 3, height: 0.46 },
                    { x: 2 / 3, y: 0.54, width: 1 / 3, height: 0.46 },
                ],
            },
            {
                id: "5-left-hero",
                label: "左主右四",
                kind: "grid",
                rects: [
                    { x: 0, y: 0, width: 0.5, height: 1 },
                    { x: 0.5, y: 0, width: 0.25, height: 0.5 },
                    { x: 0.75, y: 0, width: 0.25, height: 0.5 },
                    { x: 0.5, y: 0.5, width: 0.25, height: 0.5 },
                    { x: 0.75, y: 0.5, width: 0.25, height: 0.5 },
                ],
            },
            { id: "5-grid", label: "三列网格", kind: "grid", rects: buildUniformGridRects(5, 3) },
        );
    } else if (count === 6) {
        presets.push(
            { id: "6-grid-3x2", label: "三列两行", kind: "grid", rects: buildUniformGridRects(6, 3) },
            { id: "6-grid-2x3", label: "两列三行", kind: "grid", rects: buildUniformGridRects(6, 2) },
            {
                id: "6-hero",
                label: "焦点六格",
                kind: "grid",
                rects: [
                    { x: 0, y: 0, width: 2 / 3, height: 2 / 3 },
                    { x: 2 / 3, y: 0, width: 1 / 3, height: 1 / 3 },
                    { x: 2 / 3, y: 1 / 3, width: 1 / 3, height: 1 / 3 },
                    { x: 0, y: 2 / 3, width: 1 / 3, height: 1 / 3 },
                    { x: 1 / 3, y: 2 / 3, width: 1 / 3, height: 1 / 3 },
                    { x: 2 / 3, y: 2 / 3, width: 1 / 3, height: 1 / 3 },
                ],
            },
        );
    } else {
        const defaultCols = count <= 9 ? 3 : 4;
        presets.push(
            { id: `${count}-grid-${defaultCols}`, label: `${defaultCols} 列宫格`, kind: "grid", rects: buildUniformGridRects(count, defaultCols) },
            { id: `${count}-grid-2`, label: "2 列网格", kind: "grid", rects: buildUniformGridRects(count, 2) },
        );
        if (count >= 7) {
            presets.push({ id: `${count}-grid-4`, label: "4 列网格", kind: "grid", rects: buildUniformGridRects(count, 4) });
        }
    }

    presets.push(
        { id: "stitch-vertical", label: "竖向长图", kind: "stitch-vertical" },
        { id: "stitch-horizontal", label: "横向长图", kind: "stitch-horizontal" },
    );
    return presets;
}

export function createInitialCollageSlots(items: readonly CanvasCollageImageItem[]): CollageSlotState[] {
    return items.map((item) => ({ itemId: item.id, offsetX: 0, offsetY: 0, zoom: 1 }));
}

export function clampCollageOffset(value: number): number {
    if (!Number.isFinite(value)) return 0;
    return Math.max(-1, Math.min(1, value));
}

export function zoomCollageSlot(slot: CollageSlotState, nextZoom: number): CollageSlotState {
    const zoom = Number.isFinite(nextZoom) ? Math.max(MIN_COLLAGE_ZOOM, Math.min(MAX_COLLAGE_ZOOM, Math.round(nextZoom * 100) / 100)) : 1;
    return { ...slot, zoom };
}

export function swapCollageSlots(slots: readonly CollageSlotState[], fromIndex: number, toIndex: number): CollageSlotState[] {
    if (fromIndex === toIndex || fromIndex < 0 || toIndex < 0 || fromIndex >= slots.length || toIndex >= slots.length) {
        return [...slots];
    }
    const next = [...slots];
    const tmp = next[fromIndex]!;
    next[fromIndex] = next[toIndex]!;
    next[toIndex] = tmp;
    return next;
}

export function shuffleCollageSlots(slots: readonly CollageSlotState[], random: () => number = Math.random): CollageSlotState[] {
    if (slots.length < 2) return [...slots];
    const next = [...slots];
    for (let i = next.length - 1; i > 0; i -= 1) {
        const j = Math.floor(random() * (i + 1));
        const tmp = next[i]!;
        next[i] = next[j]!;
        next[j] = tmp;
    }
    // 保证洗牌结果至少有一格发生位置变化
    if (next.every((slot, index) => slot.itemId === slots[index]?.itemId)) {
        return swapCollageSlots(next, 0, 1);
    }
    return next;
}

export function resetCollageSlots(slots: readonly CollageSlotState[]): CollageSlotState[] {
    return slots.map((slot) => ({ ...slot, offsetX: 0, offsetY: 0, zoom: 1 }));
}

function itemAspectRatio(item: CanvasCollageImageItem | undefined): number {
    if (item?.width && item?.height && item.width > 0 && item.height > 0) {
        return Math.max(0.25, Math.min(4, item.width / item.height));
    }
    return 1;
}

/** 计算最终拼图画布与每个槽位的精确像素坐标（支持等分、不对称模板及横/竖长图无缝拼接）。 */
export function computeCollagePlan(
    slots: readonly CollageSlotState[],
    itemsById: ReadonlyMap<string, CanvasCollageImageItem>,
    options: CollagePlanOptions,
): CollageCanvasPlan {
    const padding = Math.max(0, Math.round(options.padding));
    const gap = Math.max(0, Math.round(options.gap));
    const maxLongEdge = options.maxLongEdge ?? MAX_COLLAGE_LONG_EDGE;
    const baseWidth = Math.max(240, Math.min(maxLongEdge, Math.round(options.baseWidth)));

    if (options.layout.kind === "stitch-vertical") {
        const innerWidth = Math.max(64, baseWidth - padding * 2);
        let cursorY = padding;
        const planned: CollageSlotPlan[] = [];
        slots.forEach((slot, index) => {
            const ratio = itemAspectRatio(itemsById.get(slot.itemId));
            const height = Math.max(48, Math.round(innerWidth / ratio));
            planned.push({ slotIndex: index, itemId: slot.itemId, x: padding, y: cursorY, width: innerWidth, height });
            cursorY += height + (index < slots.length - 1 ? gap : 0);
        });
        const totalHeight = Math.max(120, cursorY + padding);
        return clampPlanToMaxLongEdge({ width: baseWidth, height: totalHeight, slots: planned }, maxLongEdge);
    }

    if (options.layout.kind === "stitch-horizontal") {
        const rowHeight = Math.max(180, Math.round(baseWidth * 0.62));
        let cursorX = padding;
        const planned: CollageSlotPlan[] = [];
        slots.forEach((slot, index) => {
            const ratio = itemAspectRatio(itemsById.get(slot.itemId));
            const width = Math.max(48, Math.round(rowHeight * ratio));
            planned.push({ slotIndex: index, itemId: slot.itemId, x: cursorX, y: padding, width, height: rowHeight });
            cursorX += width + (index < slots.length - 1 ? gap : 0);
        });
        const totalWidth = Math.max(120, cursorX + padding);
        const totalHeight = rowHeight + padding * 2;
        return clampPlanToMaxLongEdge({ width: totalWidth, height: totalHeight, slots: planned }, maxLongEdge);
    }

    const rects = options.layout.rects?.length === slots.length ? options.layout.rects : buildUniformGridRects(slots.length, Math.min(3, slots.length));
    const aspectSpec = COLLAGE_ASPECT_OPTIONS.find((item) => item.value === options.aspectRatio);
    const ratio = aspectSpec?.ratio ?? 1;
    const width = baseWidth;
    const height = Math.max(180, Math.round(width / ratio));
    const innerWidth = Math.max(64, width - padding * 2);
    const innerHeight = Math.max(64, height - padding * 2);
    const halfGap = gap / 2;

    const planned: CollageSlotPlan[] = slots.map((slot, index) => {
        const rect = rects[index]!;
        const leftInset = rect.x > 0.001 ? halfGap : 0;
        const rightInset = rect.x + rect.width < 0.999 ? halfGap : 0;
        const topInset = rect.y > 0.001 ? halfGap : 0;
        const bottomInset = rect.y + rect.height < 0.999 ? halfGap : 0;
        const x = padding + rect.x * innerWidth + leftInset;
        const y = padding + rect.y * innerHeight + topInset;
        const slotWidth = Math.max(16, rect.width * innerWidth - leftInset - rightInset);
        const slotHeight = Math.max(16, rect.height * innerHeight - topInset - bottomInset);
        return { slotIndex: index, itemId: slot.itemId, x, y, width: slotWidth, height: slotHeight };
    });

    return clampPlanToMaxLongEdge({ width, height, slots: planned }, maxLongEdge);
}

function clampPlanToMaxLongEdge(plan: CollageCanvasPlan, maxLongEdge: number): CollageCanvasPlan {
    const longEdge = Math.max(plan.width, plan.height);
    if (longEdge <= maxLongEdge) return plan;
    const scale = maxLongEdge / longEdge;
    return {
        width: Math.max(1, Math.round(plan.width * scale)),
        height: Math.max(1, Math.round(plan.height * scale)),
        slots: plan.slots.map((slot) => ({
            ...slot,
            x: slot.x * scale,
            y: slot.y * scale,
            width: Math.max(1, slot.width * scale),
            height: Math.max(1, slot.height * scale),
        })),
    };
}
