/** 按稳定资源身份替换或追加引用：同一素材再次选择时原位更新保留顺序与既有 ID，不重复插入。 */
export function replaceOrAppendAssetReference<T extends { id: string; storageKey?: string; assetId?: string }>(items: readonly T[], next: T): T[] {
    const index = items.findIndex((item) => {
        if (next.assetId && item.assetId === next.assetId) return true;
        return Boolean(next.storageKey && item.storageKey === next.storageKey);
    });
    if (index >= 0) {
        return items.map((item, current) => (current === index ? { ...next, id: item.id } : item));
    }
    return [...items, next];
}
