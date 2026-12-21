import type { CanvasAssetReferencePort } from "@/shared/types/state-ports";

/**
 * 画布引用只读查询：由组合根注入，素材清理不读取整份画布 Store。
 */
let canvasReferences: CanvasAssetReferencePort = {
    referencedAssetIds: () => [],
    referencedStorageKeys: () => [],
};

export function bindCanvasAssetReferences(port: CanvasAssetReferencePort) {
    canvasReferences = port;
}

export function getCanvasAssetReferences(): CanvasAssetReferencePort {
    return canvasReferences;
}

