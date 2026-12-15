/** 工作台本地诊断文案（非统一任务 API 字段）。 */
export function formatWorkbenchErrorDiagnostics(error: unknown, detail?: string) {
    if (detail?.trim()) return detail.trim();
    if (error && typeof error === "object" && "detail" in error) {
        const fromClass = (error as { detail?: string }).detail;
        if (fromClass?.trim()) return fromClass.trim();
    }
    if (error instanceof Error) return error.stack || error.message;
    try {
        return JSON.stringify(error, null, 2);
    } catch {
        return String(error || "生成失败");
    }
}

export function generationTaskErrorMessage(task: { error?: { message?: string } | string }) {
    const raw = task.error;
    if (typeof raw === "string") return raw.trim();
    return raw?.message?.trim() || "";
}