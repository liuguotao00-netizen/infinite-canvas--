import type { BackendGenerationResult, GenerationMediaRef, GenerationTask } from "./generation-task-types";

export function parseBackendGenerationResult(task: Pick<GenerationTask, "resultJson" | "text">): BackendGenerationResult {
    let text = typeof task.text === "string" ? task.text : "";
    if (!task.resultJson?.trim()) {
        return text ? { text, mode: "text" } : {};
    }
    try {
        const parsed = JSON.parse(task.resultJson) as BackendGenerationResult;
        if (!text && typeof parsed.text === "string") text = parsed.text;
        const media = Array.isArray(parsed.media) ? parsed.media.filter((item) => item && typeof item === "object") : [];
        return { ...(parsed.mode ? { mode: parsed.mode } : {}), media, text: text || parsed.text };
    } catch {
        return text ? { text, mode: "text" } : {};
    }
}

function isDurableGenerationMediaUrl(url: string) {
    const value = url.trim();
    if (!value || value.startsWith("blob:") || value.startsWith("data:")) return false;
    return /^(https?:)?\/\//i.test(value) || value.startsWith("/api/resources/");
}

export function stringifyGenerationResultJson(result: Pick<BackendGenerationResult, "media" | "mode" | "text">): string {
    return JSON.stringify({
        ...(result.mode ? { mode: result.mode } : {}),
        ...(result.text ? { text: result.text } : {}),
        media: result.media || [],
    });
}

export function generationMediaItem(
    mediaType: string,
    stored: { storageKey?: string; url?: string; dataUrl?: string; width?: number; height?: number; bytes?: number; mimeType?: string; durationMs?: number },
): GenerationMediaRef {
    const url = (stored.dataUrl || stored.url || "").trim();
    return {
        mediaType,
        ...(stored.storageKey ? { storageKey: stored.storageKey } : {}),
        ...(url && isDurableGenerationMediaUrl(url) ? { dataUrl: url } : {}),
        ...(typeof stored.width === "number" ? { width: stored.width } : {}),
        ...(typeof stored.height === "number" ? { height: stored.height } : {}),
        ...(typeof stored.bytes === "number" ? { bytes: stored.bytes } : {}),
        ...(stored.mimeType ? { mimeType: stored.mimeType } : {}),
        ...(typeof stored.durationMs === "number" ? { durationMs: stored.durationMs } : {}),
    };
}

export function sliceGenerationResultJson(resultJson: string | undefined, index: number, kind?: "image" | "video" | "audio"): string | undefined {
    const parsed = parseBackendGenerationResult({ resultJson, text: undefined });
    const media = (parsed.media || []).filter((item) => !kind || item.mediaType === kind || !item.mediaType);
    const item = media[index];
    if (!item) return undefined;
    return stringifyGenerationResultJson({ media: [item], mode: parsed.mode, text: parsed.text });
}

function mediaDisplayUrl(item: GenerationMediaRef) {
    const dataUrl = String(item.dataUrl || "").trim();
    if (dataUrl) return dataUrl;
    const key = String(item.storageKey || "").trim();
    if (key.startsWith("resource:")) {
        const id = key.slice("resource:".length).trim();
        if (id) return `/api/resources/${id}/file`;
    }
    return "";
}

/** 从 resultJson.media[] 取展示地址与规格。 */
export function mediaFromGenerationTask(task: Pick<GenerationTask, "outputs" | "resultJson" | "text">, kind?: "image" | "video" | "audio") {
    const parsed = parseBackendGenerationResult(task);
    const media = (parsed.media || []).filter((item) => !kind || item.mediaType === kind);
    const urls: string[] = [];
    for (const item of media) {
        const url = mediaDisplayUrl(item);
        if (url && !urls.includes(url)) urls.push(url);
    }
    const first = media[0];
    return {
        urls,
        media,
        mimeType: first?.mimeType,
        bytes: typeof first?.bytes === "number" && first.bytes > 0 ? first.bytes : undefined,
        storageKey: first?.storageKey,
        width: typeof first?.width === "number" ? first.width : undefined,
        height: typeof first?.height === "number" ? first.height : undefined,
        durationMs: typeof first?.durationMs === "number" ? first.durationMs : undefined,
        text: typeof parsed.text === "string" ? parsed.text : typeof task.text === "string" ? task.text : "",
    };
}
