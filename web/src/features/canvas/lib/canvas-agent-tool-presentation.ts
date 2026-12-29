import { canvasAgentToolPresentation, hasCanvasAgentToolPresentation } from "@/shared/lib/agent-tool-meta";
import { CANVAS_AGENT_TOOL_DEFERRED_CODES, type CanvasAgentToolResult } from "@/shared/types/canvas-agent";
import type { CanvasAgentToolEvent } from "@/shared/types/canvas";

type CanvasAgentToolTone = "running" | "waiting" | "review" | "success" | "deferred" | "error";

type CanvasAgentToolCardView = {
    title: string;
    statusLabel: string;
    tone: CanvasAgentToolTone;
    color: string;
    summary: string;
    details: string[];
    hint?: string;
    terminal: boolean;
};

const TONE_COLORS: Record<CanvasAgentToolTone, string> = {
    running: "#f59e0b",
    waiting: "#2563eb",
    review: "#b45309",
    success: "#22c55e",
    deferred: "#64748b",
    error: "#ef4444",
};

const REQUIRED_ACTION_HINTS: Record<string, string> = {
    fix_arguments: "修正参数后重试",
    reread_canvas: "重新读取画布后再决定",
    retry: "可稍后重试",
    ask_user: "需要用户确认或配置",
    report_to_user: "请向用户说明原因",
    resend: "审批处理完成后重新发送",
    review: "请核对真实回执",
};

const DEFERRED_LABELS: Record<string, string> = {
    approval_deferred: "未执行（等待审批）",
    approval_rejected: "已拒绝，未执行",
    approval_expired: "审批已过期，未执行",
    approval_invalidated: "审批已失效，未执行",
    superseded_by_node: "已由手动任务接管",
    timeout: "超时，未执行",
    cancelled: "已取消，未执行",
};

const DEFERRED_SUMMARIES: Record<string, string> = {
    approval_deferred: "前置审批暂停，同批调用未执行，审批处理后可重新发送",
    approval_rejected: "用户拒绝了本次操作，没有产生副作用",
    approval_expired: "审批已过期，没有执行该调用",
    approval_invalidated: "权限或目标已变化，原审批失效，没有执行该调用",
    superseded_by_node: "用户已手动提交同节点生成任务，Agent 审批已关闭且未重复创建任务",
    timeout: "等待超时且确认未执行，不会自动重试",
    cancelled: "调用在提交前已取消，没有产生副作用",
};

const OUTCOME_LABELS: Record<string, string> = {
    completed: "已完成",
    executed: "已执行",
    draft_created: "已创建草稿，尚未提交",
    submitted: "已提交，生成中",
    materialized: "已生成并物化",
    answered: "已提交选择或答案",
};

const ERROR_CLASS_LABELS: Record<string, string> = {
    invalid_arguments: "参数错误",
    state_conflict: "状态冲突",
    permission_violation: "权限不足",
    upstream_failure: "上游失败",
    admission_failure: "准入拒绝",
    context_budget_exceeded: "上下文超限",
    timeout: "执行超时",
    cancelled: "已取消",
    internal: "内部错误",
    unknown: "未知错误",
};

function canvasAgentErrorClassLabel(errorClass: string): string {
    return ERROR_CLASS_LABELS[errorClass] || ERROR_CLASS_LABELS.unknown;
}

/** 统一补齐工具错误的错误分类、重试能力和修正动作，供模型自纠与用户展示。 */
export function classifyCanvasAgentToolResult(_actionName: string, result: CanvasAgentToolResult): CanvasAgentToolResult {
    if (result.ok) return result;
    const code = (result.code || "").toLowerCase();
    const withErrorLabel = (value: CanvasAgentToolResult): CanvasAgentToolResult =>
        value.errorClass && !value.errorClassLabel ? { ...value, errorClassLabel: canvasAgentErrorClassLabel(value.errorClass) } : value;
    // 统一契约结果中的 pending/deferred 不是真实失败：保留等待/未执行语义，由工具卡按非错误状态展示。
    const pendingCode = result.pendingCode
        || (code === "waiting_approval" ? "waiting_approval"
            : code === "waiting_input" ? "waiting_input"
                : code === "waiting_media" ? "waiting_media"
                    : code === "needs_review" || code === "generation_uncertain" || code === "task_unconfirmed" || code === "result_unknown" ? "needs_review"
                        : code === "interrupted" || code === "tool_interrupted" ? "interrupted" : undefined);
    if (result.pending || pendingCode) {
        return withErrorLabel({
            ...result,
            ...(pendingCode && !result.pendingCode ? { pendingCode } : {}),
            pending: true,
            retryable: false,
            ...(result.requiredAction ? {} : { requiredAction: "review" as const }),
        });
    }
    const deferredCode = result.deferredCode || ((CANVAS_AGENT_TOOL_DEFERRED_CODES as readonly string[]).includes(code) ? code as CanvasAgentToolResult["deferredCode"] : undefined);
    if (result.deferred || deferredCode) {
        const deferredAction = deferredCode === "approval_deferred" || deferredCode === "superseded_by_node"
            ? "resend" as const
            : deferredCode === "timeout" || deferredCode === "cancelled"
                ? "report_to_user" as const
                : deferredCode ? "review" as const : undefined;
        return {
            ...result,
            ...(deferredCode && !result.deferredCode ? { deferredCode } : {}),
            deferred: true,
            retryable: false,
            ...(deferredAction && !result.requiredAction ? { requiredAction: deferredAction } : {}),
        };
    }
    if (result.errorClass) return withErrorLabel(result);
    const classify = (errorClass: NonNullable<CanvasAgentToolResult["errorClass"]>, retryable: boolean, requiredAction: NonNullable<CanvasAgentToolResult["requiredAction"]>): CanvasAgentToolResult => ({
        ...result,
        errorClass,
        errorClassLabel: canvasAgentErrorClassLabel(errorClass),
        retryable,
        requiredAction,
    });
    if (/budget_exceeded|quota_exceeded|insufficient/.test(code)) return classify("admission_failure", false, "report_to_user");
    if (/not_found|missing|conflict|stale|not_selected|not_media_node/.test(code)) return classify("state_conflict", false, "reread_canvas");
    if (/validation_failed|invalid_arguments/.test(code)) return classify("invalid_arguments", false, "fix_arguments");
    if (/timeout|timed_out/.test(code)) return classify("timeout", false, "report_to_user");
    if (/cancelled|canceled/.test(code)) return classify("cancelled", false, "report_to_user");
    if (/generation_failed|upstream|rate_limit|network/.test(code)) return classify("upstream_failure", true, "retry");
    if (/model_not_configured|not_configured|login|permission|forbidden|unauthorized|not_allowed/.test(code)) return classify("permission_violation", false, "ask_user");
    return classify("unknown", false, "report_to_user");
}

function deliveryLabels(tool: CanvasAgentToolEvent): { override?: string; suffix: string[]; details: string[] } {
    const details: string[] = [];
    const suffix: string[] = [];
    let override: string | undefined;
    const delivery = tool.delivery;
    if (!delivery) return { suffix, details };
    if (delivery.draft) {
        if (!delivery.draft.submitted && (tool.outcome === "draft_created" || !tool.outcome)) override = "已创建草稿，尚未提交";
        if (delivery.draft.nodeId) details.push(`${tool.outcome === "draft_created" ? "草稿节点" : "节点"} ${delivery.draft.nodeId}`);
    }
    if (delivery.submission) {
        if (delivery.submission.submitted && delivery.submission.taskId) details.push(`任务 ${delivery.submission.taskId}`);
        if (!delivery.submission.submitted && delivery.submission.known !== false && (tool.outcome === "draft_created" || tool.outcome === "submitted" || !tool.outcome)) override = "尚未提交任务";
        if (delivery.submission.known === false) suffix.push("提交结果待核对");
    }
    if (delivery.generation) {
        const status = delivery.generation.status.toLowerCase();
        const label = status === "succeeded" || status === "success" || status === "completed" ? "生成成功"
            : status === "failed" || status === "error" ? "生成失败"
                : status === "partial" ? "部分生成完成"
                    : status === "unknown" || status === "" ? "生成状态待核对"
                        : status === "running" || status === "loading" ? "生成中"
                            : status === "cancelled" || status === "stopped" ? "已取消生成"
                                : status === "queued" || status === "pending" ? "排队中" : "生成状态待核对";
        suffix.push(label);
    }
    if (delivery.materialization) {
        const { expected, materialized, failedOutputIndexes } = delivery.materialization;
        if (expected > 0 && materialized === 0) override = "生成完成，物化失败";
        else if (materialized < expected) override = `部分物化（${materialized}/${expected}）`;
        else if (expected > 0) override = "已全部物化";
        if (failedOutputIndexes?.length) details.push(`未物化输出索引 ${failedOutputIndexes.join("、")}`);
    }
    if (delivery.writeback) {
        if (delivery.writeback.state === "failed") suffix.push("回写失败");
        else if (delivery.writeback.state === "pending") suffix.push("回写待核对");
        else suffix.push("画布已回写");
    }
    if (delivery.billing) {
        if (delivery.billing.state === "pending_review") suffix.push("结算待核对");
        else if (delivery.billing.state === "refunded") suffix.push("账单已退款");
        else if (delivery.billing.state === "reserved") suffix.push("账单已预占");
        else if (delivery.billing.state === "settled") suffix.push("账单已结算");
    }
    return { override, suffix, details };
}

const LOCAL_TOOL_PRESENTATIONS: Record<string, { title: string; runningLabel: string; failureLabel: string }> = {
    generate_media_batch: { title: "批量生成媒体", runningLabel: "正在批量创建媒体任务", failureLabel: "批量生成媒体失败" },
    media_batch_control: { title: "批量媒体控制", runningLabel: "正在控制批量媒体任务", failureLabel: "批量媒体控制失败" },
    knowledge_search: { title: "知识库检索", runningLabel: "正在检索知识库", failureLabel: "知识库检索失败" },
};

function resolveToolPresentation(name: string) {
    const local = LOCAL_TOOL_PRESENTATIONS[name];
    if (local) return local;
    return canvasAgentToolPresentation(name);
}

/** 校验指定工具是否具备完整的展示元信息（含本地批量媒体工具补充）。 */
export function hasCanvasAgentToolMeta(name: string): boolean {
    return Boolean(LOCAL_TOOL_PRESENTATIONS[name]) || hasCanvasAgentToolPresentation(name);
}

/** 按终态事件/真实回执生成工具卡视图；只有真实 tool_failed 使用错误红色。 */
export function canvasAgentToolCardView(tool: CanvasAgentToolEvent): CanvasAgentToolCardView {
    const presentation = resolveToolPresentation(tool.name);
    const details: string[] = [];
    const addDetail = (value: string | undefined) => {
        if (value && value.trim() && !details.includes(value)) details.push(value);
    };
    const rawStatus = tool.status as string;
    if (rawStatus !== "running" && rawStatus !== "pending" && rawStatus !== "completed" && rawStatus !== "deferred" && rawStatus !== "failed") {
        return {
            title: presentation.title,
            statusLabel: "待核对",
            tone: "review",
            color: TONE_COLORS.review,
            summary: "工具事件状态不符合终态契约，待核对",
            details,
            hint: "不兼容旧状态记录，请核对真实回执；不会按成功或失败展示",
            terminal: false,
        };
    }
    if (tool.status === "completed" && !tool.outcome) {
        return {
            title: presentation.title,
            statusLabel: "待核对",
            tone: "review",
            color: TONE_COLORS.review,
            summary: tool.summary || "工具完成事件缺少终态 outcome，待核对",
            details,
            hint: "缺少确定业务结果，不猜测为成功或成片",
            terminal: false,
        };
    }
    if (tool.nodeId) addDetail(`节点 ${tool.nodeId}`);
    if (tool.nodeIds?.length) addDetail(`节点 ${tool.nodeIds.join("、")}`);
    if (tool.taskId) addDetail(`任务 ${tool.taskId}`);
    if (tool.approvalId) addDetail(`审批 ${tool.approvalId}`);
    if (tool.waitingCallId) addDetail(`等待调用 ${tool.waitingCallId}`);
    if (tool.userTaskId) addDetail(`手动任务 ${tool.userTaskId}`);
    if (tool.diagnosticId) addDetail(`诊断号 ${tool.diagnosticId}`);
    if (tool.revision !== undefined) addDetail(`画布版本 ${tool.revision}`);
    if (tool.mutationId) addDetail(`提交 ${tool.mutationId}`);

    if (tool.status === "running") {
        return {
            title: presentation.title,
            statusLabel: "执行中",
            tone: "running",
            color: TONE_COLORS.running,
            summary: tool.summary || presentation.runningLabel,
            details,
            terminal: false,
        };
    }

    if (tool.status === "pending") {
        if (tool.pendingCode === "waiting_approval") {
            return {
                title: presentation.title,
                statusLabel: "等待审批",
                tone: "waiting",
                color: TONE_COLORS.waiting,
                summary: tool.summary || "等待用户在画布中确认本次操作，处理后自动继续原调用",
                details,
                hint: "审批等待不是失败；处理后由服务端携带真实回执继续，不会重复执行",
                terminal: false,
            };
        }
        if (tool.pendingCode === "waiting_input") {
            return {
                title: presentation.title,
                statusLabel: "等待输入",
                tone: "waiting",
                color: TONE_COLORS.waiting,
                summary: tool.summary || "等待用户提交表单或选项，提交后自动继续原调用",
                details,
                hint: "等待输入不是失败；答案只会进入原调用恢复，不构成新的付费授权",
                terminal: false,
            };
        }
        if (tool.pendingCode === "waiting_media") {
            return {
                title: presentation.title,
                statusLabel: "等待媒体生成",
                tone: "waiting",
                color: TONE_COLORS.waiting,
                summary: tool.summary || "媒体任务已在后台执行，完成后自动续跑当前步骤",
                details,
                hint: "等待媒体完成不是失败；任务完成后服务端自动推进后续流程",
                terminal: false,
            };
        }
        if (tool.pendingCode === "interrupted") {
            return {
                title: presentation.title,
                statusLabel: "中断待核对",
                tone: "review",
                color: TONE_COLORS.review,
                summary: tool.summary || tool.reason || "租约丢失导致工具执行中断，结果待核对，不会自动重试",
                details,
                hint: "失租不等于失败或未执行；请按原业务键核对真实回执",
                terminal: false,
            };
        }
        return {
            title: presentation.title,
            statusLabel: "待核对",
            tone: "review",
            color: TONE_COLORS.review,
            summary: tool.summary || tool.reason || "工具结果尚未核对，不会自动重复执行或新建付费任务",
            details,
            ...(tool.protocolIssue ? { hint: "事件格式不符合终态契约，已进入待核对而不猜测执行结果" } : {}),
            terminal: false,
        };
    }

    if (tool.status === "deferred") {
        const code = tool.deferredCode || "";
        if (tool.reason) addDetail(tool.reason);
        if (tool.completedActions?.length) {
            addDetail(`已完成前置动作：${tool.completedActions.map((action) => `${action.name}(${action.callId})${action.summary ? `：${action.summary}` : ""}`).join("；")}`);
        }
        return {
            title: presentation.title,
            statusLabel: DEFERRED_LABELS[code] || "未执行",
            tone: "deferred",
            color: TONE_COLORS.deferred,
            summary: tool.summary || DEFERRED_SUMMARIES[code] || tool.reason || "工具调用未执行",
            details,
            ...(code === "approval_deferred" ? { hint: "审批暂停未执行，不进入失败与自动纠错计数" } : {}),
            ...(code === "superseded_by_node" ? { hint: "已由用户手动任务接管，Agent 不重复建单扣费" } : {}),
            terminal: true,
        };
    }

    if (tool.status === "failed") {
        const detailsWithErrors = [...details];
        if (tool.errorClassLabel) addDetailWith(detailsWithErrors, `错误分类：${tool.errorClassLabel}`);
        else if (tool.errorClass) addDetailWith(detailsWithErrors, `错误分类：${tool.errorClass}`);
        if (tool.correctionStatus === "exhausted") addDetailWith(detailsWithErrors, "自动纠正已耗尽");
        else if (tool.correctionStatus === "correcting") addDetailWith(detailsWithErrors, "正在自动纠正");
        else if (tool.correctionStatus === "recovered") addDetailWith(detailsWithErrors, "已自动纠正");
        if (tool.field) addDetailWith(detailsWithErrors, `字段 ${tool.field}`);
        if (tool.issue) addDetailWith(detailsWithErrors, `问题：${tool.issue}`);
        if (tool.expected) addDetailWith(detailsWithErrors, `期望：${tool.expected}`);
        if (tool.guidance) addDetailWith(detailsWithErrors, `建议：${tool.guidance}`);
        if (tool.code) addDetailWith(detailsWithErrors, `错误码 ${tool.code}`);
        if (tool.exampleArguments) addDetailWith(detailsWithErrors, `参数示例：${truncateJson(tool.exampleArguments)}`);
        const requiredHint = tool.requiredAction ? REQUIRED_ACTION_HINTS[tool.requiredAction] : undefined;
        return {
            title: presentation.title,
            statusLabel: tool.retryable === false ? "执行失败" : "执行失败（可重试）",
            tone: "error",
            color: TONE_COLORS.error,
            summary: tool.summary || tool.issue || tool.code || presentation.failureLabel,
            details: detailsWithErrors,
            ...(requiredHint ? { hint: requiredHint } : {}),
            terminal: true,
        };
    }

    // completed：以 outcome 与真实交付事实为准，不把草稿/已提交伪装成成片。
    const delivered = deliveryLabels(tool);
    const generationStatus = tool.delivery?.generation?.status.toLowerCase();
    const generationDone = generationStatus === "succeeded" || generationStatus === "success" || generationStatus === "completed";
    const generationFailed = generationStatus === "failed" || generationStatus === "error";
    const generationCancelled = generationStatus === "cancelled" || generationStatus === "stopped";
    const baseLabel = tool.outcome === "submitted"
        ? generationDone ? "已提交，生成完成" : generationFailed ? "已提交，生成失败" : generationCancelled ? "已提交，生成已取消"
            : generationStatus === "queued" || generationStatus === "pending" ? "已提交，排队中"
                : generationStatus === "running" || generationStatus === "loading" ? "已提交，生成中" : "已提交"
        : tool.outcome ? OUTCOME_LABELS[tool.outcome] || "待核对" : "待核对";
    const consumedSuffix = new Set(
        tool.outcome === "submitted"
            ? ["生成中", "排队中", "生成成功", "生成失败", "已取消生成"]
            : tool.outcome === "materialized" ? ["生成成功"] : [],
    );
    const statusLabel = [delivered.override || baseLabel, ...delivered.suffix.filter((item) => !consumedSuffix.has(item))].join("，");
    const completedDetails = [...details, ...delivered.details];
    if (tool.correctionStatus === "recovered") addDetailWith(completedDetails, "已自动纠正");
    const statusSummary = tool.summary
        || (tool.outcome === "draft_created" ? "草稿尚未提交生成任务"
            : tool.outcome === "submitted" ? "真实生成任务已提交，进度以原任务状态为准"
                : tool.outcome === "materialized" ? "按输出索引物化，画布回写与账单事实分别核对"
                    : tool.outcome === "answered" ? "仅表示选项或表单结果已受理，不代表付款或任务提交"
                        : "");
    const needsReview = Boolean(tool.delivery)
        && (
            (tool.delivery?.materialization !== undefined && tool.delivery.materialization.materialized < tool.delivery.materialization.expected)
            || tool.delivery?.writeback?.state === "failed"
            || tool.delivery?.writeback?.state === "pending"
            || tool.delivery?.billing?.state === "pending_review"
            || tool.delivery?.submission?.known === false
        );
    return {
        title: presentation.title,
        statusLabel,
        tone: needsReview ? "review" : "success",
        color: needsReview ? TONE_COLORS.review : TONE_COLORS.success,
        summary: statusSummary,
        details: completedDetails,
        ...(tool.outcome === "submitted" ? { hint: "仅表示任务提交成功；生成、物化、回写与结算以各自真实状态为准" } : {}),
        terminal: true,
    };
}

function addDetailWith(details: string[], value: string) {
    if (!details.includes(value)) details.push(value);
}

function truncateJson(value: Record<string, unknown>): string {
    try {
        const text = JSON.stringify(value);
        return text.length > 160 ? text.slice(0, 157) + "…" : text;
    } catch {
        return "（无法序列化）";
    }
}

type CanvasAgentToolGroup = {
    key: string;
    primary: CanvasAgentToolEvent;
    attempts: CanvasAgentToolEvent[];
    folded: boolean;
};

/**
 * 按明确的纠错 groupId 折叠多次尝试并保留全部明细；不再凭工具同名或连续失败猜测折叠。
 * 单次调用（无 groupId 或 groupId 等于 callId）保持独立卡片。
 */
export function foldCanvasAgentToolEvents(events: CanvasAgentToolEvent[]): CanvasAgentToolGroup[] {
    const groups: CanvasAgentToolGroup[] = [];
    for (const event of events) {
        const previous = groups.at(-1);
        // 只折叠紧邻的明确纠错组；等待项与审批回执各自保留可寻址的位置。
        if (previous && event.groupId && event.groupId !== event.id && event.groupId === previous.primary.groupId
            && previous.primary.id !== event.groupId && !event.approvalId && !previous.primary.approvalId
            && event.status !== "pending" && previous.primary.status !== "pending") {
            previous.attempts.push(event);
            previous.primary = event;
            previous.folded = true;
        } else {
            groups.push({ key: event.id, primary: event, attempts: [event], folded: false });
        }
    }
    return groups;
}
