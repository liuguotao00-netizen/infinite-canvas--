import { useEffect, useMemo, useRef, useState } from "react";
import { ChevronDown, ShieldCheck, SlidersHorizontal } from "lucide-react";

import { ApprovalCard } from "@/features/canvas/workspace/assistant-ui/elements/approval-card";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { formatCredits } from "@/shared/lib/credit-ledger";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { useCanvasStore } from "@/features/canvas";
import type {
    CanvasAgentActionCard as ActionCard,
    CanvasAgentActionDecision,
    CanvasAgentRequoteInput,
} from "@/features/canvas/types/canvas-agent-work";
import {
    canvasApprovalStageKey,
    parseCanvasApprovalCommand,
    resolveCanvasApprovalQuote,
    type CanvasApprovalCardModel,
    type CanvasApprovalCommand,
} from "./canvas-approval-policy";

const MEDIA_TOOLS = new Set(["generate_image", "edit_image", "generate_audio", "generate_video"]);
const MEDIA_VERBS: Record<string, string> = {
    generate_image: "生成图片",
    edit_image: "编辑图片",
    generate_audio: "生成音频",
    generate_video: "生成视频",
};
const DRAFT_VERBS: Record<string, string> = {
    generate_image: "创建图片草稿",
    edit_image: "创建图片草稿",
    generate_audio: "创建音频草稿",
    generate_video: "创建视频草稿",
};
const CANVAS_VERBS: Record<string, string> = {
    create_text_node: "创建文本节点",
    create_primary_script_node: "创建脚本节点",
    update_text_node: "修改文本节点",
    update_node: "修改节点",
    delete_node: "删除节点",
    create_connection: "创建连线",
    delete_connection: "删除连线",
    create_group: "创建分组",
    arrange_nodes: "整理画布",
    apply_canvas_batch: "修改画布",
};

function toError(value: unknown, fallback: string) {
    return value instanceof Error ? value : new Error(fallback);
}

function shortText(value: string | undefined, max = 26) {
    const first = (value || "").trim().split(/\r?\n/)[0]?.trim() || "";
    return first.length > max ? `${first.slice(0, max - 1)}…` : first;
}

function formatExpiresAt(value: string) {
    const time = new Date(value);
    return Number.isNaN(time.getTime()) ? "未知" : time.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hour12: false });
}

function readableValue(value: unknown) {
    if (typeof value === "boolean") return value ? "是" : "否";
    if (typeof value === "string" || typeof value === "number") return String(value);
    return "";
}

/** 付费阶段常显规格：只列已知关键参数，不输出原始 JSON 或内部 ID。 */
function quoteSpecs(command: CanvasApprovalCommand | undefined) {
    const options = command?.request?.Options || {};
    const labels: Array<[string, (value: unknown) => string]> = [
        ["size", (value) => `尺寸 ${readableValue(value)}`],
        ["vquality", (value) => `清晰度 ${readableValue(value)}`],
        ["quality", (value) => `质量 ${readableValue(value)}`],
        ["seconds", (value) => `时长 ${readableValue(value)} 秒`],
        ["count", (value) => `数量 ${readableValue(value)}`],
        ["generateAudio", (value) => `生成音频 ${readableValue(value)}`],
        ["voice", (value) => `音色 ${readableValue(value)}`],
        ["audioFormat", (value) => `格式 ${readableValue(value)}`],
        ["audioSpeed", (value) => `语速 ${readableValue(value)}`],
    ];
    return labels.flatMap(([key, format]) => {
        const value = options[key];
        const text = value !== undefined && value !== null && value !== "" ? format(value) : "";
        return text ? [text] : [];
    });
}

function pendingHeading(model: CanvasApprovalCardModel, command: CanvasApprovalCommand | undefined, objectTitle: string) {
    const tool = model.card.intent.tool;
    const isMedia = model.card.intent.stage === "media";
    if (isMedia) {
        const verb = MEDIA_VERBS[tool] || "生成内容";
        return { title: objectTitle ? `${verb} · ${objectTitle}` : verb, note: "确认后立即提交生成，并按费用上限占用积分", primary: "确认并付费", danger: false, draft: false };
    }
    if (MEDIA_TOOLS.has(tool)) {
        const verb = DRAFT_VERBS[tool] || "创建草稿";
        return { title: objectTitle ? `${verb} · ${objectTitle}` : verb, note: "仅创建节点，暂不提交生成", primary: "创建草稿", danger: false, draft: true };
    }
    if (tool === "delete_node" || tool === "delete_connection") {
        const verb = tool === "delete_node" ? "删除节点" : "删除连线";
        return { title: objectTitle ? `${verb} · ${objectTitle}` : verb, note: tool === "delete_node" ? "将删除该节点及关联连线，不能撤销到操作前以外的状态" : "将删除这条连线", primary: "确认删除", danger: true, draft: false };
    }
    const verb = CANVAS_VERBS[tool] || "修改画布";
    const count = command?.operations?.length || model.previews.length;
    const note = count > 1 ? `共 ${count} 项画布修改` : undefined;
    return { title: objectTitle ? `${verb} · ${objectTitle}` : verb, note, primary: "同意执行", danger: false, draft: false };
}

function QuoteEditor({ card, projectId, onRequote, disabled }: { card: ActionCard; projectId: string; onRequote: (input: CanvasAgentRequoteInput) => Promise<unknown>; disabled?: boolean }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const command = parseCanvasApprovalCommand(card.intent.command);
    const request = command?.request;
    const frozenArgs = command?.args || {};
    const proposalArgs = command?.proposal?.args || frozenArgs;
    const tool = card.intent.tool;
    const isVideo = tool === "generate_video";
    const isAudio = tool === "generate_audio";
    const nodes = useCanvasStore((state) => state.projects.find((project) => project.id === projectId)?.nodes) || [];
    const [pending, setPending] = useState(false);
    const [error, setError] = useState<Error | null>(null);
    const initialSources = Array.isArray(proposalArgs.sourceNodeIds) ? proposalArgs.sourceNodeIds.map(String) : [];
    const [prompt, setPrompt] = useState(String(request?.Prompt || proposalArgs.prompt || ""));
    const [model, setModel] = useState(String(request?.Selection?.modelKey || proposalArgs.modelKey || ""));
    const [channel, setChannel] = useState(String(request?.Selection?.channelId || proposalArgs.channelId || ""));
    const [logicalModel, setLogicalModel] = useState(String(request?.Selection?.logicalModelId || proposalArgs.logicalModelId || ""));
    const [size, setSize] = useState(String(request?.Options?.size || proposalArgs.size || ""));
    const [quality, setQuality] = useState(String(request?.Options?.quality || proposalArgs.quality || ""));
    const [vquality, setVquality] = useState(String(request?.Options?.vquality || proposalArgs.vquality || ""));
    const [seconds, setSeconds] = useState(String(request?.Options?.seconds || proposalArgs.seconds || ""));
    const [generateAudio, setGenerateAudio] = useState(Boolean(request?.Options?.generateAudio ?? proposalArgs.generateAudio ?? false));
    const [count, setCount] = useState(String(request?.Options?.count || proposalArgs.count || ""));
    const [voice, setVoice] = useState(String(request?.Options?.voice || proposalArgs.voice || ""));
    const [instructions, setInstructions] = useState(String(request?.Options?.instructions || proposalArgs.instructions || ""));
    const [audioFormat, setAudioFormat] = useState(String(request?.Options?.audioFormat || proposalArgs.audioFormat || ""));
    const [audioSpeed, setAudioSpeed] = useState(String(request?.Options?.audioSpeed || proposalArgs.audioSpeed || ""));
    const [sources, setSources] = useState<string[]>(initialSources);

    const requote = async () => {
        if (pending || disabled) return;
        setPending(true);
        setError(null);
        try {
            const args: Record<string, unknown> = { ...proposalArgs, prompt, sourceNodeIds: sources };
            if (request?.NodeID) args.nodeId = request.NodeID;
            if (size) args.size = size;
            if (isVideo) {
                if (vquality) args.vquality = vquality;
                if (seconds) args.seconds = Number(seconds);
                args.generateAudio = generateAudio;
            } else if (isAudio) {
                if (voice) args.voice = voice;
                if (instructions) args.instructions = instructions;
                if (audioFormat) args.audioFormat = audioFormat;
                if (audioSpeed) args.audioSpeed = audioSpeed;
            } else {
                if (quality) args.quality = quality;
                if (count) args.count = Number(count);
            }
            await onRequote({
                approvalId: card.approval.approvalId,
                version: card.intent.version,
                digest: card.intent.digest,
                args,
                selection: { logicalModelId: logicalModel || undefined, channelId: channel || undefined, modelKey: model || undefined },
            });
        } catch (cause) {
            setError(toError(cause, "重新报价失败"));
        } finally {
            setPending(false);
        }
    };
    const referenceNodes = nodes.filter((node) => ["image", "video", "audio", "panorama"].includes(String(node.type || "")));
    const inputClass = "mt-1 block h-8 w-full rounded-md border bg-transparent px-2 text-xs outline-none focus-visible:ring-1";
    const inputStyle = { borderColor: theme.node.stroke };

    return (
        <div className="grid gap-2 rounded-xl border p-2.5 text-xs @[420px]:grid-cols-2" style={{ borderColor: theme.node.stroke, background: `color-mix(in srgb, ${theme.node.text} 3%, transparent)` }}>
            <label className="block opacity-75 @[420px]:col-span-2">提示词<textarea className={`${inputClass} min-h-16 py-1.5`} style={inputStyle} value={prompt} onChange={(event) => setPrompt(event.target.value)} /></label>
            <label className="block opacity-75">逻辑模型<input className={inputClass} style={inputStyle} value={logicalModel} onChange={(event) => setLogicalModel(event.target.value)} /></label>
            <label className="block opacity-75">渠道<input className={inputClass} style={inputStyle} value={channel} onChange={(event) => setChannel(event.target.value)} /></label>
            <label className="block opacity-75">模型 key<input className={inputClass} style={inputStyle} value={model} onChange={(event) => setModel(event.target.value)} /></label>
            <label className="block opacity-75">{isVideo ? "画幅 / 尺寸" : "尺寸"}<input className={inputClass} style={inputStyle} value={size} onChange={(event) => setSize(event.target.value)} /></label>
            {isVideo ? <>
                <label className="block opacity-75">清晰度<input className={inputClass} style={inputStyle} value={vquality} onChange={(event) => setVquality(event.target.value)} /></label>
                <label className="block opacity-75">时长（秒）<input type="number" min={1} className={inputClass} style={inputStyle} value={seconds} onChange={(event) => setSeconds(event.target.value)} /></label>
                <label className="inline-flex items-center gap-1.5 opacity-75"><input type="checkbox" checked={generateAudio} onChange={(event) => setGenerateAudio(event.target.checked)} />生成音频</label>
            </> : isAudio ? <>
                <label className="block opacity-75">音色<input className={inputClass} style={inputStyle} value={voice} onChange={(event) => setVoice(event.target.value)} /></label>
                <label className="block opacity-75">演绎说明<input className={inputClass} style={inputStyle} value={instructions} onChange={(event) => setInstructions(event.target.value)} /></label>
                <label className="block opacity-75">音频格式<input className={inputClass} style={inputStyle} value={audioFormat} onChange={(event) => setAudioFormat(event.target.value)} /></label>
                <label className="block opacity-75">语速<input className={inputClass} style={inputStyle} value={audioSpeed} onChange={(event) => setAudioSpeed(event.target.value)} /></label>
            </> : <>
                <label className="block opacity-75">质量<input className={inputClass} style={inputStyle} value={quality} onChange={(event) => setQuality(event.target.value)} /></label>
                <label className="block opacity-75">数量<input className={inputClass} style={inputStyle} value={count} onChange={(event) => setCount(event.target.value)} /></label>
            </>}
            <fieldset className="mt-1 @[420px]:col-span-2">
                <legend className="opacity-75">参考素材</legend>
                <div className="mt-1 flex flex-wrap gap-x-3 gap-y-1">
                    {referenceNodes.length ? referenceNodes.map((node) => (
                        <label key={node.id} className="inline-flex items-center gap-1.5">
                            <input type="checkbox" checked={sources.includes(node.id)} onChange={() => setSources((current) => current.includes(node.id) ? current.filter((id) => id !== node.id) : [...current, node.id])} />
                            <span className="max-w-28 truncate">{node.title || "未命名节点"}</span>
                        </label>
                    )) : <span className="opacity-60">当前画布没有可用素材节点</span>}
                </div>
            </fieldset>
            <div className="flex @[420px]:col-span-2">
                <button
                    type="button"
                    className="inline-flex min-h-8 items-center justify-center rounded-lg border px-3 text-xs font-medium disabled:opacity-50"
                    style={{ borderColor: theme.node.stroke, color: theme.node.text }}
                    disabled={pending || disabled || !prompt.trim()}
                    onClick={() => void requote()}
                >
                    {pending ? "重新报价中…" : "更新报价并重新确认"}
                </button>
            </div>
            {error ? <p role="alert" className="text-red-500 @[420px]:col-span-2">{error.message}</p> : null}
        </div>
    );
}

/** 审批/继续/核对/撤销卡片：只消费纯规则给出的展示模型与上层回调，不直接请求接口或判断授权。 */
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
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const nodes = useCanvasStore((state) => state.projects.find((project) => project.id === projectId)?.nodes) || [];
    const nodeTitles = useMemo(() => new Map(nodes.map((node) => [node.id, node.title || ""])), [nodes]);
    const nodeLabel = (value: string) => nodeTitles.get(value.trim())?.trim() || value;
    const displayTitle = (value: string) => value.includes(" → ") ? value.split(" → ").map(nodeLabel).join(" → ") : nodeLabel(value);
    const command = parseCanvasApprovalCommand(model.card.intent.command);
    const previews = model.previews;
    const isPending = model.kind === "pending";
    const isMedia = model.card.intent.stage === "media";
    const isDestructive = model.card.intent.tool === "delete_node" || model.card.intent.tool === "delete_connection";
    // 高危删除与付费媒体生成不提供一键“本会话自动允许”，避免未设预算或不可逆操作绕过审批。
    const canOfferSessionAuto = Boolean(onAllowSessionAuto) && !isMedia && !isDestructive;
    const quoteResult = isMedia ? resolveCanvasApprovalQuote(command) : { missing: false };
    const quote = model.quote || quoteResult.quote;
    const quoteMissing = isMedia && (model.quoteMissing || quoteResult.missing || !quote);
    const objectTitle = displayTitle(previews[0]?.title || shortText(command?.request?.Prompt) || "");
    const heading = isPending ? pendingHeading(model, command, objectTitle) : undefined;
    const stageKey = isPending
        ? (model.identity ? canvasApprovalStageKey(model.identity) : `pending:${model.card.approval.approvalId}:${model.card.intent.version}:${model.card.intent.digest}`)
        : `${model.kind}:${model.card.approval.approvalId}`;
    const headingRef = useRef<HTMLHeadingElement>(null);
    const previousStageRef = useRef(stageKey);
    const [reason, setReason] = useState("");
    const [activeDrawer, setActiveDrawer] = useState<"none" | "details" | "requote" | "reason">("none");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<Error | null>(null);

    useEffect(() => {
        if (previousStageRef.current === stageKey) return;
        const hadPrevious = Boolean(previousStageRef.current);
        previousStageRef.current = stageKey;
        setReason("");
        setActiveDrawer("none");
        setError(null);
        setBusy(false);
        if (hadPrevious) headingRef.current?.focus();
    }, [stageKey]);

    const toggleDrawer = (drawer: "details" | "requote" | "reason") => {
        setActiveDrawer((current) => (current === drawer ? "none" : drawer));
    };

    const disabled = busy || busyProp || Boolean(decisionUnknown);
    const run = async (action: () => void | Promise<void>, allowWhenUnknown = false) => {
        if (busy || busyProp || (!allowWhenUnknown && decisionUnknown)) return;
        setBusy(true);
        setError(null);
        try {
            await action();
        } catch (cause) {
            setError(toError(cause, "审批操作失败"));
        } finally {
            setBusy(false);
        }
    };

    const title = isPending ? heading!.title : model.kind === "resumable" ? "已批准，等待继续执行"
        : model.kind === "recoverable" ? (isMedia ? "原任务交付待核对" : "画布操作结果待核对")
            : "已完成的画布操作";
    const note = isPending ? heading!.note : model.kind === "resumable" ? "继续原授权，不会新建第二次授权。"
        : model.kind === "recoverable" ? "核对不会新建付费任务，也不会重复提交。"
            : "撤销只逆转该次画布操作，不撤销任务或账单。";
    const specs = isMedia ? quoteSpecs(command) : [];
    const versionLine = `参数版本 ${model.card.intent.version} · 画布版本 ${model.card.intent.revision}`;
    const expiresAt = formatExpiresAt(model.card.approval.expiresAt);
    const hasIdentity = isPending && Boolean(model.identity);
    const canSubmitDecision = isPending ? hasIdentity : true;
    const showDecisionControls = canSubmitDecision && !decisionUnknown;
    const primaryDisabled = disabled || !model.canApprove;
    const rejectDisabled = disabled || !model.canReject;
    const buttonBase = "inline-flex min-h-8 items-center justify-center rounded-lg px-2.5 text-xs font-medium transition-opacity disabled:cursor-not-allowed disabled:opacity-45 [@media(pointer:coarse)]:min-h-10";
    const ghostStyle = { color: theme.node.muted };
    const secondaryStyle = { border: `1px solid color-mix(in srgb, ${theme.node.text} 16%, transparent)`, background: "transparent", color: theme.node.text };
    const primaryClass = heading?.danger
        ? `${buttonBase} border border-red-600 bg-red-600 text-white hover:bg-red-700 dark:border-red-500 dark:bg-red-600 dark:hover:bg-red-500`
        : buttonBase;
    const primaryStyle = heading?.danger
        ? undefined
        : { border: `1px solid ${theme.node.text}`, background: theme.node.text, color: theme.canvas.background };

    const feeBadge = isPending && isMedia ? (
        quote && !quoteMissing ? (
            <span
                className="inline-flex items-center rounded-full px-2 py-0.5 text-[11px] font-semibold"
                style={{ background: `color-mix(in srgb, ${theme.node.text} 8%, transparent)`, color: theme.node.text }}
            >
                费用上限：本次最多 {formatCredits(quote.chargeLimitMicrocredits ?? quote.amountMicrocredits)} 积分
                {quote.authorizedHoldLimitMicrocredits !== undefined && quote.authorizedHoldLimitMicrocredits > (quote.chargeLimitMicrocredits ?? quote.amountMicrocredits)
                    ? ` · 冻结上限 ${formatCredits(quote.authorizedHoldLimitMicrocredits)} 积分`
                    : ""}
            </span>
        ) : (
            <span className="inline-flex items-center rounded-full bg-red-500/10 px-2 py-0.5 text-[11px] font-medium text-red-500">
                费用上限：暂无法确认
            </span>
        )
    ) : null;

    const actions = decisionUnknown ? (
        <div className="flex w-full flex-wrap items-center justify-between gap-2">
            <p role="status" className="min-w-0 flex-1 text-[12px] leading-4" style={{ color: theme.node.muted }}>{decisionUnknownReason || "提交结果待核对，请核对原审批状态后再决定"}</p>
            {onRecheck ? (
                <button type="button" className={buttonBase} style={secondaryStyle} disabled={busy || busyProp} onClick={() => void run(onRecheck, true)}>重新核对</button>
            ) : null}
        </div>
    ) : hasIdentity || !isPending ? (
        isPending ? (
            <>
                <button type="button" className={`${buttonBase} px-1.5 hover:opacity-100`} style={ghostStyle} disabled={rejectDisabled} aria-busy={busy || busyProp || undefined} onClick={() => void run(() => onDecide(model, "rejected", reason.trim() || "用户拒绝本次操作"))}>暂不执行</button>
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
                                    throw toError(cause, "当前操作已批准，但开启本会话自动允许失败，请在权限菜单重试");
                                }
                            })}
                        >
                            本会话自动允许
                        </button>
                    ) : null}
                    <button type="button" className={primaryClass} style={primaryStyle} disabled={primaryDisabled} aria-busy={busy || busyProp || undefined} onClick={() => void run(() => onDecide(model, "approved"))}>{heading!.primary}</button>
                </div>
            </>
        ) : model.kind === "resumable" ? (
            <button type="button" className={`${buttonBase} ms-auto`} style={primaryStyle} disabled={disabled} onClick={() => void run(() => onDecide(model, "approved"))}>继续已批准操作</button>
        ) : model.kind === "recoverable" ? (
            <button type="button" className={`${buttonBase} ms-auto`} style={primaryStyle} disabled={disabled} onClick={() => void run(() => onDecide(model, "observe"))}>核对原操作</button>
        ) : (
            <button type="button" className={`${buttonBase} ms-auto`} style={secondaryStyle} disabled={disabled} onClick={() => void run(() => onDecide(model, "undo"))}>撤销最近画布操作</button>
        )
    ) : (
        <div className="flex w-full flex-wrap items-center justify-between gap-2">
            <p role="status" className="text-[12px]" style={{ color: theme.node.muted }}>审批已失效或过期，正在核对最新状态</p>
            {onResync ? <button type="button" className={buttonBase} style={secondaryStyle} disabled={busy} onClick={() => void run(onResync)}>重新同步</button> : null}
        </div>
    );

    return (
        <ApprovalCard
            data-approval-id={model.card.approval.approvalId}
            data-approval-kind={model.kind}
            data-approval-stage={stageKey}
            className="border-0 bg-transparent p-0.5 shadow-none dark:bg-transparent"
            icon={<ShieldCheck className="size-4" style={{ color: theme.node.muted }} aria-hidden="true" />}
            title={title}
            titleRef={headingRef}
            description={note}
            badge={feeBadge}
            actions={actions}
            footer={error ? <p role="alert" className="break-words text-[12px] leading-4 text-red-500">{error.message}</p> : null}
        >
            {isPending && isMedia ? (
                <div className="space-y-1 rounded-xl px-2.5 py-2" style={{ background: `color-mix(in srgb, ${theme.node.text} 4%, transparent)` }}>
                    {quote && !quoteMissing ? (
                        <div className="flex flex-wrap items-center gap-x-2.5 gap-y-0.5 text-[11.5px] leading-4" style={{ color: theme.node.muted }}>
                            <span>模型：{quote.model}</span>
                            {quote.priceVersion !== undefined ? <span>· 价格版本 v{quote.priceVersion}</span> : null}
                            {quote.pricePolicy ? <span>· 计价来源 {quote.pricePolicy === "unified" ? "统一价" : "渠道价"}</span> : null}
                            {quote.billingMode ? <span>· 计费方式 {quote.billingMode}</span> : null}
                            {specs.length ? <span>· {specs.join(" · ")}</span> : null}
                            <span>· 有效期至 {expiresAt}</span>
                        </div>
                    ) : (
                        <div className="space-y-0.5" role="status">
                            <p className="text-[12px] text-red-500">报价信息不完整，无法确认付费，请重新报价或暂不执行。</p>
                            <div className="text-[11px]" style={{ color: theme.node.muted }}>模型：{quote?.model || "未知"} · 有效期至 {expiresAt}</div>
                        </div>
                    )}
                </div>
            ) : null}

            {isPending && !isMedia && model.previews.length > 0 ? (
                <p className="break-words text-[12px] leading-4" style={{ color: theme.node.muted }}>
                    {model.previews.length === 1
                        ? `${model.previews[0]!.label}：${displayTitle(model.previews[0]!.title)}${model.previews[0]!.detail ? `（${model.previews[0]!.detail}）` : ""}`
                        : `涉及 ${model.previews.length} 项操作，点击下方「详情」查看`}
                </p>
            ) : null}

            {isPending && !model.canApprove && model.canReject && model.approveBlockedReason ? (
                <p role="status" className="text-[12px] leading-4" style={{ color: theme.node.muted }}>{model.approveBlockedReason}</p>
            ) : null}

            {isPending ? (
                <div className="space-y-2">
                    <div className="flex flex-wrap items-center gap-3 text-[11.5px]" style={{ color: theme.node.muted }}>
                        <button type="button" className="inline-flex items-center gap-1 transition-colors hover:text-foreground" onClick={() => toggleDrawer("details")}>
                            <span>{activeDrawer === "details" ? "收起详情" : "查看详情"}</span>
                            <ChevronDown className={`size-3 transition-transform ${activeDrawer === "details" ? "rotate-180" : ""}`} aria-hidden="true" />
                        </button>
                        {isMedia && showDecisionControls && hasIdentity ? (
                            <button type="button" className="inline-flex items-center gap-1 transition-colors hover:text-foreground" onClick={() => toggleDrawer("requote")}>
                                <SlidersHorizontal className="size-3" aria-hidden="true" />
                                <span>{activeDrawer === "requote" ? "收起调参" : "调参重算"}</span>
                            </button>
                        ) : null}
                        {showDecisionControls && hasIdentity && model.canReject ? (
                            <button type="button" className="inline-flex items-center gap-1 transition-colors hover:text-foreground" onClick={() => toggleDrawer("reason")}>
                                <span>{activeDrawer === "reason" ? "收起原因" : "拒绝原因"}</span>
                            </button>
                        ) : null}
                    </div>

                    {activeDrawer === "details" ? (
                        <div className="max-h-40 space-y-2 overflow-y-auto rounded-xl border p-2.5 text-xs" style={{ borderColor: theme.node.stroke, background: `color-mix(in srgb, ${theme.node.text} 3%, transparent)` }}>
                            {isMedia && command?.request?.Prompt ? (
                                <div>
                                    <div className="text-[11px]" style={{ color: theme.node.muted }}>提示词</div>
                                    <div className="mt-0.5 whitespace-pre-wrap break-words text-[12px] leading-4">{command.request.Prompt}</div>
                                </div>
                            ) : null}
                            {previews.length ? (
                                <div className="space-y-1">
                                    <div className="text-[11px]" style={{ color: theme.node.muted }}>{isMedia ? "生成预览" : "涉及操作"}</div>
                                    {previews.map((item, index) => (
                                        <div key={`${item.label}-${item.title}-${index}`} className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5 text-[12px]">
                                            <span className="shrink-0 font-medium">{item.label}</span>
                                            <span className="min-w-0 break-words">{displayTitle(item.title)}</span>
                                            {item.detail ? <span className="text-[11.5px]" style={{ color: theme.node.muted }}>{item.detail}</span> : null}
                                        </div>
                                    ))}
                                </div>
                            ) : null}
                            <div className="text-[11px] opacity-65" style={{ color: theme.node.muted }}>{versionLine}</div>
                        </div>
                    ) : null}

                    {activeDrawer === "requote" && isMedia && showDecisionControls && hasIdentity ? (
                        <QuoteEditor key={stageKey} card={model.card} projectId={projectId} onRequote={onRequote} disabled={disabled} />
                    ) : null}

                    {activeDrawer === "reason" && showDecisionControls && hasIdentity && model.canReject ? (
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
                </div>
            ) : null}
        </ApprovalCard>
    );
}
