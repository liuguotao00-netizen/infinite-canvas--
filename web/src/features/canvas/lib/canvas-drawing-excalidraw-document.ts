import { nanoid } from "nanoid";

/** 底图转入 Excalidraw 场景时的最长边上限（像素），与影策保持一致。 */
const INITIAL_DRAWING_SHAPE_MAX_DIMENSION = 1200;

type ExcalidrawDrawingSummary = {
    shapeCount: number;
    pageCount: 1;
};

type ExcalidrawDrawingImageSource = {
    dataUrl: string;
    width: number;
    height: number;
    mimeType: string;
    name?: string;
};

type ExcalidrawImageElement = {
    id: string;
    type: "image";
    x: number;
    y: number;
    width: number;
    height: number;
    angle: number;
    strokeColor: string;
    backgroundColor: string;
    fillStyle: "solid";
    strokeWidth: number;
    strokeStyle: "solid";
    roughness: number;
    opacity: number;
    groupIds: string[];
    frameId: null;
    index: string;
    roundness: null;
    seed: number;
    version: number;
    versionNonce: number;
    isDeleted: boolean;
    boundElements: null;
    updated: number;
    link: null;
    locked: boolean;
    status: "saved";
    fileId: string;
    scale: [number, number];
    crop: null;
};

type ExcalidrawBinaryFileEntry = {
    id: string;
    dataURL: string;
    mimeType: string;
    created: number;
    lastRetrieved: number;
};

type ExcalidrawInitialSceneSnapshot = {
    elements: ExcalidrawImageElement[];
    appState: {
        viewBackgroundColor: string;
    };
    files: Record<string, ExcalidrawBinaryFileEntry>;
};

/**
 * 统计 Excalidraw 场景快照中的有效图元数量（自动忽略 `isDeleted === true` 的已删除元素）。
 * 纯域实现，零 React / DOM / 第三方引擎运行时依赖。
 */
export function summarizeExcalidrawSnapshot(snapshot: unknown): ExcalidrawDrawingSummary {
    if (!snapshot || typeof snapshot !== "object") {
        return { shapeCount: 0, pageCount: 1 };
    }
    const elements = (snapshot as { elements?: unknown }).elements;
    if (!Array.isArray(elements)) {
        return { shapeCount: 0, pageCount: 1 };
    }
    let shapeCount = 0;
    for (const item of elements) {
        if (!item || typeof item !== "object") continue;
        if ((item as { isDeleted?: unknown }).isDeleted === true) continue;
        shapeCount += 1;
    }
    return { shapeCount, pageCount: 1 };
}

function stableSeed(seedOffset: number): number {
    return Math.max(1, Math.floor((Date.now() + seedOffset) % 2147483647));
}

/**
 * 将源图内嵌为合法的 Excalidraw 初始场景快照：
 * - 按最长边 1200px 等比缩放并居中放置在画布原点；
 * - 图像以 `dataURL` 独立写入 `files` 映射，不依赖外部节点地址，确保二次续画离线可用。
 */
export function createExcalidrawDrawingFromImage(source: ExcalidrawDrawingImageSource): {
    snapshot: ExcalidrawInitialSceneSnapshot;
    pageId: "excalidraw-page";
} {
    const now = Date.now();
    const fileId = `img-file-${nanoid()}`;
    const elementId = `img-el-${nanoid()}`;
    const safeWidth = Number.isFinite(source.width) && source.width > 0 ? source.width : 512;
    const safeHeight = Number.isFinite(source.height) && source.height > 0 ? source.height : 512;
    const scale = Math.min(1, INITIAL_DRAWING_SHAPE_MAX_DIMENSION / Math.max(safeWidth, safeHeight));
    const width = Math.max(1, Math.round(safeWidth * scale));
    const height = Math.max(1, Math.round(safeHeight * scale));

    const imageElement: ExcalidrawImageElement = {
        id: elementId,
        type: "image",
        x: -width / 2,
        y: -height / 2,
        width,
        height,
        angle: 0,
        strokeColor: "transparent",
        backgroundColor: "transparent",
        fillStyle: "solid",
        strokeWidth: 2,
        strokeStyle: "solid",
        roughness: 1,
        opacity: 100,
        groupIds: [],
        frameId: null,
        index: "a0",
        roundness: null,
        seed: stableSeed(17),
        version: 1,
        versionNonce: stableSeed(97),
        isDeleted: false,
        boundElements: null,
        updated: now,
        link: null,
        locked: false,
        status: "saved",
        fileId,
        scale: [1, 1],
        crop: null,
    };

    const snapshot: ExcalidrawInitialSceneSnapshot = {
        elements: [imageElement],
        appState: {
            viewBackgroundColor: "#ffffff",
        },
        files: {
            [fileId]: {
                id: fileId,
                dataURL: source.dataUrl,
                mimeType: source.mimeType || "image/png",
                created: now,
                lastRetrieved: now,
            },
        },
    };

    return { snapshot, pageId: "excalidraw-page" };
}
