/**
 * 无损调色参考图离屏烘焙 L2 浏览器适配器：
 * - 缓存键完整纳入当前账号 scope（userId）与全部 5 项调色维度（含 `sepia ?? 0`），切号自动清空缓存杜绝跨账号串图；
 * - 使用上限 64 条的有界 LRU Map 淘汰最久未命中条目，防止长时间编辑画布内存泄漏。
 */
import { getActiveUserScope } from "@/shared/lib/user-scope";
import { getProxyUrl, loadCorsSafeImageElement, uploadImage } from "@/shared/media/image-storage";
import type { ReferenceImage } from "@/shared/types/image";
import type { ColorGradeBakeMeta } from "../../generation/domain/node-input-expansion";
import { colorGradeCssFilter } from "../domain/color-grade";

const MAX_BAKED_COLOR_GRADE_CACHE_SIZE = 64;

type BakedColorGradeEntry = {
    url: string;
    storageKey: string;
    type: string;
};

const bakedColorGradeCache = new Map<string, BakedColorGradeEntry>();
let activeBakedCacheScope = "";

function syncCacheUserScope(scope: string): void {
    if (activeBakedCacheScope && activeBakedCacheScope !== scope) {
        bakedColorGradeCache.clear();
    }
    activeBakedCacheScope = scope;
}

/** 构造包含当前账号 scope 与全部 5 项调色维度的稳定缓存键。 */
export function buildColorGradeBakeCacheKey(meta: ColorGradeBakeMeta, userScope = getActiveUserScope()): string {
    return `${userScope}|${meta.sourceUrl}|${meta.grade.brightness}|${meta.grade.contrast}|${meta.grade.saturate}|${meta.grade.hueRotate}|${meta.grade.sepia ?? 0}`;
}

function readCacheLRU(key: string): BakedColorGradeEntry | undefined {
    const entry = bakedColorGradeCache.get(key);
    if (!entry) return undefined;
    bakedColorGradeCache.delete(key);
    bakedColorGradeCache.set(key, entry);
    return entry;
}

function writeCacheLRU(key: string, entry: BakedColorGradeEntry): void {
    if (bakedColorGradeCache.has(key)) {
        bakedColorGradeCache.delete(key);
    } else if (bakedColorGradeCache.size >= MAX_BAKED_COLOR_GRADE_CACHE_SIZE) {
        const oldestKey = bakedColorGradeCache.keys().next().value;
        if (oldestKey !== undefined) bakedColorGradeCache.delete(oldestKey);
    }
    bakedColorGradeCache.set(key, entry);
}

/** 将无损调色节点烘焙为服务端可访问的 PNG 参考图并写入按账号隔离的有界 LRU 缓存。 */
export async function bakeColorGradeReference(
    image: ReferenceImage,
    meta: ColorGradeBakeMeta,
): Promise<ReferenceImage> {
    const userScope = getActiveUserScope();
    syncCacheUserScope(userScope);
    const key = buildColorGradeBakeCacheKey(meta, userScope);
    const cached = readCacheLRU(key);
    if (cached) {
        return { ...image, dataUrl: "", url: cached.url, storageKey: cached.storageKey, type: cached.type };
    }
    const safeUrl =
        meta.sourceUrl.startsWith("/") || meta.sourceUrl.startsWith("data:") || meta.sourceUrl.startsWith("blob:")
            ? meta.sourceUrl
            : getProxyUrl(meta.sourceUrl);
    const controller = new AbortController();
    const loaded = await loadCorsSafeImageElement(safeUrl, controller.signal);
    const canvas = document.createElement("canvas");
    canvas.width = Math.max(1, loaded.naturalWidth || loaded.width);
    canvas.height = Math.max(1, loaded.naturalHeight || loaded.height);
    const ctx = canvas.getContext("2d");
    if (!ctx || !("filter" in ctx)) {
        throw new Error("当前浏览器不支持导出调色参考图，请换用新版 Chrome / Edge");
    }
    ctx.filter = colorGradeCssFilter(meta.grade);
    ctx.drawImage(loaded, 0, 0, canvas.width, canvas.height);
    const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, "image/png"));
    canvas.width = 0;
    canvas.height = 0;
    if (!blob) throw new Error("调色参考图烘焙失败");
    const uploaded = await uploadImage(new File([blob], `colorgrade-${image.id}.png`, { type: "image/png" }));
    const result: BakedColorGradeEntry = {
        url: uploaded.url,
        storageKey: uploaded.storageKey,
        type: uploaded.mimeType || "image/png",
    };
    writeCacheLRU(key, result);
    return { ...image, dataUrl: "", url: result.url, storageKey: result.storageKey, type: result.type };
}
