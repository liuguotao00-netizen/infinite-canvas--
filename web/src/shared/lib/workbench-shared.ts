export function errorMessage(error: unknown) {
    return error instanceof Error ? error.message : "生成失败";
}

export function formatLogTime(value: number) {
    return new Date(value).toLocaleString("zh-CN", { hour12: false });
}
