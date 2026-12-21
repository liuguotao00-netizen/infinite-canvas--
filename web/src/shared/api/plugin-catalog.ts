import { apiGet, createAbortError } from "@/shared/api/client";

/** 通用插件协议目录条目，对应 GET /api/plugins/catalog 的 data.providers。 */
type PluginProviderCatalogRelease = {
    pluginId?: string;
    version?: string;
    sha256?: string;
    current?: boolean;
    create?: string;
    poll?: string;
    imageParameters?: PluginProviderCatalogItem["imageParameters"];
    videoModes?: PluginProviderCatalogItem["videoModes"];
    videoOutputs?: PluginProviderCatalogItem["videoOutputs"];
};

export type PluginProviderCatalogItem = {
    id: string;
    version?: string;
    name: string;
    vendor?: string;
    categories: string[];
    scopes?: string[];
    create?: string;
    poll?: string;
    contentType?: string;
    enabled: boolean;
    unavailableReason?: string;
    imageParameters?: Array<{
        name: string;
        label?: string;
        type?: string;
        values?: unknown[];
        pricing?: boolean;
        enabled?: boolean;
    }>;
    videoModes?: Record<string, Record<string, { maxImages?: number; ratios?: string[]; inputRoles?: string[] }>>;
    videoOutputs?: Record<string, { resolutions?: string[]; minSeconds?: number; maxSeconds?: number; generateAudio?: boolean }>;
    textWire?: string;
    releases?: PluginProviderCatalogRelease[];
};

const catalogCache = new Map<string, PluginProviderCatalogItem[]>();

function catalogCacheKey(scope: string, capability?: string) {
    return `${scope}\0${capability || ""}`;
}

function throwIfAborted(signal?: AbortSignal) {
    if (signal?.aborted) throw createAbortError();
}

/** 清空通用插件目录缓存；插件安装/启停后由调用方失效。 */
export function clearPluginProviderCatalogCache() {
    catalogCache.clear();
}

/**
 * 读取通用插件协议目录。
 * 成功结果按 scope+capability 缓存；失败与取消不写入缓存。
 * 不共享进行中的 Promise，避免首次 AbortSignal 取消污染后续查询。
 */
export async function fetchPluginProviderCatalog(scope: string, capability?: string, signal?: AbortSignal) {
    throwIfAborted(signal);
    const key = catalogCacheKey(scope, capability);
    const cached = catalogCache.get(key);
    if (cached) return cached;
    const result = await apiGet<{ providers?: PluginProviderCatalogItem[] }>(
        "/api/plugins/catalog",
        { scope, ...(capability ? { capability } : {}) },
        signal,
    );
    throwIfAborted(signal);
    const providers = Array.isArray(result.providers) ? result.providers : [];
    catalogCache.set(key, providers);
    return providers;
}

/** 目录项是否可作为可选项：已启用且没有不可用原因。 */
function isPluginCatalogProviderEnabled(item: PluginProviderCatalogItem) {
    return item.enabled === true && !item.unavailableReason;
}

/** 启用过滤：仅返回当前可用的目录项，不改写原列表顺序。 */
export function enabledPluginCatalogProviders(items: PluginProviderCatalogItem[]) {
    return items.filter(isPluginCatalogProviderEnabled);
}

/** 不可用显示文案；可用项返回 undefined。 */
export function pluginCatalogUnavailableReason(item: PluginProviderCatalogItem) {
    if (isPluginCatalogProviderEnabled(item)) return undefined;
    const reason = item.unavailableReason?.trim();
    return reason || "插件未启用";
}
