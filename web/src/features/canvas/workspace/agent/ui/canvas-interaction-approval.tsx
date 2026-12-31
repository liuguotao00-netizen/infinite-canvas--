import { useEffect, useMemo, useRef, useState } from "react";
import { ArrowUpRight, ShieldCheck } from "lucide-react";

import { ApprovalCard } from "@/features/canvas/workspace/assistant-ui/elements/approval-card";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type {
    CanvasAgentActionDecision,
    CanvasAgentRequoteInput,
} from "@/features/canvas/types/canvas-agent-work";
import { CanvasApprovalPreviewList } from "./canvas-approval-preview-list";
import { CanvasApprovalQuoteEditor } from "./canvas-approval-quote-editor";
import { CanvasApprovalCountdown, CanvasApprovalFeeBadge, CanvasApprovalMediaSummary } from "./canvas-approval-summary";
import {
    canvasApprovalStageKey,
    parseCanvasApprovalCommand,
    resolveCanvasApprovalQuote,
    type CanvasApprovalCardModel,
} from "../core/canvas-approval-policy";
import {
    approvalBatchHints,
    resolveApprovalHeading,
    shortApprovalText,
    toApprovalError,
} from "../core/canvas-approval-presentation";
import { useStableCanvasSelectableNodes } from "../hooks/use-stable-canvas-selectable-nodes";

/** 审批/继续/核对卡片：支持单张与 `generate_media_batch` 批量媒体审批，仅消费纯规则展示模型与上层回调。 */
export function CanvasInteractionApproval({
    model,
    projectId,
    pending: busyProp,
    decisionUnknown,
    decisionUnknownReason,
    onDecide,
    onRequote,
    onRecheck,
    onResync,
    onAllowSessionAuto,
    onFocusNode,
}: {
    model: CanvasApprovalCardModel;
    projectId: string;
    pending: boolean;
    decisionUnknown?: boolean;
    decisionUnknownReason?: string;
    onDecide: (model: CanvasApprovalCardModel, decision: CanvasAgentActionDecision, reason?: string) => void | Promise<void>;
    onRequote: (input: CanvasAgentRequoteInput) => Promise<unknown>;
    onRecheck?: () => void | Promise<void>;
    onResync?: () => void | Promise<void>;
    onAllowSessionAuto?: () => Promise<void>;
    onFocusNode?: (nodeId: string) => void;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const nodes = useStableCanvasSelectableNodes(projectId);
    const command = parseCanvasApprovalCommand(model.card.intent.command);
    // 合并画布已有节点与本次批量审批新建节点的 id -> title，消灭连线预览中的裸节点 UUID。
    const nodeTitles = useMemo(() => {
        const map = new Map<string, string>();
        for (const node of nodes) {
            if (node.id && node.title) map.set(node.id, node.title);
        }
        for (const op of command?.operations || []) {
            if (!op || typeof op !== "object") continue;
            const node = (op as { node?: { id?: unknown; title?: unknown } }).node;
            if (typeof node?.id === "string" && typeof node?.title === "string" && node.id && node.title) {
                map.set(node.id, node.title);
            }
        }
        for (const item of model.previews) {
            if (item.nodeId && item.title && !item.title.includes(" → ") && !map.has(item.nodeId)) {
                map.set(item.nodeId, item.title);
            }
        }
        return map;
    }, [command?.operations, model.previews, nodes]);
    const nodeLabel = (value: string) => nodeTitles.get(value.trim())?.trim() || value;
    const displayTitle = (value: string) => (value.includes(" → ") ? value.split(" → ").map(nodeLabel).join(" → ") : nodeLabel(value));
    const isPending = model.kind === "pending";
    const isMedia = model.card.intent.stage === "media";
    const isBridge = model.card.intent.stage === "bridge" || model.card.intent.tool === "bridge_submit_job" || model.card.intent.tool === "bridge_cancel_job";
    const isDestructive = model.card.intent.tool === "delete_node" || model.card.intent.tool === "delete_connection" || model.card.intent.tool === "bridge_cancel_job";
    const canOfferSessionAuto = Boolean(onAllowSessionAuto) && !isMedia && !isBridge && !isDestructive;
    const quoteResult = isMedia ? resolveCanvasApprovalQuote(command, model.card.intent.tool) : { missing: false };
    const quote = model.quote || quoteResult.quote;
    const quoteMissing = isMedia && (model.quoteMissing || quoteResult.missing || !quote);
    const objectTitle = displayTitle(model.previews[0]?.title || shortApprovalText(command?.request?.Prompt) || "");
    const heading = resolveApprovalHeading(model, command, objectTitle, quote?.batch);
    const stageKey = isPending
        ? (model.identity ? canvasApprovalStageKey(model.identity) : `pending:${model.card.approval.approvalId}:${model.card.intent.version}:${model.card.intent.digest}`)
        : `${model.kind}:${model.card.approval.approvalId}`;
    const headingRef = useRef<HTMLHeadingElement>(null);
    const previousStageRef = useRef(stageKey);
    const [reason, setReason] = useState("");
    const [reasonOpen, setReasonOpen] = useState(false);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<Error | null>(null);

    useEffect(() => {
        if (previousStageRef.current === stageKey) return;
        const hadPrevious = Boolean(previousStageRef.current);
        previousStageRef.current = stageKey;
        setReason("");
        setReasonOpen(false);
        setError(null);
        setBusy(false);
        if (hadPrevious) headingRef.current?.focus();
    }, [stageKey]);

    const disabled = busy || busyProp || Boolean(decisionUnknown);
    const run = async (action: () => void | Promise<void>, allowWhenUnknown = false) => {
        if (busy || busyProp || (!allowWhenUnknown && decisionUnknown)) return;
        setBusy(true);
        setError(null);
        try {
            await action();
        } catch (cause) {
            setError(toApprovalError(cause, "审批操作失败"));
        } finally {
            setBusy(false);
        }
    };

    const batchHints = approvalBatchHints(quote?.batch);
    const hasIdentity = isPending && Boolean(model.identity);
    const showDecisionControls = (isPending ? hasIdentity : true) && !decisionUnknown;
    const primaryDisabled = disabled || !model.canApprove;
    const rejectDisabled = disabled || !model.canReject;
    const buttonBase = "inline-flex min-h-7.5 cursor-pointer items-center justify-center rounded-lg px-2.5 text-xs font-medium transition-opacity disabled:cursor-not-allowed disabled:opacity-45 [@media(pointer:coarse)]:min-h-10";
    const ghostStyle = { color: theme.node.muted };
    const secondaryStyle = { border: `1px solid color-mix(in srgb, ${theme.node.text} 16%, transparent)`, background: "transparent", color: theme.node.text };
    const primaryClass = heading.danger
        ? `${buttonBase} border border-red-600 bg-red-600 text-white hover:bg-red-700 dark:border-red-500 dark:bg-red-600 dark:hover:bg-red-500`
        : buttonBase;
    const primaryStyle = heading.danger
        ? undefined
        : { border: `1px solid ${theme.node.text}`, background: theme.node.text, color: theme.canvas.background };

    const headerRight = isPending ? (
        <div className="flex items-center gap-1.5">
            <CanvasApprovalCountdown expiresAt={model.card.approval.expiresAt} />
            {isMedia ? <CanvasApprovalFeeBadge quote={quote} quoteMissing={quoteMissing} /> : null}
        </div>
    ) : null;

    const actions = decisionUnknown ? (
        <div className="flex w-full flex-wrap items-center justify-between gap-2">
            <p role="status" className="min-w-0 flex-1 text-[12px] leading-4" style={{ color: theme.node.muted }}>
                {decisionUnknownReason || "提交结果待核对，请核对原审批状态后再决定"}
            </p>
            {onRecheck ? <button type="button" className={buttonBase} style={secondaryStyle} disabled={busy || busyProp} onClick={() => void run(onRecheck, true)}>重新核对</button> : null}
        </div>
    ) : hasIdentity || !isPending ? (
        isPending ? (
            <>
                <div className="flex items-center gap-1">
                    <button type="button" className={`${buttonBase} px-1.5 hover:opacity-100`} style={ghostStyle} disabled={rejectDisabled} aria-busy={busy || busyProp || undefined} onClick={() => void run(() => onDecide(model, "rejected", reason.trim() || "用户拒绝本次操作"))}>暂不执行</button>
                    {showDecisionControls && hasIdentity && model.canReject ? (
                        <button
                            type="button"
                            className="inline-flex h-7 cursor-pointer items-center rounded-md px-1.5 text-[11.5px] opacity-75 transition-opacity hover:opacity-100"
                            style={ghostStyle}
                            onClick={() => setReasonOpen((current) => !current)}
                        >
                            {reasonOpen ? "收起原因" : "附原因"}
                        </button>
                    ) : null}
                </div>
                <div className="flex flex-wrap items-center justify-end gap-1.5">
                    {canOfferSessionAuto ? (
                        <button
                            type="button"
                            className={buttonBase}
                            style={secondaryStyle}
                            disabled={primaryDisabled}
                            aria-busy={busy || busyProp || undefined}
                            onClick={() => void run(async () => {
                                await onDecide(model, "approved");
                                try {
                                    await onAllowSessionAuto?.();
                                } catch (cause) {
                                    throw toApprovalError(cause, "当前操作已批准，但开启本会话自动允许失败，请在权限菜单重试");
                                }
                            })}
                        >
                            本会话自动允许
                        </button>
                    ) : null}
                    <button type="button" className={primaryClass} style={primaryStyle} disabled={primaryDisabled} aria-busy={busy || busyProp || undefined} onClick={() => void run(() => onDecide(model, "approved"))}>{heading.primary}</button>
                </div>
            </>
        ) : (
            <button type="button" className={`${buttonBase} ms-auto`} style={primaryStyle} disabled={disabled} onClick={() => void run(() => onDecide(model, model.kind === "resumable" ? "approved" : "observe"))}>
                {heading.primary}
            </button>
        )
    ) : (
        <div className="flex w-full flex-wrap items-center justify-between gap-2">
            <p role="status" className="text-[12px]" style={{ color: theme.node.muted }}>审批已失效或过期，正在核对最新状态</p>
            {onResync ? <button type="button" className={buttonBase} style={secondaryStyle} disabled={busy} onClick={() => void run(onResync)}>重新同步</button> : null}
        </div>
    );

    const showDefaultPreviewList = isPending && (!isMedia || model.card.intent.tool === "generate_media_batch") && model.previews.length > 0;
    const singleMediaTargetNodeId = isPending && isMedia && model.card.intent.tool !== "generate_media_batch"
        ? (command?.request?.NodeID?.trim() || model.previews.find((item) => item.nodeId)?.nodeId || "")
        : "";
    const singleMediaTargetLabel = singleMediaTargetNodeId ? displayTitle(singleMediaTargetNodeId) : "";

    return (
        <ApprovalCard
            data-approval-id={model.card.approval.approvalId}
            data-approval-kind={model.kind}
            data-approval-stage={stageKey}
            className="border-0 bg-transparent p-0.5 shadow-none dark:bg-transparent"
            dividerColor={theme.node.stroke}
            icon={
                <span
                    className="grid size-[22px] place-items-center rounded-[7px]"
                    style={{ background: `color-mix(in srgb, ${theme.node.text} 6%, transparent)`, color: theme.node.muted }}
                >
                    <ShieldCheck className="size-3.5" aria-hidden="true" />
                </span>
            }
            title={heading.title}
            titleRef={headingRef}
            description={heading.note}
            badge={headerRight}
            actions={actions}
            footer={error ? <p role="alert" className="break-words text-[12px] leading-4 text-red-500">{error.message}</p> : null}
        >
            {isPending && isMedia ? (
                <CanvasApprovalMediaSummary quote={quote} quoteMissing={quoteMissing} batchHints={batchHints} />
            ) : null}

            {singleMediaTargetNodeId && onFocusNode ? (
                <div
                    className="flex items-center justify-between gap-2 rounded-lg border px-2 py-1 text-[11.5px]"
                    style={{
                        borderColor: theme.node.stroke,
                        background: `color-mix(in srgb, ${theme.node.text} 2.5%, transparent)`,
                    }}
                >
                    <span className="min-w-0 truncate" style={{ color: theme.node.muted }}>
                        目标节点：<span style={{ color: theme.node.text }}>{singleMediaTargetLabel}</span>
                    </span>
                    <button
                        type="button"
                        aria-label="定位目标节点"
                        onClick={() => onFocusNode(singleMediaTargetNodeId)}
                        className="inline-flex shrink-0 cursor-pointer items-center gap-0.5 rounded px-1.5 py-0.5 text-[11px] font-medium opacity-75 transition-opacity hover:opacity-100"
                        style={{ color: theme.node.text }}
                    >
                        <span>定位</span>
                        <ArrowUpRight className="size-3" aria-hidden="true" />
                    </button>
                </div>
            ) : null}

            {isPending && !model.canApprove && model.canReject && model.approveBlockedReason ? (
                <p role="status" className="text-[12px] leading-4" style={{ color: theme.node.muted }}>{model.approveBlockedReason}</p>
            ) : null}

            {showDefaultPreviewList ? (
                <CanvasApprovalPreviewList isMedia={isMedia} previews={model.previews} displayTitle={displayTitle} quote={quote} onFocusNode={onFocusNode} />
            ) : null}

            {isPending && isMedia && showDecisionControls && hasIdentity ? (
                <CanvasApprovalQuoteEditor key={stageKey} card={model.card} projectId={projectId} onRequote={onRequote} disabled={disabled} />
            ) : null}

            {isPending && reasonOpen && showDecisionControls && hasIdentity && model.canReject ? (
                <input
                    aria-label="拒绝原因"
                    placeholder="告诉 Agent 为什么暂不执行（可选）"
                    className="block h-8 w-full rounded-lg border bg-transparent px-2.5 text-xs outline-none focus-visible:ring-1"
                    style={{ borderColor: theme.node.stroke, color: theme.node.text }}
                    value={reason}
                    disabled={disabled}
                    onChange={(event) => setReason(event.target.value)}
                />
            ) : null}
        </ApprovalCard>
    );
}
