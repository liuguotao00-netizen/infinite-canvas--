import type { CanvasAgentToolEvent, CanvasAgentToolReceipt } from "@/shared/types/canvas";
import type { CanvasAgentToolDeliveryFacts, CanvasAgentToolOutcome } from "@/shared/types/canvas-agent";
import type { KnowledgeEvidenceItem, KnowledgeScope } from "@/shared/types/knowledge";
import { canvasAgentToolPresentation, hasCanvasAgentToolPresentation } from "@/shared/lib/agent-tool-meta";

type UnknownRecord = Record<string, unknown>;
type ToolDetail = { label: string; value: string };
type RequestProjection = { details: ToolDetail[]; query: string; hidden: number };
type ResultView = { statusLabel: string; summary: string; hint?: string };

const KIND_LABELS: Record<string, string> = {
    image: "图片", panorama: "全景图", video: "视频", audio: "音频",
    text: "文本", group: "分组", config: "生成配置", director: "导演台",
};
const MODE_LABELS: Record<string, string> = { image: "图片", video: "视频", audio: "音频" };
const STATUS_LABELS: Record<string, string> = {
    idle: "空闲", queued: "排队中", pending: "等待中", loading: "生成中", running: "生成中",
    success: "已完成", succeeded: "已完成", completed: "已完成", failed: "生成失败", error: "生成失败",
    cancelled: "已取消", stopped: "已取消", unknown: "待核对",
};
const PHASE_LABELS: Record<string, string> = {
    intake: "需求梳理", concept: "创意构思", script: "剧本", breakdown: "拆分", references: "参考资料",
    storyboard: "分镜", video: "视频", audio: "音频", review: "审核", complete: "完成",
};
const BILLING_LABELS: Record<string, string> = {
    none: "无", reserved: "已预占", settled: "已结算", refunded: "已退款", pending_review: "结算待核对",
};
const WRITEBACK_LABELS: Record<string, string> = { committed: "已回写画布", failed: "回写失败", pending: "回写待核对" };
const NODE_TYPE_ORDER = ["image", "panorama", "video", "audio", "text", "group", "config", "director"];
const RECOGNIZED_ARG_KEYS = new Set([
    "mode", "type", "size", "quality", "vquality", "seconds", "count", "generateAudio", "detailed",
    "startMs", "endMs", "page", "pageSize", "limit", "videoOperation", "audioFormat", "audioSpeed",
    "phase", "title", "prompt", "query", "question", "purpose", "refresh", "annotations", "content", "instructions", "brief", "approvedPlan",
    "voice", "path", "nodeId", "nodeIds", "sourceNodeIds", "referenceNodeIds", "fromNodeId", "toNodeId",
    "connectionId", "actions", "steps", "fields", "operations", "approvedNodeIds", "skillId", "workVersion",
    "preset", "domain", "sourceIds", "pinnedSourceIds", "mentionedSourceIds",
    "deviceId", "command", "serverAlias", "toolName", "jobId", "waitSec", "timeoutSec", "summary", "reason", "outputFilename", "inputArtifactIds",
]);

/** 知识库证据在 receipt.facts 中的结构化编码前缀（安全持久化进纯字符串数组，零原始 ID/凭据泄露）。 */
const KNOWLEDGE_EVIDENCE_FACT_PREFIX = "kb_evidence::";

function sanitizeKnowledgeField(value: string): string {
    return value.replace(/\s+/g, " ").trim();
}

function encodeKnowledgeEvidenceFact(item: Omit<KnowledgeEvidenceItem, "id">): string {
    return `${KNOWLEDGE_EVIDENCE_FACT_PREFIX}${JSON.stringify({
        title: item.title,
        scope: item.scope,
        sourceName: item.sourceName,
        knowledgeDomain: item.knowledgeDomain || "",
        domainLabel: item.domainLabel,
        entryType: item.entryType,
        summary: item.summary,
        trustLevel: item.trustLevel,
    })}`;
}

function decodeKnowledgeEvidenceFact(fact: string, index: number): KnowledgeEvidenceItem | null {
    if (!fact.startsWith(KNOWLEDGE_EVIDENCE_FACT_PREFIX)) return null;
    try {
        const parsed = JSON.parse(fact.slice(KNOWLEDGE_EVIDENCE_FACT_PREFIX.length)) as Record<string, unknown>;
        if (!parsed || typeof parsed !== "object") return null;
        const title = typeof parsed.title === "string" ? parsed.title.trim() : "";
        if (!title) return null;
        const scope: KnowledgeScope = parsed.scope === "user" ? "user" : "system";
        const domainLabel =
            typeof parsed.domainLabel === "string" && parsed.domainLabel.trim()
                ? parsed.domainLabel.trim()
                : scope === "user"
                  ? "我的知识库"
                  : "行业规范";
        return {
            id: `kb-evidence-${index}`,
            title,
            scope,
            sourceName: typeof parsed.sourceName === "string" ? parsed.sourceName.trim() : "",
            knowledgeDomain: typeof parsed.knowledgeDomain === "string" ? parsed.knowledgeDomain.trim() : "",
            domainLabel,
            entryType: typeof parsed.entryType === "string" ? parsed.entryType.trim() : "rule",
            summary: typeof parsed.summary === "string" ? parsed.summary.trim() : "",
            trustLevel: typeof parsed.trustLevel === "string" ? parsed.trustLevel.trim() : "",
        };
    } catch {
        return null;
    }
}

/** 从 knowledge_search 工具事件提取安全结构化引用条目，供折叠轻轨渲染。 */
export function extractKnowledgeSearchEvidence(event: CanvasAgentToolEvent): KnowledgeEvidenceItem[] {
    const facts = event.receipt?.facts ?? [];
    const items: KnowledgeEvidenceItem[] = [];
    for (let i = 0; i < facts.length; i++) {
        const fact = facts[i] || "";
        const decoded = decodeKnowledgeEvidenceFact(fact, i);
        if (decoded) {
            items.push(decoded);
        }
    }
    return items;
}

function isRecord(value: unknown): value is UnknownRecord {
    return Boolean(value) && typeof value === "object" && !Array.isArray(value);
}

function finiteNumber(value: unknown): number | undefined {
    return typeof value === "number" && Number.isFinite(value) ? value : undefined;
}

function integerInRange(value: unknown, min: number, max: number): number | undefined {
    return typeof value === "number" && Number.isSafeInteger(value) && value >= min && value <= max ? value : undefined;
}

function truncate(text: string, limit: number): string {
    const chars = Array.from(text);
    return chars.length > limit ? `${chars.slice(0, Math.max(1, limit - 1)).join("")}…` : text;
}

function scrubIdentifiers(text: string, identifiers: readonly string[]): string {
    let result = text
        .replace(/\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b/gi, "[已隐藏标识]")
        .replace(/\b(?:node|task|conn|ap|run|call|mutation|diag|form|wait)[-_][A-Za-z0-9_-]{2,}\b/gi, "[已隐藏标识]");
    for (const id of Array.from(new Set(identifiers)).filter((item) => item.length >= 3).sort((a, b) => b.length - a.length)) {
        result = result.split(id).join("[已隐藏标识]");
    }
    return result;
}

/** 面向界面的安全文本：去除控制字符、隐藏凭据/Base64/链接账号并按字符截断。 */
export function safeCanvasAgentText(value: unknown, limit = 160): string {
    if (!(typeof value === "string" || typeof value === "number" || typeof value === "boolean")) return "";
    if (typeof value === "number" && !Number.isFinite(value)) return "";
    let text = String(value).replace(/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f]/g, " ").replace(/\s+/g, " ").trim();
    if (!text) return "";
    text = text
        .replace(/data:[a-z0-9.+-]+\/[a-z0-9.+-]+;base64,[a-z0-9+/=]+/gi, "[已隐藏二进制数据]")
        .replace(/\bBearer\s+[A-Za-z0-9._~+/=-]+/gi, "Bearer [已隐藏]")
        .replace(/\b(?:AKIA[0-9A-Z]{16}|sk-[A-Za-z0-9_-]{12,}|gh[pousr]_[A-Za-z0-9]{20,}|eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,})\b/g, "[已隐藏凭据]")
        .replace(/("(?:api[-_ ]?key|access[-_ ]?token|refresh[-_ ]?token|token|secret|password|passwd|authorization|cookie|credential)"\s*:\s*)"[^"]*"/gi, '$1"[已隐藏凭据]"')
        .replace(/('(?:api[-_ ]?key|access[-_ ]?token|refresh[-_ ]?token|token|secret|password|passwd|authorization|cookie|credential)'\s*:\s*)'[^']*'/gi, "$1'[已隐藏凭据]'")
        .replace(/(^|[\s,;，；("'{?&])(?:api[-_ ]?key|access[-_ ]?token|refresh[-_ ]?token|token|secret|password|passwd|authorization|cookie|credential|密钥|令牌|密码|口令|凭据)\s*[:：=]\s*(?!\[已隐藏)[^\s,;，；)"]{3,}/gi, "$1[已隐藏凭据]")
        .replace(/(https?:\/\/)[^/\s@]+@/gi, "$1[已隐藏]@")
        .replace(/[A-Za-z0-9+/_-]{64,}={0,2}/g, "[已隐藏长内容]");
    return truncate(text, Math.max(1, limit));
}

function cleanFor(value: unknown, limit: number, identifiers: readonly string[]): string {
    return scrubIdentifiers(safeCanvasAgentText(value, limit), identifiers);
}

function collectIds(records: UnknownRecord[], keys: readonly string[], arrays: readonly string[] = []): string[] {
    const ids: string[] = [];
    for (const record of records) {
        for (const key of keys) {
            const value = record[key];
            if (typeof value === "string" && value.length >= 3) ids.push(value);
        }
        for (const key of arrays) {
            const value = record[key];
            if (Array.isArray(value)) {
                for (const item of value) if (typeof item === "string" && item.length >= 3) ids.push(item);
            }
        }
    }
    return ids;
}

function collectResultIds(result: UnknownRecord): string[] {
    const records: UnknownRecord[] = [result];
    for (const key of ["project", "node", "state"]) {
        const nested = result[key];
        if (isRecord(nested)) records.push(nested);
    }
    return collectIds(records, ["id", "nodeId", "taskId", "userTaskId", "approvalId", "waitingCallId", "formId", "mutationId", "diagnosticId", "clientTaskId", "connectionId"], [
        "nodeIds", "createdNodeIds", "deletedNodeIds", "connectionIds", "selectedNodeIds", "sourceNodeIds", "referenceNodeIds",
    ]);
}

function typeLabel(type: unknown): string {
    return typeof type === "string" ? KIND_LABELS[type] || "" : "";
}

/** 视频分析结果只投影安全毫秒区间，不输出会话/任务 ID 或原始帧。 */
function videoRangeSummary(value: unknown, clean: (value: unknown, limit?: number) => string): string {
    if (!Array.isArray(value)) return "";
    const parts: string[] = [];
    for (const item of value.slice(0, 4)) {
        if (!isRecord(item)) continue;
        const start = finiteNumber(item.startMs);
        const end = finiteNumber(item.endMs);
        if (start === undefined || end === undefined || start < 0 || end <= start) continue;
        parts.push(`${Number((start / 1000).toFixed(2))}–${Number((end / 1000).toFixed(2))} 秒`);
    }
    if (parts.length === 0) return "";
    const suffix = value.length > parts.length ? ` 等 ${value.length} 段` : "";
    return clean(`${parts.join("、")}${suffix}`, 160);
}

function statusLabel(status: unknown): string {
    return typeof status === "string" ? STATUS_LABELS[status.toLowerCase()] || "" : "";
}

function nodeTypeCounts(nodes: unknown[]): string {
    const counts = new Map<string, number>();
    for (const node of nodes) {
        if (!isRecord(node)) continue;
        const label = typeLabel(node.type) || "其他";
        counts.set(label, (counts.get(label) || 0) + 1);
    }
    const ordered = NODE_TYPE_ORDER.map((type) => KIND_LABELS[type]!).filter((label) => counts.has(label));
    if (counts.has("其他")) ordered.push("其他");
    return ordered.filter((label) => (counts.get(label) || 0) > 0).map((label) => `${label} ${counts.get(label)}`).join("、");
}

function nodeSamples(nodes: unknown[], clean: (value: unknown, limit?: number) => string, max = 3): string[] {
    const samples: string[] = [];
    for (const node of nodes) {
        if (samples.length >= max) break;
        if (!isRecord(node)) continue;
        const type = typeLabel(node.type);
        const title = clean(node.title, 24);
        if (type && title) samples.push(`${type}「${title}」`);
        else if (title) samples.push(`「${title}」`);
    }
    return samples;
}

function nodeFact(node: UnknownRecord, clean: (value: unknown, limit?: number) => string): string {
    const type = typeLabel(node.type);
    const title = clean(node.title, 32);
    const status = statusLabel(node.status);
    const head = [type, title ? `「${title}」` : ""].join("").trim();
    if (!head) return status ? `状态：${status}` : "";
    return status ? `节点：${head} · 状态：${status}` : `节点：${head}`;
}

function describeNodes(nodes: unknown[], clean: (value: unknown, limit?: number) => string): string[] {
    const lines: string[] = [];
    const types = nodeTypeCounts(nodes);
    const samples = nodeSamples(nodes, clean);
    if (samples.length) {
        lines.push(`返回 ${nodes.length} 个节点：${samples.join("、")}${nodes.length > samples.length ? ` 等 ${nodes.length} 个` : ""}`);
        if (types) lines.push(`节点类型：${types}`);
    } else {
        lines.push(types ? `返回 ${nodes.length} 个节点（${types}）` : `返回 ${nodes.length} 个节点`);
    }
    return lines;
}

function describeMediaParams(args: UnknownRecord, clean: (value: unknown, limit?: number) => string): string[] {
    const facts: string[] = [];
    const mode = clean(args.mode, 12);
    if (mode) facts.push(mode);
    const size = typeof args.size === "string" && /^(?:\d{1,4}[:x×]\d{1,4}|[1248][Kk]|\d{3,4}p)$/.test(args.size) ? args.size : "";
    if (size) facts.push(size);
    const count = integerInRange(args.count, 1, 15);
    if (count !== undefined) facts.push(`${count} 个`);
    const seconds = integerInRange(args.seconds ?? args.videoSeconds, -1, 30);
    if (seconds !== undefined) facts.push(seconds < 0 ? "时长自动" : `${seconds} 秒`);
    const quality = typeof args.quality === "string" && /^[\w.-]{1,24}$/.test(args.quality) ? args.quality : "";
    if (quality) facts.push(quality);
    const voice = clean(args.voice, 24);
    if (voice) facts.push(`音色 ${voice}`);
    return facts;
}

function modelSelection(model: unknown, clean: (value: unknown, limit?: number) => string): string {
    return clean(model, 40);
}

function receiptSummary(name: string, result: UnknownRecord, outcome: CanvasAgentToolOutcome | undefined, delivery: CanvasAgentToolDeliveryFacts | undefined, clean: (value: unknown, limit?: number) => string): string[] {
    const facts: string[] = [];
    const add = (fact: string) => {
        if (fact && !facts.includes(fact)) facts.push(fact);
    };
    const message = clean(result.message, 180);
    if (message && !["已完成", "执行成功", "成功", "ok", "success", "completed"].includes(message.toLowerCase())) add(message);

    const nodes = Array.isArray(result.nodes) ? result.nodes : undefined;
    const items = Array.isArray(result.items) ? result.items : undefined;
    const node = isRecord(result.node) ? result.node : undefined;

    if (name === "get_canvas_summary") {
        const project = isRecord(result.project) ? result.project : undefined;
        const projectTitle = clean(project?.title, 36);
        const connections = Array.isArray(result.connections) ? result.connections.length : undefined;
        const selected = Array.isArray(result.selectedNodeIds) ? result.selectedNodeIds.length : undefined;
        const parts: string[] = [];
        if (nodes) parts.push(`${nodes.length} 个节点`);
        if (connections !== undefined) parts.push(`${connections} 条连线`);
        if (selected !== undefined) parts.push(`选中 ${selected} 个节点`);
        if (parts.length) add(`${projectTitle ? `画布「${projectTitle}」` : "当前画布"}：${parts.join("、")}`);
        const types = nodes ? nodeTypeCounts(nodes) : "";
        if (types) add(`节点类型：${types}`);
    } else if (["get_selected_nodes", "get_upstream_nodes", "get_downstream_nodes", "get_connected_nodes"].includes(name)) {
        if (nodes) for (const line of describeNodes(nodes, clean)) add(line);
    } else if (name === "query_canvas_nodes") {
        if (items) {
            const total = integerInRange(result.total, 0, Number.MAX_SAFE_INTEGER);
            const page = integerInRange(result.page, 1, Number.MAX_SAFE_INTEGER);
            const pageSize = integerInRange(result.pageSize, 1, 50);
            const pageInfo = [page !== undefined ? `第 ${page} 页` : "", pageSize !== undefined ? `每页 ${pageSize} 个` : ""].filter(Boolean).join("，");
            add(`匹配 ${total ?? items.length} 个节点，本页 ${items.length} 个${pageInfo ? `（${pageInfo}）` : ""}`);
            const types = nodeTypeCounts(items);
            if (types) add(`节点类型：${types}`);
            const samples = nodeSamples(items, clean);
            if (samples.length) add(`本页包括：${samples.join("、")}${items.length > samples.length ? " 等" : ""}`);
        }
    } else if (name === "get_node" && node) {
        add(nodeFact(node, clean));
    } else if (name === "list_models" && Array.isArray(result.models)) {
        const mode = MODE_LABELS[clean(result.mode, 12)] || "";
        const labels = result.models.slice(0, 3).flatMap((item) => {
            if (!isRecord(item)) return [];
            const label = clean(item.label ?? item.name, 28);
            return label ? [label] : [];
        });
        add(`返回 ${result.models.length} 个${mode}模型${labels.length ? `：${labels.join("、")}${result.models.length > labels.length ? " 等" : ""}` : ""}`);
    } else if (name === "preflight_media") {
        const mode = MODE_LABELS[clean(result.mode, 12)] || "";
        const model = modelSelection(result.model, clean);
        const normalized = isRecord(result.normalized) ? result.normalized : undefined;
        const params = normalized ? describeMediaParams(normalized, clean) : [];
        add(["预检通过", mode, model ? `模型 ${model}` : "", ...params].filter(Boolean).join(" · "));
        if (Array.isArray(result.candidates)) add(`可选候选：${result.candidates.length} 个`);
    } else if (name === "get_generation_config") {
        const models = isRecord(result.models) ? result.models : undefined;
        if (models) {
            const entries = ["text", "image", "video", "audio"].flatMap((kind) => {
                const value = clean(models[kind], 32);
                if (!value) return [];
                return [`${kind === "text" ? "文本" : MODE_LABELS[kind]} ${value}`];
            });
            if (entries.length) add(`当前模型：${entries.join("、")}`);
        }
        const specs: string[] = [];
        const imageSize = clean(result.imageSize, 24);
        if (imageSize) specs.push(`图片 ${imageSize}`);
        const videoSize = clean(result.videoSize, 24);
        if (videoSize) specs.push(`视频 ${videoSize}`);
        const videoSeconds = finiteNumber(result.videoSeconds);
        if (videoSeconds !== undefined && videoSeconds >= -1 && videoSeconds <= 30) specs.push(videoSeconds < 0 ? "视频时长自动" : `视频 ${videoSeconds} 秒`);
        const voice = clean(result.audioVoice, 24);
        if (voice) specs.push(`音色 ${voice}`);
        const audioFormat = clean(result.audioFormat, 16);
        if (audioFormat) specs.push(`音频格式 ${audioFormat}`);
        if (specs.length) add(`默认规格：${specs.join("、")}`);
        const budgetsRecord = isRecord(result.budgets) ? result.budgets : undefined;
        const budgets: Array<[string, string]> = [["maxCredits", "积分"], ["maxSteps", "最多步数"], ["maxGenerationTasks", "最多任务"], ["maxVideoSeconds", "视频最多秒数"]];
        const budgetText = budgets.flatMap(([key, label]) => {
            const value = finiteNumber(budgetsRecord?.[key]);
            return value !== undefined && value >= 0 ? [`${label} ${value}`] : [];
        });
        if (budgetText.length) add(`本轮预算：${budgetText.join("、")}`);
        const issues = isRecord(result.issues) ? result.issues : undefined;
        if (issues) {
            const missing = ["image", "video", "audio"].filter((mode) => clean(issues[mode], 80));
            if (missing.length) add(`待配置模型：${missing.map((mode) => MODE_LABELS[mode]).join("、")}`);
        }
    } else if (name === "get_generation_task" || name === "get_media_task_status") {
        const status = statusLabel(result.status);
        if (status) add(`任务状态：${status}`);
        const billing = isRecord(result.billing) ? clean(result.billing.status ?? result.billing.state, 24).toLowerCase() : "";
        const billingLabel = BILLING_LABELS[billing] || "";
        if (billingLabel) add(`账单：${billingLabel}`);
        const error = clean(result.error, 120);
        if (error) add(`错误：${error}`);
    } else if (name === "analyze_video") {
        const text = clean(result.text ?? result.summary ?? result.description, 220);
        if (text) add(`分析结果：${text}`);
        const stopLabels: Record<string, string> = {
            completed: "已完成", budget_exhausted: "积分预算已用尽", budget_unavailable: "预算无法核实",
            upstream_failed: "视觉模型调用失败", frame_extraction_failed: "视频取帧失败",
            incomplete: "未完整覆盖区间", cancelled: "已取消", timeout: "超时",
            vision_not_supported: "当前模型不支持图片输入", vision_model_unavailable: "未配置可用视觉模型",
        };
        const stopReason = typeof result.stoppedReason === "string" ? clean(result.stoppedReason, 40) : "";
        const stopLabel = stopLabels[stopReason] || "";
        if (result.partial === true) add(stopLabel ? `部分结果：${stopLabel}` : "部分结果：未完整覆盖请求区间");
        else if (stopLabel && stopReason !== "completed") add(`停止原因：${stopLabel}`);
        const observed = videoRangeSummary(result.observedRanges, clean);
        if (observed) add(`实际观察区间：${observed}`);
        const uncovered = videoRangeSummary(result.uncoveredRanges, clean);
        if (uncovered) add(`未覆盖区间：${uncovered}`);
        const modelCalls = finiteNumber(result.modelCalls);
        if (modelCalls !== undefined && modelCalls >= 0) add(`模型调用 ${Math.trunc(modelCalls)} 批`);
    } else if (name === "memory_search") {
        const memories = Array.isArray(result.memories) ? result.memories.length : 0;
        const work = Array.isArray(result.work) ? result.work.length : 0;
        const total = memories + work;
        if (total > 0) add(`命中 ${total} 条相关记忆或历史摘要`);
        else if (Array.isArray(result.memories) || Array.isArray(result.work)) add("没有命中相关记忆或历史摘要");
        else if (finiteNumber(result.total) !== undefined) add(`命中 ${finiteNumber(result.total)} 条相关记忆或历史摘要`);
    } else if (name === "agent_profile_read") {
        const layers = result.layers;
        const count = Array.isArray(layers) ? layers.length : isRecord(layers) ? Object.keys(layers).length : undefined;
        add(count !== undefined ? `已读取长期偏好（${count} 项）` : "已读取长期偏好");
    } else if (name === "skill_search") {
        const items = Array.isArray(result.skills) ? result.skills : [];
        const total = finiteNumber(result.total) ?? items.length;
        const names = items
            .map((item) => (isRecord(item) ? clean(item.name, 32) : ""))
            .filter(Boolean)
            .slice(0, 3);
        if (total > 0) {
            add(names.length ? `命中 ${Math.trunc(total)} 项技能：${names.join("、")}` : `命中 ${Math.trunc(total)} 项可用技能`);
        } else {
            add("未命中匹配技能");
        }
    } else if (name === "read_skill_file") {
        const path = clean(result.path, 80);
        const file = path.split("/").filter(Boolean).pop() || "";
        if (file) add(`已读取文件：${file}`);
    } else if (name === "set_agent_state") {
        const state = isRecord(result.state) ? result.state : undefined;
        const phase = state ? PHASE_LABELS[clean(state.phase, 24)] || "" : "";
        add(phase ? `创作阶段已保存：${phase}` : "创作进度已保存");
    } else if (name === "present_choices") {
        if (result.rejected === true) add("已拒绝回答，未继续");
        else {
            const answers = isRecord(result.answers) ? Object.keys(result.answers).length : 0;
            add(answers > 0 ? `已收到 ${answers} 项表单回答` : "已收到表单结果");
        }
    } else if (name === "memory_update") {
        if (!message) add("长期记忆已处理");
    } else if (name === "apply_canvas_batch") {
        if (Array.isArray(result.results)) add(`已执行 ${result.results.length} 项画布修改`);
    } else if (name === "canvas_inspect_image") {
        const attached = integerInRange(result.attached, 1, 64);
        const remaining = integerInRange(result.remaining, 0, 64);
        if (attached !== undefined) add(`已附送 ${attached} 张真实画布图片供模型观察${remaining !== undefined ? `（本轮剩余预算 ${remaining} 张）` : ""}`);
        const purpose = clean(result.purpose, 80);
        if (purpose) add(`观察目标：${purpose}`);
    } else if (name === "image_text_detect") {
        const title = clean(result.title, 48);
        add(title ? `已就绪文字识别输入：${title}` : "已就绪图片文字识别输入");
    } else if (name === "image_annotation_render") {
        const count = integerInRange(result.annotationCount, 1, 64);
        const width = integerInRange(result.width, 1, 16384);
        const height = integerInRange(result.height, 1, 16384);
        if (count !== undefined) add(`已渲染 ${count} 处标注覆层${width && height ? `（${width}×${height}）` : ""}`);
    } else if (["generate_image", "edit_image", "generate_video", "generate_audio"].includes(name)) {
        const type = typeLabel(result.type);
        const status = statusLabel(result.status);
        if (type || status) add([type ? `媒体节点：${type}` : "", status ? `状态：${status}` : ""].filter(Boolean).join(" · "));
    }

    // 画布写入与查询结果的通用安全字段；仅读取白名单，不输出节点、任务、连线等内部 ID。
    if (node) add(nodeFact(node, clean));
    const projectTitle = clean(result.projectTitle, 36);
    if (projectTitle) add(`画布标题：${projectTitle}`);
    if (result.alreadyExists === true) add("连线已存在，未重复创建");
    else if (typeof result.connectionId === "string" && result.connectionId.trim()) add("已创建 1 条连线");
    if (typeof result.deletedConnectionId === "string" && result.deletedConnectionId.trim()) add("已删除 1 条连线");
    const arranged = Array.isArray(result.arrangedNodeIds) ? result.arrangedNodeIds.length : undefined;
    if (arranged !== undefined) add(arranged > 0 ? `已整理 ${arranged} 个节点` : "节点布局无需调整");
    const deleted = Array.isArray(result.deletedNodeIds) ? result.deletedNodeIds.length : undefined;
    if (deleted) add(`已删除 ${deleted} 个节点`);
    const created = Array.isArray(result.createdNodeIds) ? result.createdNodeIds.length : undefined;
    if (created) add(`创建 ${created} 个节点`);
    const connections = Array.isArray(result.connectionIds) ? result.connectionIds.length : undefined;
    if (connections !== undefined) add(`涉及 ${connections} 条连线`);
    const resultNodes = Array.isArray(result.nodeIds) ? result.nodeIds.length : undefined;
    if (resultNodes !== undefined) {
        const types = typeLabel(result.type);
        add(types ? `涉及 ${resultNodes} 个节点（${types}）` : `涉及 ${resultNodes} 个节点`);
    }

    // 交付状态由真实回执推导，等待/草稿/已提交/失败不能互相冒充。
    if (delivery) {
        if (delivery.draft?.submitted === false) add("草稿尚未提交生成任务");
        if (delivery.submission?.known === false) add("任务提交结果待核对");
        if (delivery.generation?.status) {
            const generation = statusLabel(delivery.generation.status) || "待核对";
            add(`生成状态：${generation}`);
        }
        if (delivery.materialization && delivery.materialization.expected > 0) {
            const { expected, materialized, failedOutputIndexes } = delivery.materialization;
            add(`物化输出：${materialized}/${expected}${failedOutputIndexes?.length ? `（${failedOutputIndexes.length} 个输出未物化）` : ""}`);
        }
        if (delivery.writeback?.state) add(`画布回写：${WRITEBACK_LABELS[delivery.writeback.state] || "待核对"}`);
        if (delivery.billing?.state) add(`账单：${BILLING_LABELS[delivery.billing.state] || "待核对"}`);
    }
    if (outcome === "answered" && result.rejected !== true && facts.length === 0) add("已收到表单结果");
    return facts.slice(0, 8);
}

/** 归约时投影附带的真实结果；只生成安全可读事实，绝不保存原始 result、凭据、Base64 或内部 ID。 */
export function projectCanvasAgentToolReceipt(name: string, result: unknown, outcome?: CanvasAgentToolOutcome, delivery?: CanvasAgentToolDeliveryFacts): CanvasAgentToolReceipt | undefined {
    if (!isRecord(result)) return undefined;
    const identifiers = collectResultIds(result);
    const clean = (value: unknown, limit = 120) => cleanFor(value, limit, identifiers);
    if (name === "knowledge_search") {
        const rawList = Array.isArray(result.items)
            ? result.items
            : Array.isArray(result.evidences)
              ? result.evidences
              : Array.isArray(result.entries)
                ? result.entries
                : [];
        const evidenceFacts: string[] = [];
        for (const entry of rawList.slice(0, 12)) {
            if (!isRecord(entry)) continue;
            const entryIds = collectIds([entry], ["id", "sourceId", "ownerUserId"]);
            const cleanEntry = (value: unknown, limit: number) =>
                sanitizeKnowledgeField(cleanFor(value, limit, [...identifiers, ...entryIds]));
            const title = cleanEntry(entry.title ?? entry.name, 72);
            if (!title) continue;
            const scope: KnowledgeScope = entry.scope === "user" ? "user" : "system";
            const sourceName = cleanEntry(entry.sourceName, 48);
            const knowledgeDomain = cleanEntry(entry.knowledgeDomain ?? entry.domain, 40);
            const domainLabel =
                cleanEntry(entry.domainLabel ?? entry.category, 24)
                || (scope === "user" ? "我的知识库" : "行业规范");
            const entryType = cleanEntry(entry.entryType, 24) || "rule";
            const summary = cleanEntry(entry.summary ?? entry.guidance ?? entry.content, 200);
            const trustLevel = cleanEntry(entry.trustLevel, 24);
            evidenceFacts.push(
                encodeKnowledgeEvidenceFact({
                    title,
                    scope,
                    sourceName,
                    knowledgeDomain,
                    domainLabel,
                    entryType,
                    summary,
                    trustLevel,
                }),
            );
        }
        if (evidenceFacts.length > 0) {
            return { facts: evidenceFacts };
        }
        return { facts: ["未命中相关规范"] };
    }
    const facts = receiptSummary(name, result, outcome, delivery, clean).map((fact) => clean(fact, 220)).filter(Boolean);
    return facts.length ? { facts: Array.from(new Set(facts)) } : undefined;
}

function nodeTypeList(value: unknown): boolean {
    return typeof value === "string" && Boolean(KIND_LABELS[value]) && value !== "config" && value !== "director";
}

function projectBatchActions(value: unknown): string {
    if (!Array.isArray(value)) return "";
    const counts = new Map<string, number>();
    for (const action of value.slice(0, 48)) {
        if (!isRecord(action) || typeof action.tool !== "string" || !hasCanvasAgentToolPresentation(action.tool)) continue;
        const title = canvasAgentToolPresentation(action.tool).title;
        counts.set(title, (counts.get(title) || 0) + 1);
    }
    const summary = Array.from(counts.entries()).map(([title, count]) => `${title} ${count}`).join("、");
    return `${value.length} 项${summary ? `（${summary}）` : ""}`;
}

function projectArguments(args: UnknownRecord, clean: (value: unknown, limit?: number) => string): RequestProjection {
    const details: ToolDetail[] = [];
    const compact: string[] = [];
    const add = (label: string, value: string, short?: string) => {
        if (!value || details.some((item) => item.label === label && item.value === value)) return;
        details.push({ label, value });
        if (short) compact.push(short);
    };
    const mode = clean(args.mode, 12);
    if (MODE_LABELS[mode]) add("类型", MODE_LABELS[mode]!, MODE_LABELS[mode]);
    const nodeType = clean(args.type, 12);
    if (nodeTypeList(nodeType)) add("节点类型", KIND_LABELS[nodeType]!, KIND_LABELS[nodeType]);
    const phase = clean(args.phase, 20);
    if (PHASE_LABELS[phase]) add("阶段", PHASE_LABELS[phase]!, PHASE_LABELS[phase]);
    const size = typeof args.size === "string" && /^(?:\d{1,4}[:x×]\d{1,4}|[1248][Kk]|\d{3,4}p)$/.test(args.size) ? args.size : "";
    if (size) add("尺寸", size, size);
    const quality = typeof args.quality === "string" && /^[\w.-]{1,24}$/.test(args.quality) ? args.quality : "";
    if (quality) add("质量", quality, quality);
    const vquality = typeof args.vquality === "string" && /^[\w.-]{1,24}$/.test(args.vquality) ? args.vquality : "";
    if (vquality) add("视频质量", vquality, vquality);
    const seconds = integerInRange(args.seconds, -1, 30);
    if (seconds !== undefined) {
        const label = seconds < 0 ? "自动" : `${seconds} 秒`;
        add("时长", label, label);
    }
    const count = integerInRange(args.count, 1, 15);
    if (count !== undefined) add("数量", `${count} 个`, `${count} 个`);
    if (typeof args.generateAudio === "boolean") add("音频", args.generateAudio ? "包含音频" : "不包含音频");
    if (typeof args.detailed === "boolean") add("视频分析", args.detailed ? "详细逐段" : "简要");
    const startMs = finiteNumber(args.startMs);
    const endMs = finiteNumber(args.endMs);
    if ((startMs !== undefined && startMs >= 0) || (endMs !== undefined && endMs >= 0)) {
        const start = startMs !== undefined && startMs >= 0 ? startMs : undefined;
        const end = endMs !== undefined && endMs >= 0 ? endMs : undefined;
        const range = start !== undefined && end !== undefined ? `${start / 1000}–${end / 1000} 秒`
            : start !== undefined ? `从 ${start / 1000} 秒开始` : `到 ${end! / 1000} 秒`;
        add("分析片段", range);
    }
    const page = integerInRange(args.page, 1, Number.MAX_SAFE_INTEGER);
    const pageSize = integerInRange(args.pageSize, 1, 50);
    if (page !== undefined || pageSize !== undefined) {
        add("分页", [page !== undefined ? `第 ${page} 页` : "", pageSize !== undefined ? `每页 ${pageSize} 个` : ""].filter(Boolean).join("，"));
    }
    const limit = integerInRange(args.limit, 1, 50);
    if (limit !== undefined) add("最多返回", `${limit} 条`);
    const videoOperation = clean(args.videoOperation, 32);
    if (/^[\w.-]{1,32}$/.test(videoOperation)) add("视频操作", videoOperation);
    const audioFormat = clean(args.audioFormat, 20);
    if (/^[\w.-]{1,20}$/.test(audioFormat)) add("音频格式", audioFormat);
    const audioSpeed = clean(args.audioSpeed, 16);
    if (/^[\w.-]{1,16}$/.test(audioSpeed)) add("语速", audioSpeed);
    const textFields: Array<[string, string, number]> = [
        ["title", "标题", 60], ["prompt", "提示词", 180], ["query", "关键词", 80], ["question", "问题", 140],
        ["purpose", "观察目标", 140], ["content", "内容", 180], ["instructions", "要求", 140], ["brief", "创作简述", 160],
        ["approvedPlan", "已确认计划", 180], ["voice", "音色", 36],
    ];
    if (Array.isArray(args.annotations) && args.annotations.length > 0) {
        add("标注点", `${args.annotations.length} 处`, `${args.annotations.length} 处标注`);
    }
    for (const [key, label, max] of textFields) {
        const value = clean(args[key], max);
        if (value) add(label, value, value.includes("已隐藏") ? undefined : `「${truncate(value, 16)}」`);
    }
    const path = clean(args.path, 80);
    if (path) add("文件", path.split("/").filter(Boolean).pop() || path);
    const nodeId = typeof args.nodeId === "string" && args.nodeId.trim() ? "指定节点" : "";
    if (nodeId) add("目标", nodeId, nodeId);
    const from = typeof args.fromNodeId === "string" && args.fromNodeId.trim();
    const to = typeof args.toNodeId === "string" && args.toNodeId.trim();
    if (from || to) add("连线", from && to ? "指定起点 → 指定终点" : "指定节点");
    if (typeof args.connectionId === "string" && args.connectionId.trim()) add("连线", "指定连线");
    const arrayFields: Array<[string, string]> = [
        ["nodeIds", "涉及节点"], ["sourceNodeIds", "来源节点"],
        ["referenceNodeIds", "参考节点"], ["approvedNodeIds", "已确认节点"],
    ];
    for (const [key, label] of arrayFields) {
        const list = args[key];
        if (!Array.isArray(list)) continue;
        add(label, `${list.length} 个`, list.length ? `${label} ${list.length} 个` : "");
        if (key === "sourceNodeIds" && list.length === 0) add(label, "无", "独立生成");
    }
    if (Array.isArray(args.actions)) {
        const batch = projectBatchActions(args.actions);
        if (batch) add("修改内容", batch, `${args.actions.length} 项修改`);
    }
    if (Array.isArray(args.steps)) add("步骤", `${args.steps.length} 步`);
    if (Array.isArray(args.fields)) add("表单问题", `${args.fields.length} 个`);
    if (Array.isArray(args.operations)) add("操作", `${args.operations.length} 项`);
    const hidden = Object.keys(args).filter((key) => !RECOGNIZED_ARG_KEYS.has(key)).length;
    const queryParts: string[] = [];
    for (const part of compact) {
        if (queryParts.length >= 3) break;
        if (!queryParts.includes(part)) queryParts.push(part);
    }
    const query = truncate(queryParts.join(" · "), 64);
    return { details: details.slice(0, 12), query, hidden };
}

function collectEventIds(event: CanvasAgentToolEvent): string[] {
    const ids = collectIds([event as unknown as UnknownRecord], ["id", "nodeId", "taskId", "userTaskId", "approvalId", "waitingCallId", "formId", "mutationId", "diagnosticId"], ["nodeIds"]);
    if (isRecord(event.arguments)) ids.push(...collectIds([event.arguments], ["nodeId", "fromNodeId", "toNodeId", "connectionId", "skillId", "channelId", "logicalModelId", "taskId", "approvalId", "waitingCallId", "formId"], [
        "nodeIds", "sourceNodeIds", "referenceNodeIds", "approvedNodeIds",
    ]));
    return ids;
}

/** 请求侧白名单投影：只展示受控字段并脱敏；无参数时由调用方补充工具说明。 */
export function projectCanvasAgentToolRequest(tool: CanvasAgentToolEvent): RequestProjection {
    if (!isRecord(tool.arguments)) return { details: [], query: "", hidden: 0 };
    const identifiers = collectEventIds(tool);
    const clean = (value: unknown, limit = 120) => cleanFor(value, limit, identifiers);
    return projectArguments(tool.arguments, clean);
}

function deliveryLines(delivery: CanvasAgentToolDeliveryFacts | undefined): string[] {
    if (!delivery) return [];
    const lines: string[] = [];
    if (delivery.draft?.submitted === false) lines.push("草稿尚未提交生成任务");
    if (delivery.submission?.known === false) lines.push("任务提交结果待核对");
    if (delivery.generation?.status) lines.push(`生成状态：${statusLabel(delivery.generation.status) || "待核对"}`);
    if (delivery.materialization && delivery.materialization.expected > 0) {
        const { expected, materialized, failedOutputIndexes } = delivery.materialization;
        lines.push(`物化输出：${materialized}/${expected}${failedOutputIndexes?.length ? `（${failedOutputIndexes.length} 个输出未物化）` : ""}`);
    }
    if (delivery.writeback?.state) lines.push(`画布回写：${WRITEBACK_LABELS[delivery.writeback.state] || "待核对"}`);
    if (delivery.billing?.state) lines.push(`账单：${BILLING_LABELS[delivery.billing.state] || "待核对"}`);
    return lines;
}

/** 展开结果区：聚合已投影回执、真实交付状态、等待/失败说明与纠错提示，过滤内部 ID 和凭据。 */
export function canvasAgentToolResultLines(tool: CanvasAgentToolEvent, view: ResultView): string[] {
    const identifiers = collectEventIds(tool);
    const clean = (value: unknown, limit = 200) => cleanFor(value, limit, identifiers);
    const lines: string[] = [];
    const add = (line: string) => {
        const value = clean(line, 220);
        if (value && !lines.includes(value)) lines.push(value);
    };
    for (const fact of tool.receipt?.facts ?? []) {
        const decoded = decodeKnowledgeEvidenceFact(fact, 0);
        if (decoded) {
            add(decoded.summary ? `${decoded.title}（${decoded.domainLabel}）：${decoded.summary}` : `${decoded.title}（${decoded.domainLabel}）`);
        } else {
            add(fact);
        }
    }
    for (const line of deliveryLines(tool.delivery)) add(line);

    const summary = clean(view.summary, 220);
    const hint = clean(view.hint, 180);
    if (tool.status === "failed") {
        if (summary && summary !== view.statusLabel) add(`原因：${summary}`);
        const errorClass = clean(tool.errorClassLabel ?? tool.errorClass, 30);
        if (errorClass) add(`错误分类：${errorClass}`);
        const issue = clean(tool.issue, 140);
        if (issue && issue !== summary) add(`问题：${issue}`);
        const expected = clean(tool.expected, 140);
        if (expected) add(`期望：${expected}`);
        if (tool.correctionStatus === "exhausted") add("自动纠正已耗尽");
        else if (tool.correctionStatus === "correcting") add("正在自动纠正");
        const guidance = clean(tool.guidance, 160);
        if (guidance) add(`建议：${guidance}`);
        else if (hint) add(`建议：${hint}`);
    } else if (tool.status === "pending" || tool.status === "deferred") {
        if (summary && summary !== view.statusLabel) add(summary);
        const reason = clean(tool.reason, 160);
        if (reason && reason !== summary) add(reason);
        if (hint && hint !== summary) add(hint);
    } else if (tool.status === "running") {
        if (summary && summary !== canvasAgentToolPresentation(tool.name).runningLabel && summary !== view.statusLabel) add(summary);
        if (hint) add(hint);
        if (lines.length === 0) add("等待工具返回真实结果");
    } else {
        if (tool.correctionStatus === "recovered") add("已自动纠正");
        if (summary && summary !== view.statusLabel) add(summary);
        if (hint && hint !== summary) add(hint);
    }
    if (lines.length === 0) add(view.statusLabel || "等待真实回执");
    return lines.slice(0, 14);
}
