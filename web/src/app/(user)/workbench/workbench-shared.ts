export function updateResult<T extends { id: string }>(results: T[], id: string, next: Partial<T>) {
    return results.map((item) => (item.id === id ? { ...item, ...next } : item));
}

export function errorMessage(error: unknown) {
    return error instanceof Error ? error.message : "生成失败";
}

export function formatLogTime(value: number) {
    return new Date(value).toLocaleString("zh-CN", { hour12: false });
}
