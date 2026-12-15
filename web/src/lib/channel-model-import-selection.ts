/** 关键字为空（或只有空白）时返回全部；否则按大小写不敏感的子串匹配模型标识。 */
export function filterImportModels(models: string[], keyword: string): string[] {
    const query = keyword.trim().toLowerCase();
    if (!query) return models;
    return models.filter((name) => name.toLowerCase().includes(query));
}

export function selectVisibleModels(current: string[], visible: string[]): string[] {
    return Array.from(new Set([...current, ...visible]));
}

export function deselectVisibleModels(current: string[], visible: string[]): string[] {
    const hidden = new Set(visible);
    return current.filter((name) => !hidden.has(name));
}

/** 初始只勾选已存在模型，新模型由管理员主动勾选。 */
export function selectExistingImportModels(models: string[], existingKeys: string[]): string[] {
    const existing = new Set(existingKeys.map(normalizeFetchModelKey));
    return models.filter((name) => existing.has(normalizeFetchModelKey(name)));
}

export function normalizeFetchModelKey(value: string): string {
    return value
        .trim()
        .replace(/^models\//, "")
        .toLowerCase();
}