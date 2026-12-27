import type {
    ApiCanvasAgentContextUsageState,
    ContextUsageBreakdownEntry,
    ContextUsageCategoryKey,
    ContextUsagePayload,
    ModelInputContextUsageAvailable,
    ModelInputContextUsageInvalidated,
    SessionContextUsageAvailable,
    SessionContextUsageInvalidated,
    StoredContextUsageRecord,
} from "@/shared/types/canvas";
import { CANVAS_AGENT_CONTEXT_USAGE_CATEGORY_KEYS } from "@/shared/constant/canvas";

const CONTEXT_USAGE_CATEGORY_KEYS = CANVAS_AGENT_CONTEXT_USAGE_CATEGORY_KEYS;

const MODEL_INPUT_SOURCES = new Set(["gateway_estimate", "provider_input"]);
const MODEL_INPUT_INVALIDATED_REASONS = new Set(["compacted", "retry", "route_changed", "cancelled", "submission_failed"]);
const SESSION_INVALIDATED_REASONS = new Set(["compacted", "cancelled"]);

type JsonRecord = Record<string, unknown>;
type ValidationResult = { ok: true; payload: ContextUsagePayload } | { ok: false; message: string };

const isRecord = (value: unknown): value is JsonRecord => Boolean(value) && typeof value === "object" && !Array.isArray(value);
const isNonNegativeSafeInteger = (value: unknown): value is number => typeof value === "number" && Number.isSafeInteger(value) && value >= 0;
const isPositiveSafeInteger = (value: unknown): value is number => typeof value === "number" && Number.isSafeInteger(value) && value > 0;
const hasOnlyKeys = (value: JsonRecord, allowed: readonly string[]) => Object.keys(value).every((key) => allowed.includes(key));
const hasKey = (value: JsonRecord, key: string) => Object.prototype.hasOwnProperty.call(value, key);

function rejectUnknown(value: JsonRecord, allowed: readonly string[]): string | undefined {
    const unknown = Object.keys(value).find((key) => !allowed.includes(key));
    return unknown ? `包含未知字段：${unknown}` : undefined;
}

function validateBreakdown(value: unknown, tokens: number): { ok: true; entries?: ContextUsageBreakdownEntry[] } | { ok: false; message: string } {
    if (value === undefined) return { ok: true };
    if (!Array.isArray(value) || value.length < 1 || value.length > CONTEXT_USAGE_CATEGORY_KEYS.length) {
        return { ok: false, message: "breakdown 必须包含 1–7 项分类" };
    }
    const seen = new Set<string>();
    const entries: ContextUsageBreakdownEntry[] = [];
    let sum = 0;
    for (const item of value) {
        if (!isRecord(item)) return { ok: false, message: "breakdown 项必须是对象" };
        const unknown = rejectUnknown(item, ["key", "tokens"]);
        if (unknown) return { ok: false, message: `breakdown 项${unknown}` };
        const key = item.key;
        if (typeof key !== "string" || !(CONTEXT_USAGE_CATEGORY_KEYS as readonly string[]).includes(key)) {
            return { ok: false, message: "breakdown 分类键无效" };
        }
        if (seen.has(key)) return { ok: false, message: "breakdown 分类键重复" };
        if (!isNonNegativeSafeInteger(item.tokens)) return { ok: false, message: "breakdown tokens 必须是非负安全整数" };
        seen.add(key);
        sum += item.tokens;
        entries.push({ key: key as ContextUsageCategoryKey, tokens: item.tokens });
    }
    if (sum !== tokens) return { ok: false, message: "breakdown 合计必须等于 tokens" };
    return { ok: true, entries };
}

function validateModelInput(raw: JsonRecord): ValidationResult {
    if (raw.state === "available") {
        const unknown = rejectUnknown(raw, ["schemaVersion", "scope", "state", "source", "step", "attempt", "tokens", "contextWindow", "maxOutputTokens", "inputBudget", "breakdown"]);
        if (unknown) return { ok: false, message: `model_input${unknown}` };
        if (!isPositiveSafeInteger(raw.step) || !isPositiveSafeInteger(raw.attempt)) {
            return { ok: false, message: "model_input 必须携带正整数 step/attempt" };
        }
        if (typeof raw.source !== "string" || !MODEL_INPUT_SOURCES.has(raw.source)) {
            return { ok: false, message: "model_input.source 无效" };
        }
        if (!isNonNegativeSafeInteger(raw.tokens)) return { ok: false, message: "model_input.tokens 必须是非负安全整数" };
        for (const key of ["contextWindow", "maxOutputTokens", "inputBudget"]) {
            if (raw[key] !== undefined && !isPositiveSafeInteger(raw[key])) {
                return { ok: false, message: `model_input.${key} 必须是正整数` };
            }
        }
        const breakdown = validateBreakdown(raw.breakdown, raw.tokens);
        if (!breakdown.ok) return breakdown;
        const payload: ModelInputContextUsageAvailable = {
            schemaVersion: 1,
            scope: "model_input",
            state: "available",
            source: raw.source as ModelInputContextUsageAvailable["source"],
            step: raw.step,
            attempt: raw.attempt,
            tokens: raw.tokens,
            ...(raw.contextWindow !== undefined ? { contextWindow: raw.contextWindow as number } : {}),
            ...(raw.maxOutputTokens !== undefined ? { maxOutputTokens: raw.maxOutputTokens as number } : {}),
            ...(raw.inputBudget !== undefined ? { inputBudget: raw.inputBudget as number } : {}),
            ...(breakdown.entries?.length ? { breakdown: breakdown.entries } : {}),
        };
        return { ok: true, payload };
    }
    if (raw.state === "invalidated") {
        const unknown = rejectUnknown(raw, ["schemaVersion", "scope", "state", "step", "attempt", "reason"]);
        if (unknown) return { ok: false, message: `model_input${unknown}` };
        if (!isPositiveSafeInteger(raw.step) || !isPositiveSafeInteger(raw.attempt)) {
            return { ok: false, message: "model_input invalidated 必须携带正整数 step/attempt" };
        }
        if (typeof raw.reason !== "string" || !MODEL_INPUT_INVALIDATED_REASONS.has(raw.reason)) {
            return { ok: false, message: "model_input invalidated.reason 无效" };
        }
        const payload: ModelInputContextUsageInvalidated = {
            schemaVersion: 1,
            scope: "model_input",
            state: "invalidated",
            step: raw.step,
            attempt: raw.attempt,
            reason: raw.reason as ModelInputContextUsageInvalidated["reason"],
        };
        return { ok: true, payload };
    }
    return { ok: false, message: "context_usage.state 无效" };
}

function validateSession(raw: JsonRecord): ValidationResult {
    if (raw.state === "available") {
        const unknown = rejectUnknown(raw, ["schemaVersion", "scope", "state", "source", "tokens", "contextWindow"]);
        if (unknown) return { ok: false, message: `session${unknown}` };
        if (raw.source !== "pi_estimate") return { ok: false, message: "session.source 必须为 pi_estimate" };
        if (!isNonNegativeSafeInteger(raw.tokens)) return { ok: false, message: "session.tokens 必须是非负安全整数" };
        if (raw.contextWindow !== undefined && !isPositiveSafeInteger(raw.contextWindow)) {
            return { ok: false, message: "session.contextWindow 必须是正整数" };
        }
        const payload: SessionContextUsageAvailable = {
            schemaVersion: 1,
            scope: "session",
            state: "available",
            source: "pi_estimate",
            tokens: raw.tokens,
            ...(raw.contextWindow !== undefined ? { contextWindow: raw.contextWindow as number } : {}),
        };
        return { ok: true, payload };
    }
    if (raw.state === "invalidated") {
        const unknown = rejectUnknown(raw, ["schemaVersion", "scope", "state", "reason"]);
        if (unknown) return { ok: false, message: `session${unknown}` };
        if (typeof raw.reason !== "string" || !SESSION_INVALIDATED_REASONS.has(raw.reason)) {
            return { ok: false, message: "session invalidated.reason 无效" };
        }
        const payload: SessionContextUsageInvalidated = {
            schemaVersion: 1,
            scope: "session",
            state: "invalidated",
            reason: raw.reason as SessionContextUsageInvalidated["reason"],
        };
        return { ok: true, payload };
    }
    return { ok: false, message: "context_usage.state 无效" };
}

/** 严格校验双范围用量载荷；旧 {tokens, contextWindow}、未知字段、非法数字与错误字段组合一律拒绝。 */
function validateContextUsagePayload(raw: unknown): ValidationResult {
    if (!isRecord(raw)) return { ok: false, message: "context_usage 载荷必须是对象" };
    if (raw.schemaVersion !== 1) return { ok: false, message: "context_usage.schemaVersion 必须为 1" };
    if (raw.scope !== "model_input" && raw.scope !== "session") return { ok: false, message: "context_usage.scope 无效" };
    return raw.scope === "model_input" ? validateModelInput(raw) : validateSession(raw);
}

function validateStoredRecord(raw: unknown, scope: "model_input" | "session"): StoredContextUsageRecord | undefined {
    if (!isRecord(raw)) return undefined;
    if (!hasOnlyKeys(raw, ["sequence", "payload"])) return undefined;
    if (!isPositiveSafeInteger(raw.sequence)) return undefined;
    const payload = validateContextUsagePayload(raw.payload);
    if (!payload.ok || payload.payload.scope !== scope) return undefined;
    return { sequence: raw.sequence, payload: payload.payload } as StoredContextUsageRecord;
}

/** 本地持久化用量校验：只保留符合当前契约的范围记录，非法用量被丢弃但不影响消息与会话。 */
export function validateStoredContextUsage(raw: unknown): ApiCanvasAgentContextUsageState | undefined {
    if (!isRecord(raw)) return undefined;
    if (!Object.keys(raw).every((key) => key === "modelInput" || key === "session")) return undefined;
    const state: ApiCanvasAgentContextUsageState = {};
    if (hasKey(raw, "modelInput")) {
        const record = validateStoredRecord(raw.modelInput, "model_input");
        if (record) state.modelInput = record as StoredContextUsageRecord<ModelInputContextUsageAvailable | ModelInputContextUsageInvalidated>;
    }
    if (hasKey(raw, "session")) {
        const record = validateStoredRecord(raw.session, "session");
        if (record) state.session = record as StoredContextUsageRecord<SessionContextUsageAvailable | SessionContextUsageInvalidated>;
    }
    return state.modelInput || state.session ? state : undefined;
}
