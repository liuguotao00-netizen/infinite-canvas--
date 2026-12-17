export type AssetGenerationInfo = {
    model?: string;
    apiMode?: string;
    workflowName?: string;
    streamImages?: boolean;
    streamPartialImages?: number;
    size?: string;
    quality?: string;
    imageResolution?: string;
    vquality?: string;
    videoSeconds?: string;
    generateAudio?: boolean;
    watermark?: boolean;
    count?: number;
    durationMs?: number;
};

const API_MODES = new Set(["images", "chat", "responses"]);

function text(value: unknown): string | undefined {
    if (typeof value === "string") {
        const trimmed = value.trim();
        return trimmed || undefined;
    }
    if (typeof value === "number" && Number.isFinite(value)) return String(value);
    return undefined;
}

function flag(value: unknown): boolean | undefined {
    if (typeof value === "boolean") return value;
    if (typeof value === "string") {
        const normalized = value.trim().toLowerCase();
        if (normalized === "true" || normalized === "1") return true;
        if (normalized === "false" || normalized === "0") return false;
    }
    return undefined;
}

function nonNegativeNumber(value: unknown): number | undefined {
    if (typeof value === "number" && Number.isFinite(value) && value >= 0) return value;
    if (typeof value === "string" && value.trim() && Number.isFinite(Number(value)) && Number(value) >= 0) return Number(value);
    return undefined;
}

function compact(info: AssetGenerationInfo): AssetGenerationInfo | undefined {
    const cleaned = Object.fromEntries(Object.entries(info).filter(([, value]) => value !== undefined)) as AssetGenerationInfo;
    return Object.keys(cleaned).length ? cleaned : undefined;
}

function normalizeRecord(record: Record<string, unknown>, aliases: boolean): AssetGenerationInfo {
    const rawApiMode = text(record.apiMode)?.toLowerCase();
    const streamPartialImages = nonNegativeNumber(record.streamPartialImages);
    const count = nonNegativeNumber(record.count);
    const durationMs = nonNegativeNumber(record.durationMs);
    return (
        compact({
            model: aliases ? text(record.model) || text(record.imageModel) || text(record.videoModel) : text(record.model),
            apiMode: rawApiMode && API_MODES.has(rawApiMode) ? rawApiMode : undefined,
            workflowName: text(record.workflowName),
            streamImages: flag(record.streamImages),
            streamPartialImages: streamPartialImages !== undefined && streamPartialImages > 0 ? streamPartialImages : undefined,
            size: text(record.size),
            quality: text(record.quality),
            imageResolution: text(record.imageResolution),
            vquality: text(record.vquality),
            videoSeconds: aliases ? text(record.videoSeconds) || text(record.seconds) : text(record.videoSeconds),
            generateAudio: aliases ? (flag(record.generateAudio) ?? flag(record.videoGenerateAudio)) : flag(record.generateAudio),
            watermark: aliases ? (flag(record.watermark) ?? flag(record.videoWatermark)) : flag(record.watermark),
            count: count !== undefined && count >= 1 ? Math.floor(count) : undefined,
            durationMs: durationMs !== undefined && durationMs > 0 ? durationMs : undefined,
        }) ?? {}
    );
}

export function withGenerationDuration(info: AssetGenerationInfo | undefined, durationMs: number | undefined | null): AssetGenerationInfo | undefined {
    const base = info ? { ...info } : {};
    if (durationMs !== undefined && durationMs !== null && Number.isFinite(durationMs) && durationMs > 0) base.durationMs = Math.round(durationMs);
    return Object.keys(base).length ? base : undefined;
}

/**
 * 从工作台配置、画布节点 metadata 或日志字段提取要写进素材的生成基础信息。
 * 只保留实际存在的字段；prompt 仍放 metadata.prompt，不在这里重复保存。
 */
export function buildAssetGenerationInfo(source: Record<string, unknown> | null | undefined): AssetGenerationInfo {
    return source ? normalizeRecord(source, true) : {};
}

export function generationFromConfig(config: Record<string, unknown> | null | undefined, durationMs?: number | null): AssetGenerationInfo | undefined {
    return withGenerationDuration(buildAssetGenerationInfo(config), durationMs);
}

export function generationFromLog(log: { model?: string; workflowName?: string; durationMs?: number | null; config?: Record<string, unknown> | null } | null | undefined): AssetGenerationInfo | undefined {
    if (!log) return undefined;
    const source: Record<string, unknown> = { ...(log.config || {}), model: log.model || log.config?.model || log.config?.imageModel || log.config?.videoModel };
    if (log.workflowName) source.workflowName = log.workflowName;
    return generationFromConfig(source, log.durationMs);
}

/** 宽松解析：无效字段直接丢弃，不让旧记录或上传素材解析失败。 */
export function sanitizeAssetGenerationInfo(value: unknown): AssetGenerationInfo | undefined {
    if (!value || typeof value !== "object" || Array.isArray(value)) return undefined;
    return compact(normalizeRecord(value as Record<string, unknown>, false));
}

export function assetGenerationSummary(generation: AssetGenerationInfo | undefined): { label: string; value: string }[] {
    if (!generation) return [];
    const facts: { label: string; value: string }[] = [];
    if (generation.model) facts.push({ label: "模型", value: generation.model });
    if (generation.apiMode) facts.push({ label: "接口方式", value: generation.apiMode === "chat" ? "Chat" : generation.apiMode === "responses" ? "Responses" : "Images" });
    if (generation.workflowName) facts.push({ label: "工作流", value: generation.workflowName });
    if (generation.streamImages !== undefined) facts.push({ label: "流式", value: generation.streamImages ? `开启${generation.streamPartialImages ? `（${generation.streamPartialImages} 张）` : ""}` : "关闭" });
    else if (generation.streamPartialImages) facts.push({ label: "流式", value: `${generation.streamPartialImages} 张` });
    if (generation.size) facts.push({ label: "画幅", value: generation.size });
    if (generation.quality) facts.push({ label: "质量", value: generation.quality });
    if (generation.imageResolution) facts.push({ label: "分辨率", value: generation.imageResolution.toUpperCase() });
    if (generation.vquality) facts.push({ label: "分辨率", value: generation.vquality });
    if (generation.videoSeconds) facts.push({ label: "视频时长", value: `${generation.videoSeconds} 秒` });
    if (generation.generateAudio !== undefined) facts.push({ label: "生成音频", value: generation.generateAudio ? "开启" : "关闭" });
    if (generation.watermark !== undefined) facts.push({ label: "水印", value: generation.watermark ? "开启" : "关闭" });
    if (generation.count !== undefined) facts.push({ label: "生成数量", value: `${generation.count} 张` });
    if (generation.durationMs !== undefined) {
        const minutes = Math.floor(generation.durationMs / 60_000);
        const seconds = Math.round((generation.durationMs % 60_000) / 1000);
        facts.push({ label: "生成耗时", value: minutes ? `${minutes} 分 ${seconds} 秒` : `${Math.max(1, Math.round(generation.durationMs / 1000))} 秒` });
    }
    return facts;
}
