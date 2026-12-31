import type { CanvasNodeData } from "@/shared/types/canvas";
import type { ReferenceImage } from "@/shared/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/shared/types/media";

type CanvasBatchMotionItem = {
    readonly x: number;
    readonly y: number;
    readonly index: number;
};

type CanvasMentionReferenceItem = {
    readonly id: string;
    readonly nodeId: string;
    readonly kind: string;
    readonly label: string;
    readonly title: string;
    readonly mentionToken?: string;
    readonly previewUrl?: string;
    readonly previewSource?: string;
    readonly storageKey?: string;
    readonly mimeType?: string;
    readonly text?: string;
    readonly active: boolean;
};

const EMPTY_CANVAS_REFERENCES: readonly never[] = Object.freeze([]);

type NodeGenerationInputItem = {
    readonly nodeId: string;
    readonly type: "text" | "image" | "video" | "audio";
    readonly title: string;
    readonly text?: string;
    readonly image?: ReferenceImage;
    readonly video?: ReferenceVideo;
    readonly audio?: ReferenceAudio;
};

type CanvasVideoFrameOptionItem = {
    readonly nodeId: string;
    readonly slotId?: string;
    readonly label: string;
    readonly previewUrl?: string;
    readonly storageKey?: string;
};

type CanvasVideoResourceOptionItem = {
    readonly nodeId: string;
    readonly slotId?: string;
    readonly audioSlot?: "character-voice";
    readonly kind: "text" | "image" | "video" | "audio" | "character";
    readonly label: string;
    readonly previewUrl?: string;
    readonly storageKey?: string;
    readonly text?: string;
};

function sameStringArray(left: readonly string[] | undefined, right: readonly string[] | undefined): boolean {
    if (left === right) return true;
    const leftLength = left?.length ?? 0;
    const rightLength = right?.length ?? 0;
    if (leftLength !== rightLength) return false;
    if (leftLength === 0) return true;
    for (let i = 0; i < leftLength; i += 1) {
        if (left![i] !== right![i]) return false;
    }
    return true;
}

function sameReferenceImage(left: ReferenceImage | undefined, right: ReferenceImage | undefined): boolean {
    if (left === right) return true;
    if (!left || !right) return false;
    return (
        left.id === right.id &&
        left.name === right.name &&
        left.type === right.type &&
        left.dataUrl === right.dataUrl &&
        left.url === right.url &&
        left.storageKey === right.storageKey &&
        left.role === right.role &&
        left.source === right.source &&
        left.temporary === right.temporary &&
        left.assetId === right.assetId &&
        left.width === right.width &&
        left.height === right.height &&
        left.bytes === right.bytes
    );
}

function sameReferenceVideo(left: ReferenceVideo | undefined, right: ReferenceVideo | undefined): boolean {
    if (left === right) return true;
    if (!left || !right) return false;
    return (
        left.id === right.id &&
        left.name === right.name &&
        left.type === right.type &&
        left.url === right.url &&
        left.storageKey === right.storageKey &&
        left.bytes === right.bytes &&
        left.width === right.width &&
        left.height === right.height &&
        left.durationMs === right.durationMs
    );
}

function sameReferenceAudio(left: ReferenceAudio | undefined, right: ReferenceAudio | undefined): boolean {
    if (left === right) return true;
    if (!left || !right) return false;
    return (
        left.id === right.id &&
        left.name === right.name &&
        left.type === right.type &&
        left.url === right.url &&
        left.storageKey === right.storageKey &&
        left.bytes === right.bytes &&
        left.durationMs === right.durationMs
    );
}

/**
 * Map 值按节点级结构保引用：
 * - 若某键对应的新值与上一帧语义等价，直接复用上一帧的值引用，防止击穿下游 `React.memo`；
 * - 若整张 Map 的键集与全部值均等价，直接返回 `prev` 本身，连容器引用也保持恒等；
 * - 绝不原地修改 `prev`，保证 React StrictMode 多次求值完全幂等。
 */
export function reuseStableMapValues<K, V>(
    next: Map<K, V>,
    prev: ReadonlyMap<K, V>,
    equal: (left: V, right: V) => boolean,
): Map<K, V> {
    let allSame = next.size === prev.size;
    for (const [key, value] of next) {
        if (prev.has(key)) {
            const previous = prev.get(key) as V;
            if (equal(previous, value)) {
                next.set(key, previous);
                continue;
            }
        }
        allSame = false;
    }
    return allSame ? (prev as Map<K, V>) : next;
}

/**
 * 画布节点几何与拓扑布局等价判定：
 * 仅比较会影响空间网格索引、连线空间索引及分组/批次隐藏计算的字段；
 * 当仅更新 `progress`、`status`、`title`、`content`、`prompt`、`durationMs` 等非几何字段时返回 `true`，
 * 从而跳过整棵空间索引与连线索引重建。
 */
export function sameNodesGeometryLayout(
    prev: readonly CanvasNodeData[],
    next: readonly CanvasNodeData[],
): boolean {
    if (prev === next) return true;
    if (prev.length !== next.length) return false;
    for (let i = 0; i < prev.length; i += 1) {
        const a = prev[i]!;
        const b = next[i]!;
        if (a === b) continue;
        if (
            a.id !== b.id ||
            a.type !== b.type ||
            a.position.x !== b.position.x ||
            a.position.y !== b.position.y ||
            a.width !== b.width ||
            a.height !== b.height ||
            Boolean(a.metadata?.collapsed) !== Boolean(b.metadata?.collapsed) ||
            a.metadata?.groupId !== b.metadata?.groupId ||
            a.metadata?.batchRootId !== b.metadata?.batchRootId ||
            Boolean(a.metadata?.isBatchRoot) !== Boolean(b.metadata?.isBatchRoot) ||
            Boolean(a.metadata?.imageBatchExpanded) !== Boolean(b.metadata?.imageBatchExpanded) ||
            !sameStringArray(a.metadata?.batchChildIds, b.metadata?.batchChildIds)
        ) {
            return false;
        }
    }
    return true;
}

/** 比较批次展开/折叠堆叠位移动画参数。 */
export function sameBatchMotion(
    left: CanvasBatchMotionItem | undefined,
    right: CanvasBatchMotionItem | undefined,
): boolean {
    if (left === right) return true;
    if (!left || !right) return false;
    return left.x === right.x && left.y === right.y && left.index === right.index;
}

function sameCanvasResourceReference(
    left: CanvasMentionReferenceItem | undefined,
    right: CanvasMentionReferenceItem | undefined,
): boolean {
    if (left === right) return true;
    if (!left || !right) return false;
    return (
        left.id === right.id &&
        left.nodeId === right.nodeId &&
        left.kind === right.kind &&
        left.label === right.label &&
        left.title === right.title &&
        left.mentionToken === right.mentionToken &&
        left.previewUrl === right.previewUrl &&
        left.previewSource === right.previewSource &&
        left.storageKey === right.storageKey &&
        left.mimeType === right.mimeType &&
        left.text === right.text &&
        left.active === right.active
    );
}

/** 比较节点 `@` 提及参考列表（覆盖 `CanvasResourceReference` 全部字段，零 `JSON.stringify`）。 */
export function sameMentionReferences(
    left: readonly CanvasMentionReferenceItem[],
    right: readonly CanvasMentionReferenceItem[],
): boolean {
    if (left === right) return true;
    if (left.length !== right.length) return false;
    for (let i = 0; i < left.length; i += 1) {
        if (!sameCanvasResourceReference(left[i], right[i])) return false;
    }
    return true;
}

/**
 * 画布引用数组结构共享：
 * - 空列表统一复用冻结单例，避免无连线节点每帧制造新空数组；
 * - 逐项按位置优先、同 `id` 索引回退匹配旧元素，字段全等时复用旧对象引用；
 * - 若长度及每一项均与 `previous` 引用恒等，直接返回 `previous`，防止击穿下游 `useMemo`/`React.memo`；
 * - 绝不原地修改 `previous`，保证 React StrictMode 多次求值完全幂等。
 */
export function reuseCanvasReferenceList<T extends CanvasMentionReferenceItem>(
    previous: readonly T[] | undefined,
    next: T[],
): T[] {
    if (next.length === 0) {
        return (previous && previous.length === 0 ? previous : EMPTY_CANVAS_REFERENCES) as T[];
    }
    if (!previous || previous.length === 0) return next;

    let previousById: Map<string, T> | null = null;
    let allSameRef = previous.length === next.length;
    let reusedAny = false;
    const merged = new Array<T>(next.length);

    for (let i = 0; i < next.length; i += 1) {
        const nextItem = next[i]!;
        let candidate = i < previous.length ? previous[i] : undefined;
        if (candidate && candidate.id !== nextItem.id) {
            if (!previousById) {
                previousById = new Map<string, T>();
                for (let j = 0; j < previous.length; j += 1) {
                    const prevItem = previous[j]!;
                    if (!previousById.has(prevItem.id)) previousById.set(prevItem.id, prevItem);
                }
            }
            candidate = previousById.get(nextItem.id);
        }

        if (candidate && sameCanvasResourceReference(candidate, nextItem)) {
            merged[i] = candidate;
            reusedAny = true;
            if (i >= previous.length || previous[i] !== candidate) allSameRef = false;
        } else {
            merged[i] = nextItem;
            allSameRef = false;
        }
    }

    if (allSameRef) return previous as T[];
    return reusedAny ? merged : next;
}

/** 比较配置节点生成输入列表（覆盖 `NodeGenerationInput` 及其媒体引用对象全部字段）。 */
export function sameNodeGenerationInputs(
    left: readonly NodeGenerationInputItem[],
    right: readonly NodeGenerationInputItem[],
): boolean {
    if (left === right) return true;
    if (left.length !== right.length) return false;
    for (let i = 0; i < left.length; i += 1) {
        const a = left[i]!;
        const b = right[i]!;
        if (a === b) continue;
        if (
            a.nodeId !== b.nodeId ||
            a.type !== b.type ||
            a.title !== b.title ||
            a.text !== b.text ||
            !sameReferenceImage(a.image, b.image) ||
            !sameReferenceVideo(a.video, b.video) ||
            !sameReferenceAudio(a.audio, b.audio)
        ) {
            return false;
        }
    }
    return true;
}

/** 比较视频首尾帧候选项列表（覆盖 `CanvasVideoFrameOption` 全部字段）。 */
export function sameVideoFrameOptions(
    left: readonly CanvasVideoFrameOptionItem[],
    right: readonly CanvasVideoFrameOptionItem[],
): boolean {
    if (left === right) return true;
    if (left.length !== right.length) return false;
    for (let i = 0; i < left.length; i += 1) {
        const a = left[i]!;
        const b = right[i]!;
        if (a === b) continue;
        if (
            a.nodeId !== b.nodeId ||
            a.slotId !== b.slotId ||
            a.label !== b.label ||
            a.previewUrl !== b.previewUrl ||
            a.storageKey !== b.storageKey
        ) {
            return false;
        }
    }
    return true;
}

/** 比较视频/音频参考素材选项列表（覆盖 `CanvasVideoResourceOption` 全部字段）。 */
export function sameVideoResourceOptions(
    left: readonly CanvasVideoResourceOptionItem[],
    right: readonly CanvasVideoResourceOptionItem[],
): boolean {
    if (left === right) return true;
    if (left.length !== right.length) return false;
    for (let i = 0; i < left.length; i += 1) {
        const a = left[i]!;
        const b = right[i]!;
        if (a === b) continue;
        if (
            a.nodeId !== b.nodeId ||
            a.slotId !== b.slotId ||
            a.audioSlot !== b.audioSlot ||
            a.kind !== b.kind ||
            a.label !== b.label ||
            a.previewUrl !== b.previewUrl ||
            a.storageKey !== b.storageKey ||
            a.text !== b.text
        ) {
            return false;
        }
    }
    return true;
}
