import type { GenerationTask } from "@/shared/api/generation-task/generation-task-types";
import { formatCredits } from "@/shared/lib/credit-ledger";
import type { CanvasNodeData } from "@/shared/types/canvas";

const ACTIVE_NODE_STATUSES = new Set(["loading", "stopping"]);

const GENERATION_TASK_TYPE_LABELS: Record<string, string> = {
    canvas_image: "图片生成",
    canvas_video: "视频生成",
    canvas_audio: "音频生成",
    canvas_text: "文本生成",
    video: "视频生成",
};

const GENERATION_TASK_STATUS_LABELS: Record<string, string> = {
    queued: "排队中",
    running: "生成中",
    stopping: "停止中",
};

const GENERATION_TASK_STAGE_LABELS: Record<string, string> = {
    queued: "等待调度",
    preparing: "准备输入",
    submitting: "提交上游",
    submitted: "已提交上游",
    generating: "模型生成中",
    running: "模型生成中",
    polling: "等待上游结果",
    downloading: "下载成品",
    materializing: "保存成品",
    persisting: "写入存储",
    stopping: "正在取消",
};

const DERIVED_NODE_ID_SUFFIXES = ["-text-detect", "-layer-plan", "-mask", "-preview"] as const;

function generationTaskTypeLabel(type?: string) {
    if (!type) return "生成任务";
    return GENERATION_TASK_TYPE_LABELS[type] ?? type.replace(/^canvas_/, "");
}

export function generationTaskStatusLabel(status?: string) {
    if (!status) return "";
    return GENERATION_TASK_STATUS_LABELS[status] ?? status;
}

/** 仅排队中与运行中的任务允许在面板内直接发起取消；停止中与终态任务返回 false。 */
export function canCancelGenerationTask(task: Pick<GenerationTask, "status">): boolean {
    return task.status === "queued" || task.status === "running";
}

/** 将服务端 stage / mediaStage 映射为紧凑中文阶段描述；无有效阶段时返回空字符串。 */
export function generationTaskStageLabel(task: Pick<GenerationTask, "stage" | "mediaStage" | "status">): string {
    const raw = (task.mediaStage || task.stage || "").trim().toLowerCase();
    if (!raw) return "";
    return GENERATION_TASK_STAGE_LABELS[raw] ?? raw;
}

/** 格式化任务已等待/已运行耗时（mm:ss 或 h:mm:ss）；缺少合法时间基准时返回空字符串。 */
export function formatTaskElapsed(startedAt: string | undefined, createdAt: string | undefined, nowMs: number): string {
    const source = startedAt || createdAt;
    if (!source) return "";
    const parsed = new Date(source).getTime();
    if (!Number.isFinite(parsed)) return "";
    const totalSeconds = Math.max(0, Math.floor((nowMs - parsed) / 1000));
    const hours = Math.floor(totalSeconds / 3600);
    const minutes = Math.floor((totalSeconds % 3600) / 60);
    const seconds = totalSeconds % 60;
    if (hours > 0) {
        return `${hours}:${String(minutes).padStart(2, "0")}:${String(seconds).padStart(2, "0")}`;
    }
    return `${String(minutes).padStart(2, "0")}:${String(seconds).padStart(2, "0")}`;
}

/** 将任务账单摘要格式化为简洁积分文案（零积分或无账单返回空字符串，不伪造费用）。 */
export function formatTaskBillingSummary(billing: GenerationTask["billing"]): string {
    if (!billing) return "";
    if (billing.status === "settled" && typeof billing.chargedMicrocredits === "number" && billing.chargedMicrocredits > 0) {
        return `实扣 ${formatCredits(billing.chargedMicrocredits)} 积分`;
    }
    if (billing.status === "refunded") {
        return "已退还";
    }
    if (billing.status === "uncertain") {
        return "计费待核对";
    }
    const reserved = billing.reservedMicrocredits > 0 ? billing.reservedMicrocredits : billing.amountMicrocredits;
    if (reserved > 0) {
        return `预扣 ${formatCredits(reserved)} 积分`;
    }
    return "";
}

function matchExistingNodeId(candidate: string | undefined, nodes: readonly CanvasNodeData[]): string | undefined {
    const trimmed = candidate?.trim();
    if (!trimmed) return undefined;
    if (nodes.some((node) => node.id === trimmed)) return trimmed;
    for (const suffix of DERIVED_NODE_ID_SUFFIXES) {
        if (trimmed.endsWith(suffix)) {
            const baseId = trimmed.slice(0, -suffix.length);
            if (baseId && nodes.some((node) => node.id === baseId)) return baseId;
        }
    }
    return undefined;
}

/**
 * 将进行中任务精确关联到当前画布中真实存在的节点 ID：
 * 1. 优先匹配 clientContext.nodeId（兼容派生子任务后缀回退原节点）；
 * 2. 其次按服务端 task.id 匹配节点的 metadata.taskId / clientTaskId / videoDraftSourceTaskId（活跃节点优先）；
 * 3. 再次按 clientContext.batchId 回退到同批次或批次根节点；
 * 4. 最后解析 inputJson 中的顶层 / metadata / _exec 节点 ID；
 * 若画布中已不存在对应节点一律返回 undefined，禁止返回幽灵 ID 导致点击静默失效。
 */
export function resolveGenerationTaskNodeId(task: GenerationTask, nodes: readonly CanvasNodeData[]): string | undefined {
    const byContext = matchExistingNodeId(task.clientContext?.nodeId, nodes);
    if (byContext) return byContext;

    const taskId = task.id?.trim();
    if (taskId) {
        const matchesTaskRef = (node: CanvasNodeData) =>
            node.metadata?.taskId === taskId ||
            node.metadata?.clientTaskId === taskId ||
            node.metadata?.videoDraftSourceTaskId === taskId;
        const activeMatch = nodes.find(
            (node) => ACTIVE_NODE_STATUSES.has(node.metadata?.status || "") && matchesTaskRef(node),
        );
        if (activeMatch) return activeMatch.id;
        const anyMatch = nodes.find(matchesTaskRef);
        if (anyMatch) return anyMatch.id;
    }

    const batchId = task.clientContext?.batchId?.trim();
    if (batchId) {
        const byBatch =
            nodes.find((node) => node.id === batchId) ||
            nodes.find((node) => node.metadata?.batchRootId === batchId && ACTIVE_NODE_STATUSES.has(node.metadata?.status || "")) ||
            nodes.find((node) => node.metadata?.batchRootId === batchId);
        if (byBatch) return byBatch.id;
    }

    const parsedNodeId = matchExistingNodeId(parseTaskInputNodeId(task.inputJson), nodes);
    if (parsedNodeId) return parsedNodeId;

    return undefined;
}

function parseTaskInputNodeId(inputJson?: string) {
    if (!inputJson?.trim()) return undefined;
    try {
        const input = JSON.parse(inputJson) as {
            nodeId?: unknown;
            metadata?: { nodeId?: unknown };
            _exec?: { nodeId?: unknown };
        };
        const candidates = [input.nodeId, input.metadata?.nodeId, input._exec?.nodeId];
        for (const item of candidates) {
            if (typeof item === "string" && item.trim()) return item.trim();
        }
        return undefined;
    } catch {
        return undefined;
    }
}

export function generationTaskNodeTitle(task: GenerationTask, nodes: readonly CanvasNodeData[], nodeId?: string) {
    const node = nodeId ? nodes.find((item) => item.id === nodeId) : undefined;
    const title = node?.title?.trim();
    if (title) return title;
    const prompt = task.prompt?.trim();
    if (prompt) return prompt.length > 48 ? `${prompt.slice(0, 48)}…` : prompt;
    return generationTaskTypeLabel(task.type);
}
