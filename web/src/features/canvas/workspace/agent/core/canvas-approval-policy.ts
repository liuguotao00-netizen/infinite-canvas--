import type { CanvasAgentActionCard as ActionCard, CanvasAgentWork } from "@/features/canvas/types/canvas-agent-work";
import type { CanvasAgentToolEvent, CanvasAgentWaitingCall } from "@/shared/types/canvas";

/**
 * 画布审批纯规则：只依据已鉴权的 work / actions / Run 投影判断当前阶段、作用域与可执行动作。
 * 本文件不依赖 React、Query、HTTP 或 assistant-ui；任何不一致都返回不可操作原因，绝不挑选第一条候选。
 */

type CanvasApprovalRuntime = "api" | "external";

export type CanvasApprovalScope = {
    account?: string;
    projectId: string;
    conversationId: string;
    runtime: CanvasApprovalRuntime;
};

export type CanvasApprovalRunProjection = {
    runId: string;
    projectId?: string;
    conversationId?: string;
    waitingCall?: CanvasAgentWaitingCall | null;
    toolEvents: readonly CanvasAgentToolEvent[];
    /** 已校验但无法恢复可信审批事实时的只读原因（例如原 Run 已结束或不归属当前会话）。 */
    unavailableReason?: string;
    terminal?: boolean;
};

/** 用户点击时冻结的完整阶段身份；ToolApproval 回调与业务命令都必须核对同一身份。 */
export type CanvasApprovalStageIdentity = {
    account?: string;
    projectId: string;
    conversationId: string;
    runtime: CanvasApprovalRuntime;
    runId: string;
    callId: string;
    tool: string;
    waitingCallId: string;
    formId: string;
    formVersion: number;
    approvalId: string;
    stage: string;
    version: number;
    digest: string;
    expiresAt: string;
};

type CanvasApprovalPreviewItem = {
    label: string;
    title: string;
    detail: string;
    nodeId?: string;
};

type CanvasApprovalBatchItem = {
    index: number;
    nodeId: string;
    title?: string;
};

export type CanvasApprovalBatchMeta = {
    batchId: string;
    mode: "image" | "video" | "audio";
    totalItems: number;
    concurrency: number;
    canary: boolean;
    capMicrocredits: number;
    summary?: string;
};

type CanvasApprovalPrice = {
    model?: unknown;
    amountMicrocredits?: unknown;
    reservedAmountMicrocredits?: unknown;
    authorizedHoldLimitMicrocredits?: unknown;
    chargeLimitMicrocredits?: unknown;
    version?: unknown;
    channel?: unknown;
    tier?: unknown;
    pricePolicy?: unknown;
    billingMode?: unknown;
    businessQuantity?: unknown;
    expiresAt?: unknown;
};

type CanvasApprovalQuote = {
    amountMicrocredits: number;
    reservedAmountMicrocredits?: number;
    authorizedHoldLimitMicrocredits?: number;
    chargeLimitMicrocredits?: number;
    model: string;
    priceVersion?: number;
    pricePolicy?: string;
    billingMode?: string;
    businessQuantity?: number;
    batch?: CanvasApprovalBatchMeta;
};

export type CanvasApprovalCardModel = {
    card: ActionCard;
    kind: "pending" | "resumable" | "recoverable";
    /** 只有首次批准（pending 且阶段可信）拥有该身份；继续/核对不使用 ToolApproval。 */
    identity?: CanvasApprovalStageIdentity;
    summary: string;
    previews: CanvasApprovalPreviewItem[];
    commandText?: string;
    quote?: CanvasApprovalQuote;
    quoteMissing?: boolean;
    canApprove: boolean;
    approveBlockedReason?: string;
    canReject: boolean;
};

type CanvasApprovalBlockCode =
    | "syncing_actions"
    | "syncing_run"
    | "run_scope_conflict"
    | "run_terminal"
    | "run_untrusted"
    | "scope_conflict"
    | "duplicate_candidate"
    | "expired"
    | "invalid_waiting";

export type CanvasApprovalResolution = {
    /** 首次批准：唯一匹配的待审批阶段；无法操作时保留展示但禁止决定。 */
    pending?: CanvasApprovalCardModel;
    /** 继续已批准、待核对：直接走共享业务命令。 */
    cards: CanvasApprovalCardModel[];
    status: "none" | "ready" | "syncing" | "blocked";
    blockedCode?: CanvasApprovalBlockCode;
    blockedReason?: string;
    /** work/actions/Run 投影不匹配时触发一次合并回读。 */
    needsReread: boolean;
    /** API 模式下需要按 Run 快照恢复审批投影（工具缺失、等待指针缺失或本地记录不完整）。 */
    needsRunRecovery: boolean;
    canAnswerForm: boolean;
};

export type CanvasApprovalCommand = {
    operations?: unknown[];
    result?: Record<string, unknown>;
    args?: Record<string, unknown>;
    proposal?: { args?: Record<string, unknown>; selection?: Record<string, unknown>; auto?: boolean };
    request?: {
        Prompt?: string;
        NodeID?: string;
        Selection?: { logicalModelId?: string; channelId?: string; modelKey?: string };
        Options?: Record<string, unknown>;
    };
    price?: CanvasApprovalPrice;
    batchId?: string;
    mode?: "image" | "video" | "audio" | string;
    totalItems?: number;
    concurrency?: number;
    canary?: boolean;
    capMicrocredits?: number;
    summary?: string;
    displayModelName?: string;
    selection?: { logicalModelId?: string; channelId?: string; modelKey?: string };
    model?: string;
    channelId?: string;
    logicalModelId?: string;
    items?: CanvasApprovalBatchItem[];
    action?: "submit" | "cancel" | string;
    callHash?: string;
    jobId?: string;
    reason?: string;
    jobInput?: {
        deviceId?: string;
        command?: string;
        timeoutSec?: number;
        summary?: string;
        arguments?: Record<string, unknown>;
        inputArtifactIds?: string[];
        outputFilename?: string;
    };
    preview?: {
        kind?: string;
        title?: string;
        description?: string;
        callHash?: string;
        items?: Array<{ operation?: string; summary?: string; details?: string[] }>;
    };
};

const BATCH_MODE_LABELS: Record<"image" | "video" | "audio", string> = {
    image: "图片",
    video: "视频",
    audio: "音频",
};

const BATCH_DEFAULT_MODELS: Record<"image" | "video" | "audio", string> = {
    image: "批量图片模型",
    video: "批量视频模型",
    audio: "批量音频模型",
};

function isBatchMode(value: unknown): value is "image" | "video" | "audio" {
    return value === "image" || value === "video" || value === "audio";
}

function isBatchApprovalCommand(command: CanvasApprovalCommand | undefined, tool?: string): boolean {
    if (tool === "generate_media_batch") return true;
    return tool === undefined && typeof command?.batchId === "string" && command.batchId.trim().length > 0;
}

export function parseCanvasApprovalCommand(raw: string): CanvasApprovalCommand | undefined {
    try {
        const parsed: unknown = JSON.parse(raw);
        return parsed && typeof parsed === "object" && !Array.isArray(parsed) ? parsed as CanvasApprovalCommand : undefined;
    } catch {
        return undefined;
    }
}

function operationNodeId(node: unknown): string | undefined {
    if (node && typeof node === "object") {
        const id = (node as Record<string, unknown>).id;
        if (typeof id === "string" && id.trim()) return id.trim();
    }
    return undefined;
}

function operationTitle(node: unknown, fallback = "节点") {
    if (node && typeof node === "object") {
        const record = node as Record<string, unknown>;
        const title = typeof record.title === "string" ? record.title.trim() : "";
        if (title) return title;
        const id = typeof record.id === "string" ? record.id : "";
        if (id) return id;
    }
    return fallback;
}

function batchApprovalPreviews(command: CanvasApprovalCommand | undefined): CanvasApprovalPreviewItem[] {
    if (!command) return [];
    const modeLabel = isBatchMode(command.mode) ? `批量${BATCH_MODE_LABELS[command.mode]}` : "批量媒体";
    const rawItems = Array.isArray(command.items)
        ? command.items
        : Array.isArray(command.args?.items)
            ? command.args.items
            : [];
    return rawItems.flatMap((raw, idx) => {
        if (!raw || typeof raw !== "object") return [];
        const record = raw as Record<string, unknown>;
        const index = typeof record.index === "number" && Number.isSafeInteger(record.index) && record.index >= 0
            ? record.index
            : idx;
        const nodeId = typeof record.nodeId === "string" ? record.nodeId.trim() : "";
        const title = typeof record.title === "string" && record.title.trim()
            ? record.title.trim()
            : nodeId || `第 ${index + 1} 项`;
        return [{
            label: `#${index + 1}`,
            title,
            detail: modeLabel,
            ...(nodeId ? { nodeId } : {}),
        }];
    });
}

function isBridgeApprovalCommand(stage?: string, tool?: string): boolean {
    return stage === "bridge" || tool === "bridge_submit_job" || tool === "bridge_cancel_job";
}

function bridgeApprovalPreviews(command: CanvasApprovalCommand | undefined, tool?: string): CanvasApprovalPreviewItem[] {
    const items = command?.preview?.items;
    if (Array.isArray(items) && items.length > 0) {
        return items.flatMap((item) => {
            if (!item || typeof item !== "object") return [];
            const label = typeof item.operation === "string" && item.operation.trim() ? item.operation.trim() : "本机操作";
            const title = typeof item.summary === "string" && item.summary.trim()
                ? item.summary.trim()
                : (command?.preview?.title?.trim() || "本地设备任务");
            const detail = Array.isArray(item.details)
                ? item.details.filter((d): d is string => typeof d === "string" && d.trim().length > 0).join(" · ")
                : "";
            return [{ label, title, detail }];
        });
    }
    if (command?.action === "cancel" || tool === "bridge_cancel_job" || command?.jobId) {
        return [{
            label: "取消任务",
            title: command?.preview?.title?.trim() || (command?.jobId ? `本地任务 ${command.jobId}` : "取消本地设备任务"),
            detail: typeof command?.reason === "string" && command.reason.trim() ? command.reason.trim() : "请求终止本机执行",
        }];
    }
    if (command?.jobInput) {
        const cmd = command.jobInput.command?.trim() || "本机命令";
        const title = command.jobInput.summary?.trim() || command.preview?.title?.trim() || cmd;
        const details: string[] = [];
        if (command.jobInput.deviceId?.trim()) details.push(`设备 ${command.jobInput.deviceId.trim()}`);
        if (typeof command.jobInput.timeoutSec === "number" && command.jobInput.timeoutSec > 0) details.push(`超时 ${command.jobInput.timeoutSec}s`);
        return [{ label: cmd, title, detail: details.join(" · ") || "受控本地执行" }];
    }
    if (command?.preview?.title?.trim()) {
        return [{ label: "本机操作", title: command.preview.title.trim(), detail: command.preview.description?.trim() || "" }];
    }
    return [];
}

function canvasApprovalPreviews(command: CanvasApprovalCommand | undefined, tool?: string, stage?: string): CanvasApprovalPreviewItem[] {
    if (isBridgeApprovalCommand(stage, tool)) {
        return bridgeApprovalPreviews(command, tool);
    }
    if (isBatchApprovalCommand(command, tool)) {
        return batchApprovalPreviews(command);
    }
    if (!Array.isArray(command?.operations)) return [];
    return command.operations.flatMap((raw) => {
        if (!raw || typeof raw !== "object") return [];
        const op = raw as Record<string, unknown>;
        const type = String(op.type || "");
        const id = typeof op.id === "string" ? op.id : "";
        if (type === "create_node") {
            const nodeId = operationNodeId(op.node);
            return [{ label: "新增", title: operationTitle(op.node, "新节点"), detail: "创建节点", ...(nodeId ? { nodeId } : {}) }];
        }
        if (type === "patch_node") {
            const patch = op.patch && typeof op.patch === "object" ? Object.keys(op.patch as Record<string, unknown>) : [];
            return [{ label: "修改", title: id || "节点", detail: patch.length ? patch.join("、") : "更新节点字段", ...(id ? { nodeId: id } : {}) }];
        }
        if (type === "remove_node") {
            const nodeId = id || operationNodeId(op.expected);
            return [{ label: "删除", title: operationTitle(op.expected, id || "节点"), detail: "删除节点及相关连线", ...(nodeId ? { nodeId } : {}) }];
        }
        if (type === "create_connection") {
            const connection = op.connection && typeof op.connection === "object" ? op.connection as Record<string, unknown> : {};
            return [{ label: "连线", title: `${String(connection.fromNodeId || "?")} → ${String(connection.toNodeId || "?")}`, detail: "创建来源连线" }];
        }
        if (type === "remove_connection") return [{ label: "取消连线", title: id || "连线", detail: "删除连线" }];
        return [{ label: type || "操作", title: id || "画布操作", detail: "" }];
    });
}

function canvasApprovalCommandText(command: CanvasApprovalCommand | undefined, tool?: string, stage?: string) {
    if (!command) return undefined;
    if (isBridgeApprovalCommand(stage, tool)) {
        const desc = command.preview?.description?.trim();
        if (desc) return desc;
        const summary = command.jobInput?.summary?.trim() || command.preview?.title?.trim();
        return summary || undefined;
    }
    if (isBatchApprovalCommand(command, tool)) {
        const summary = typeof command.summary === "string" ? command.summary.trim() : "";
        if (summary) return summary;
        if (typeof command.totalItems === "number" && Number.isSafeInteger(command.totalItems) && command.totalItems > 0 && isBatchMode(command.mode)) {
            return `批量生成 ${command.totalItems} 项${BATCH_MODE_LABELS[command.mode]}`;
        }
        return undefined;
    }
    if (command.price && command.request) {
        const options = command.request.Options || {};
        const lines = [command.request.Prompt || ""];
        for (const [key, value] of Object.entries(options)) {
            if (value !== undefined && value !== null && value !== "") lines.push(`${key}: ${String(value)}`);
        }
        return lines.filter(Boolean).join("\n");
    }
    if (Array.isArray(command.operations) && command.operations.length) return JSON.stringify(command.operations, null, 2);
    return undefined;
}

/** 报价必须有模型与明确的非负整数积分上限；缺失或未知金额返回 missing，UI 不得显示成 0。支持批量媒体封顶报价（含免单 0）。 */
export function resolveCanvasApprovalQuote(
    command: CanvasApprovalCommand | undefined,
    tool?: string,
): { quote?: CanvasApprovalQuote; missing: boolean } {
    if (isBatchApprovalCommand(command, tool)) {
        const batchId = typeof command?.batchId === "string" ? command.batchId.trim() : "";
        const mode = command?.mode;
        const totalItems = command?.totalItems;
        const capMicrocredits = command?.capMicrocredits;
        const concurrency = typeof command?.concurrency === "number" && Number.isSafeInteger(command.concurrency) && command.concurrency >= 0
            ? command.concurrency
            : 1;
        if (
            !batchId
            || !isBatchMode(mode)
            || typeof totalItems !== "number"
            || !Number.isSafeInteger(totalItems)
            || totalItems <= 0
            || typeof capMicrocredits !== "number"
            || !Number.isSafeInteger(capMicrocredits)
            || capMicrocredits < 0
        ) {
            return { missing: true };
        }
        const priceModel = typeof command?.price?.model === "string" ? command.price.model.trim() : "";
        const displayModelName = typeof command?.displayModelName === "string" ? command.displayModelName.trim() : "";
        const legacyModel = typeof command?.model === "string" ? command.model.trim() : "";
        const selectionLogical = typeof command?.selection?.logicalModelId === "string" ? command.selection.logicalModelId.trim() : "";
        const selectionModelKey = typeof command?.selection?.modelKey === "string" ? command.selection.modelKey.trim() : "";
        const model = displayModelName
            || legacyModel
            || selectionLogical
            || selectionModelKey
            || (typeof command?.logicalModelId === "string" ? command.logicalModelId.trim() : "")
            || priceModel
            || BATCH_DEFAULT_MODELS[mode];
        const summary = typeof command?.summary === "string" && command.summary.trim() ? command.summary.trim() : undefined;
        return {
            quote: {
                model,
                amountMicrocredits: capMicrocredits,
                chargeLimitMicrocredits: capMicrocredits,
                batch: {
                    batchId,
                    mode,
                    totalItems,
                    concurrency,
                    canary: command?.canary === true,
                    capMicrocredits,
                    ...(summary ? { summary } : {}),
                },
            },
            missing: false,
        };
    }

    const price = command?.price;
    const request = command?.request;
    if (!price || typeof price !== "object" || !request || typeof request !== "object") return { missing: true };
    const model = typeof price.model === "string" ? price.model.trim() : "";
    const amount = price.amountMicrocredits;
    const nodeId = typeof request.NodeID === "string" ? request.NodeID.trim() : "";
    const operations = Array.isArray(command?.operations) ? command.operations.length : 0;
    if (!model || typeof amount !== "number" || !Number.isSafeInteger(amount) || amount < 0 || !nodeId || operations === 0) return { missing: true };
    if (price.version !== undefined && (typeof price.version !== "number" || !Number.isSafeInteger(price.version) || price.version < 1)) return { missing: true };
    const optionalPositiveInteger = (value: unknown) => {
        if (value === undefined || value === null) return undefined;
        if (typeof value !== "number" || !Number.isSafeInteger(value) || value < 0) return undefined;
        return value;
    };
    const reserved = optionalPositiveInteger(price.reservedAmountMicrocredits);
    const holdLimit = optionalPositiveInteger(price.authorizedHoldLimitMicrocredits);
    const chargeLimit = optionalPositiveInteger(price.chargeLimitMicrocredits);
    if (holdLimit !== undefined && reserved !== undefined && holdLimit < reserved) return { missing: true };
    return {
        quote: {
            model, amountMicrocredits: amount,
            ...(reserved !== undefined ? { reservedAmountMicrocredits: reserved } : {}),
            ...(holdLimit !== undefined ? { authorizedHoldLimitMicrocredits: holdLimit } : {}),
            ...(chargeLimit !== undefined ? { chargeLimitMicrocredits: chargeLimit } : {}),
            ...(typeof price.version === "number" && price.pricePolicy !== undefined ? { priceVersion: price.version } : {}),
            ...(typeof price.pricePolicy === "string" && price.pricePolicy.trim() ? { pricePolicy: price.pricePolicy.trim() } : {}),
            ...(typeof price.billingMode === "string" && price.billingMode.trim() ? { billingMode: price.billingMode.trim() } : {}),
            ...(typeof price.businessQuantity === "number" && Number.isSafeInteger(price.businessQuantity) && price.businessQuantity > 0 ? { businessQuantity: price.businessQuantity } : {}),
        },
        missing: false,
    };
}

function inScope(card: ActionCard, scope: CanvasApprovalScope) {
    return card.intent.runtime === scope.runtime
        && card.intent.projectId === scope.projectId
        && card.intent.conversationId === scope.conversationId;
}

function actionSummary(
    card: ActionCard,
    command: CanvasApprovalCommand | undefined,
    previews: CanvasApprovalPreviewItem[],
    quote: CanvasApprovalQuote | undefined,
    quoteMissing: boolean,
) {
    if (card.intent.stage === "bridge") {
        const previewTitle = command?.preview?.title?.trim();
        if (previewTitle) return previewTitle;
        if (previews.length >= 1) return `${previews[0]!.label} · ${previews[0]!.title}`;
        return "待确认本机设备操作";
    }
    if (card.intent.stage === "media") {
        if (quote?.batch) {
            return quote.batch.summary
                || `批量${BATCH_MODE_LABELS[quote.batch.mode]} · 共 ${quote.batch.totalItems} 项 · 封顶 ${quote.amountMicrocredits / 1_000_000} 积分`;
        }
        if (quote) return `${quote.model} · 本次最多 ${quote.amountMicrocredits / 1_000_000} 积分`;
        return quoteMissing ? "报价信息不完整，暂不能确认付费" : "待确认单次付费生成";
    }
    if (previews.length === 1) return `${previews[0]!.label} · ${previews[0]!.title}`;
    if (previews.length > 1) return `画布修改 · ${previews.length} 项`;
    return "待确认画布修改";
}

function pendingModel(card: ActionCard, scope: CanvasApprovalScope, waiting: NonNullable<CanvasAgentWork["waiting"]>, now: number, identityAllowed: boolean): { model: CanvasApprovalCardModel; expired: boolean } {
    const command = parseCanvasApprovalCommand(card.intent.command);
    const previews = canvasApprovalPreviews(command, card.intent.tool, card.intent.stage);
    const commandText = canvasApprovalCommandText(command, card.intent.tool, card.intent.stage);
    const isMedia = card.intent.stage === "media";
    const quoteResult = isMedia ? resolveCanvasApprovalQuote(command, card.intent.tool) : { missing: false };
    const quote = quoteResult.quote;
    const quoteMissing = isMedia && quoteResult.missing;
    const expiresAtMs = Date.parse(card.approval.expiresAt);
    const expired = !Number.isFinite(expiresAtMs) || expiresAtMs <= now;
    const hasPreview = previews.length > 0 || Boolean(commandText) || Boolean(quote?.batch);
    let approveBlockedReason: string | undefined;
    if (expired) approveBlockedReason = "审批已过期";
    else if (isMedia && quoteMissing) approveBlockedReason = "报价信息不完整，无法确认付费";
    else if (!hasPreview) approveBlockedReason = "无法读取操作预览，不能确认执行";
    const canApprove = identityAllowed && !approveBlockedReason;
    const canReject = identityAllowed && !expired;
    const model: CanvasApprovalCardModel = {
        card,
        kind: "pending",
        ...(identityAllowed && !expired ? {
            identity: {
                account: scope.account,
                projectId: scope.projectId,
                conversationId: scope.conversationId,
                runtime: scope.runtime,
                runId: waiting.runId,
                callId: waiting.callId,
                tool: waiting.tool,
                waitingCallId: waiting.id,
                formId: waiting.formId,
                formVersion: waiting.formVersion,
                approvalId: card.approval.approvalId,
                stage: card.intent.stage,
                version: card.intent.version,
                digest: card.intent.digest,
                expiresAt: card.approval.expiresAt,
            } satisfies CanvasApprovalStageIdentity,
        } : {}),
        summary: actionSummary(card, command, previews, quote, quoteMissing),
        previews,
        ...(commandText ? { commandText } : {}),
        ...(quote ? { quote } : {}),
        ...(quoteMissing ? { quoteMissing: true } : {}),
        canApprove: Boolean(canApprove),
        ...(approveBlockedReason ? { approveBlockedReason } : {}),
        canReject: Boolean(canReject),
    };
    return { model, expired };
}

function followUpModel(card: ActionCard, kind: Exclude<CanvasApprovalCardModel["kind"], "pending">): CanvasApprovalCardModel {
    const command = parseCanvasApprovalCommand(card.intent.command);
    const previews = canvasApprovalPreviews(command, card.intent.tool, card.intent.stage);
    const commandText = canvasApprovalCommandText(command, card.intent.tool, card.intent.stage);
    const isMedia = card.intent.stage === "media";
    const quote = isMedia ? resolveCanvasApprovalQuote(command, card.intent.tool).quote : undefined;
    return {
        card,
        kind,
        summary: kind === "resumable"
            ? "已批准，等待继续执行"
            : (card.intent.stage === "canvas"
                ? "画布操作结果待核对"
                : card.intent.stage === "bridge"
                    ? "本机设备任务状态待核对"
                    : "原任务交付待核对"),
        previews,
        ...(commandText ? { commandText } : {}),
        ...(quote ? { quote } : {}),
        canApprove: true,
        canReject: false,
    };
}

function validateApiRunProjection(
    run: CanvasApprovalRunProjection | null | undefined,
    waiting: NonNullable<CanvasAgentWork["waiting"]>,
    scope: CanvasApprovalScope,
): { ok: true } | { ok: false; code: CanvasApprovalBlockCode; reason: string; reread: boolean; recovery: boolean } {
    if (!run || run.runId !== waiting.runId) {
        return { ok: false, code: "syncing_run", reason: "正在同步 Run 审批状态…", reread: false, recovery: true };
    }
    if (run.unavailableReason) {
        return { ok: false, code: "run_untrusted", reason: run.unavailableReason, reread: false, recovery: false };
    }
    if ((run.projectId !== undefined && run.projectId !== scope.projectId)
        || (run.conversationId !== undefined && run.conversationId !== scope.conversationId)) {
        return { ok: false, code: "run_scope_conflict", reason: "Run 归属与当前会话不一致，无法确认审批", reread: false, recovery: false };
    }
    const pointer = run.waitingCall;
    const pointerMatches = Boolean(pointer)
        && pointer!.waitingCallId === waiting.id
        && pointer!.runtime === "api"
        && pointer!.callId === waiting.callId
        && pointer!.formId === waiting.formId
        && pointer!.formVersion === waiting.formVersion
        && pointer!.status === "waiting"
        && (pointer!.kind === undefined || pointer!.kind === "approval")
        && (pointer!.tool === undefined || pointer!.tool === waiting.tool);
    if (!pointerMatches) {
        return { ok: false, code: "syncing_run", reason: "正在核对 Run 等待阶段…", reread: true, recovery: true };
    }
    const matching = run.toolEvents.filter((event) => event.id === waiting.callId);
    const event = matching.length === 1 ? matching[0] : undefined;
    const eventMatches = Boolean(event)
        && event!.status === "pending"
        && event!.pendingCode === "waiting_approval"
        && event!.name === waiting.tool
        && event!.approvalId === waiting.formId
        && event!.waitingCallId === waiting.id
        && (event!.formVersion === undefined || event!.formVersion === waiting.formVersion);
    if (!eventMatches) {
        return {
            ok: false,
            code: matching.length > 1 ? "duplicate_candidate" : "syncing_run",
            reason: matching.length > 1 ? "Run 中存在多个同名工具调用，无法安全确认审批" : "正在核对 Run 工具投影…",
            reread: matching.length <= 1,
            recovery: matching.length <= 1,
        };
    }
    return { ok: true };
}

/**
 * 解析当前交互状态。`waiting` 是唯一入口：没有等待时即使 actions 仍有 pending 卡也不展示按钮；
 * 继续/核对仅以当前作用域内权威卡状态为准，画布单步撤销由工具行内联 CAS 通道独占承载。
 */
export function resolveCanvasInteraction(input: {
    scope: CanvasApprovalScope;
    work?: CanvasAgentWork | null;
    actions?: readonly ActionCard[] | null;
    run?: CanvasApprovalRunProjection | null;
    now?: number;
}): CanvasApprovalResolution {
    const { scope, work } = input;
    const now = input.now ?? Date.now();
    const actionsLoaded = input.actions !== undefined && input.actions !== null;
    const allActions = input.actions ?? [];
    const waiting = work?.waiting;
    const inScopeActions = allActions.filter((card) => inScope(card, scope));

    const cards: CanvasApprovalCardModel[] = [];
    const seenApprovalIds = new Set<string>();
    const pushCard = (card: ActionCard, kind: Exclude<CanvasApprovalCardModel["kind"], "pending">) => {
        if (seenApprovalIds.has(card.approval.approvalId)) return;
        seenApprovalIds.add(card.approval.approvalId);
        cards.push(followUpModel(card, kind));
    };
    for (const card of inScopeActions) {
        if (card.approval.state === "approved" && card.attempt.state === "ready") pushCard(card, "resumable");
        if (card.approval.state === "approved" && ["claimed", "unconfirmed"].includes(card.attempt.state)) {
            let inProgress = false;
            try {
                inProgress = (JSON.parse(card.attempt.receipt || "{}") as { inProgress?: boolean }).inProgress === true;
            } catch {
                inProgress = false;
            }
            if (!inProgress) pushCard(card, "recoverable");
        }
    }

    const form = work?.form;
    const canAnswerForm = Boolean(
        form
        && form.state === "waiting_input"
        && waiting
        && waiting.status === "waiting"
        && waiting.kind === "form" && waiting.tool === "present_choices"
        && waiting.id && waiting.callId && waiting.runId && form.id && form.version > 0
        && Date.parse(form.expires) > now && !form.answers
        && waiting.runtime === scope.runtime
        && waiting.formId === form.id
        && waiting.formVersion === form.version,
    );

    if (!waiting || waiting.kind !== "approval" || waiting.status !== "waiting") {
        return { cards, status: cards.length ? "ready" : "none", needsReread: false, needsRunRecovery: false, canAnswerForm };
    }

    if (waiting.runtime !== scope.runtime) {
        return { cards, status: cards.length ? "ready" : "none", needsReread: false, needsRunRecovery: false, canAnswerForm };
    }
    if (!waiting.id || !waiting.callId || !waiting.tool || !waiting.formId || !waiting.runId || !Number.isSafeInteger(waiting.formVersion) || waiting.formVersion < 0) {
        return {
            cards, status: "blocked", blockedCode: "invalid_waiting", blockedReason: "等待信息不完整，无法确认审批",
            needsReread: true, needsRunRecovery: scope.runtime === "api", canAnswerForm,
        };
    }

    if (scope.runtime === "api" && input.run?.terminal && input.run.runId === waiting.runId) {
        return {
            cards: cards.filter(({ card }) => card.intent.runId !== waiting.runId),
            status: "blocked", blockedCode: "run_terminal", blockedReason: "原 Run 已结束，该审批不再可操作",
            needsReread: false, needsRunRecovery: false, canAnswerForm: false,
        };
    }
    if (!actionsLoaded) {
        return {
            cards, status: "syncing", blockedCode: "syncing_actions", blockedReason: "正在同步审批信息…",
            needsReread: false, needsRunRecovery: false, canAnswerForm,
        };
    }

    const sameApproval = allActions.filter((card) => card.approval.approvalId === waiting.formId);
    const foreign = sameApproval.filter((card) => !inScope(card, scope) || card.intent.runId !== waiting.runId || card.intent.callId !== waiting.callId || card.intent.tool !== waiting.tool);
    if (foreign.length > 0) {
        return {
            cards, status: "blocked", blockedCode: "scope_conflict", blockedReason: "审批归属与当前会话不一致，无法确认",
            needsReread: false, needsRunRecovery: false, canAnswerForm,
        };
    }
    const candidates = sameApproval.filter((card) => card.approval.state === "pending" && card.attempt.state === "waiting");
    if (sameApproval.length === 0) {
        return {
            cards, status: "syncing", blockedCode: "syncing_actions", blockedReason: "正在同步审批动作…",
            needsReread: true, needsRunRecovery: false, canAnswerForm,
        };
    }
    if (candidates.length === 0) {
        return {
            cards, status: "syncing", blockedCode: "syncing_actions", blockedReason: "审批状态已变化，正在重新同步…",
            needsReread: true, needsRunRecovery: false, canAnswerForm,
        };
    }
    if (candidates.length > 1 || sameApproval.length > 1) {
        return {
            cards, status: "blocked", blockedCode: "duplicate_candidate", blockedReason: "检测到多个审批候选，无法安全确认",
            needsReread: false, needsRunRecovery: false, canAnswerForm,
        };
    }
    const candidate = candidates[0]!;
    if (candidate.intent.version !== waiting.formVersion || candidate.intent.projectId !== scope.projectId || candidate.intent.conversationId !== scope.conversationId) {
        return {
            cards, status: "syncing", blockedCode: "syncing_actions", blockedReason: "审批阶段版本不一致，正在重新同步…",
            needsReread: true, needsRunRecovery: false, canAnswerForm,
        };
    }

    if (scope.runtime === "api") {
        const runCheck = validateApiRunProjection(input.run, waiting, scope);
        if (!runCheck.ok) {
            return {
                cards, status: "blocked", blockedCode: runCheck.code, blockedReason: runCheck.reason,
                needsReread: runCheck.reread, needsRunRecovery: runCheck.recovery, canAnswerForm,
            };
        }
    }

    const { model, expired } = pendingModel(candidate, scope, waiting, now, true);
    if (expired) {
        return {
            pending: model, cards, status: "syncing", blockedCode: "expired", blockedReason: "审批已过期，正在重新同步状态…",
            needsReread: true, needsRunRecovery: false, canAnswerForm,
        };
    }
    return { pending: model, cards, status: "ready", needsReread: false, needsRunRecovery: false, canAnswerForm };
}

/** 判断本地 Run 投影是否足以证明当前待审批阶段；恢复层据此决定是否回读 Run 快照。 */
export function isTrustedApiApprovalProjection(
    run: CanvasApprovalRunProjection | null | undefined,
    waiting: NonNullable<CanvasAgentWork["waiting"]> | undefined,
    scope: CanvasApprovalScope,
): boolean {
    if (!waiting || waiting.kind !== "approval" || waiting.status !== "waiting" || waiting.runtime !== "api") return false;
    return validateApiRunProjection(run, waiting, scope).ok;
}

export function isCanvasApprovalStageEqual(left: CanvasApprovalStageIdentity | undefined, right: CanvasApprovalStageIdentity | undefined): boolean {
    if (!left || !right) return false;
    return left.account === right.account
        && left.projectId === right.projectId
        && left.conversationId === right.conversationId
        && left.runtime === right.runtime
        && left.runId === right.runId
        && left.callId === right.callId
        && left.tool === right.tool
        && left.waitingCallId === right.waitingCallId
        && left.formId === right.formId
        && left.formVersion === right.formVersion
        && left.approvalId === right.approvalId
        && left.stage === right.stage
        && left.version === right.version
        && left.digest === right.digest
        && left.expiresAt === right.expiresAt;
}

export function canvasApprovalStageKey(identity: CanvasApprovalStageIdentity): string {
    return [identity.account ?? "", identity.projectId, identity.conversationId, identity.runtime, identity.runId, identity.callId, identity.approvalId, identity.version, identity.digest, identity.waitingCallId, identity.formVersion].join("|");
}

export function pendingActionBlockedReason(card: CanvasApprovalCardModel, decision: "approved" | "rejected"): string | undefined {
    if (!card.identity) return "审批阶段已失效，无法提交决定";
    if (decision === "approved" && !card.canApprove) return card.approveBlockedReason || "当前审批不可批准";
    if (decision === "rejected" && !card.canReject) return "当前审批不可拒绝";
    return undefined;
}
