import { createHash } from "node:crypto";

export const PROTOCOL_VERSION = 1;
export const THINKING_LEVELS = new Set(["off", "minimal", "low", "medium", "high", "xhigh", "max"]);
export const ZERO_COST = { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 };
export const EMPTY_USAGE = { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, totalTokens: 0, cost: { ...ZERO_COST } };

export const DEFAULT_EVENT_POST_TIMEOUT_MS = 5000;
export const DEFAULT_EVENT_FLUSH_TIMEOUT_MS = 5000;
export const MAX_PENDING_EVENTS = 128;
export const MAX_STDIN_BYTES = 32 * 1024 * 1024; // 32MiB 硬上限，防止恶意/损坏大包导致 OOM
export const MAX_VALIDATION_REPORTS = 256;
export const MAX_TOOL_CALL_META = 256;

export function emitStdout(payload) {
    process.stdout.write(JSON.stringify(payload) + "\n");
}

export function normalizeThinkingLevel(value) {
    const level = String(value || "").trim().toLowerCase();
    return THINKING_LEVELS.has(level) ? level : "off";
}

// 读取 stdin 请求 JSON，强制执行 32MiB 字节上限防止内存耗尽。
export async function readStdinJson(stream = process.stdin, maxBytes = MAX_STDIN_BYTES) {
    const chunks = [];
    let totalBytes = 0;
    for await (const chunk of stream) {
        const buf = Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk);
        totalBytes += buf.length;
        if (totalBytes > maxBytes) {
            throw new Error(`stdin 请求超过 ${Math.floor(maxBytes / (1024 * 1024))}MiB 上限`);
        }
        chunks.push(buf);
    }
    const text = Buffer.concat(chunks, totalBytes).toString("utf8").trim();
    if (!text) throw new Error("缺少 stdin 请求 JSON");
    return JSON.parse(text);
}

export function normalizeUsage(raw) {
    if (!raw || typeof raw !== "object") return { ...EMPTY_USAGE, cost: { ...ZERO_COST } };
    const input = Number(raw.input_tokens ?? raw.prompt_tokens ?? raw.input ?? 0) || 0;
    const output = Number(raw.output_tokens ?? raw.completion_tokens ?? raw.output ?? 0) || 0;
    const cacheRead = Number(raw.cache_read_input_tokens ?? raw.prompt_tokens_details?.cached_tokens ?? raw.cacheRead ?? 0) || 0;
    const cacheWrite = Number(raw.cache_creation_input_tokens ?? raw.cacheWrite ?? 0) || 0;
    const totalTokens = Number(raw.total_tokens ?? raw.totalTokens ?? input + output) || input + output;
    return { input, output, cacheRead, cacheWrite, totalTokens, cost: { ...ZERO_COST } };
}

export function combineSignals(...signals) {
    const active = signals.filter(Boolean);
    if (active.length === 0) return undefined;
    if (active.length === 1) return active[0];
    return AbortSignal.any(active);
}

export function isAbortError(error, signal) {
    return Boolean(signal?.aborted || error?.name === "AbortError");
}

export function sha256Hex(text) {
    return createHash("sha256").update(String(text ?? ""), "utf8").digest("hex");
}

// 有界 Map 写入：达到上限时按插入顺序淘汰最旧键，防止长会话内存无限增长。
export function setBoundedMap(map, key, value, maxSize) {
    if (map.has(key)) {
        map.delete(key);
    } else if (map.size >= maxSize) {
        const oldestKey = map.keys().next().value;
        if (oldestKey !== undefined) map.delete(oldestKey);
    }
    map.set(key, value);
}

// 显式按结构化会话条目检查恢复阶段标识，避免普通消息正文偶含同串时误跳过恢复注入。
export function hasInjectedResumeStage(entries, stageKey, customType) {
    if (!Array.isArray(entries) || !stageKey) return false;
    const expectedCustomType = String(customType || "").trim();
    for (const entry of entries) {
        if (!entry || typeof entry !== "object") continue;
        if (entry.type === "custom_message") {
            const entryKey = typeof entry.details?.stageKey === "string" ? entry.details.stageKey.trim() : "";
            if (entryKey === stageKey && (!expectedCustomType || !entry.customType || entry.customType === expectedCustomType)) {
                return true;
            }
        }
        if (entry.type === "message" && entry.message?.role === "custom") {
            const msgKey = typeof entry.message.details?.stageKey === "string" ? entry.message.details.stageKey.trim() : "";
            if (msgKey === stageKey && (!expectedCustomType || !entry.message.customType || entry.message.customType === expectedCustomType)) {
                return true;
            }
        }
    }
    return false;
}

export function parseToolArguments(raw) {
    if (raw === undefined || raw === null) return { arguments: {} };
    if (typeof raw === "object" && !Array.isArray(raw)) return { arguments: raw };
    if (typeof raw === "string") {
        if (!raw.trim()) return { arguments: {} };
        try {
            const parsed = JSON.parse(raw);
            if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) return { arguments: parsed };
            return { arguments: {}, argumentsError: "not_object", argumentsDigest: sha256Hex(raw) };
        } catch {
            return { arguments: {}, argumentsError: "invalid_json", argumentsDigest: sha256Hex(raw) };
        }
    }
    return { arguments: {}, argumentsError: "not_object", argumentsDigest: sha256Hex(String(raw)) };
}

// 统一构造参数解析错误条目（收敛原多处复制粘贴）。
export function buildArgumentsErrorIssue(errorKind) {
    if (errorKind === "invalid_json") {
        return { field: "arguments", issue: "invalid_json", expected: "合法 JSON 对象", guidance: "请修正 arguments 的 JSON 语法后以新的调用 ID 重新提交" };
    }
    if (errorKind === "too_long") {
        return { field: "arguments", issue: "too_long", expected: "不超过参数字节上限", guidance: "请拆分调用后以新的调用 ID 重新提交" };
    }
    return { field: "arguments", issue: "invalid_type", expected: "object", guidance: "arguments 必须是 JSON 对象，请修正后以新的调用 ID 重新提交" };
}

// 统一构造工具执行/校验响应（收敛原 4 处复制粘贴的 content/details/isError/terminate 组装）。
export function formatToolResult(payload, fallbackIsError = false) {
    const details = payload?.details ?? {};
    const content = Array.isArray(payload?.content) && payload.content.length
        ? payload.content.map((item) => ({ type: "text", text: String(item?.text ?? "") }))
        : [{ type: "text", text: JSON.stringify(details) }];
    const isError = payload?.isError === undefined ? Boolean(fallbackIsError) : Boolean(payload.isError);
    return {
        content,
        details,
        isError,
        ...(payload?.terminate ? { terminate: true } : {}),
    };
}

// 统一构造并写入有界 toolCallMeta 记录。
export function recordToolCallMeta(toolCallMeta, callId, name, errorKind, digest) {
    const id = String(callId || "");
    const kind = String(errorKind || "").trim();
    if (!id) return null;
    if (!kind) {
        toolCallMeta.delete(id);
        return null;
    }
    const meta = {
        name: String(name || ""),
        argumentsError: kind,
        argumentsDigest: typeof digest === "string" ? digest : "",
    };
    setBoundedMap(toolCallMeta, id, meta, MAX_TOOL_CALL_META);
    return meta;
}
