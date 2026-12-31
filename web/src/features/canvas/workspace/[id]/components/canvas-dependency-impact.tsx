import { useEffect, useMemo, useRef, useState } from "react";
import { ArrowUpRight, Check, Info } from "lucide-react";

import {
    CANVAS_DOCK_HOVER_CLASS,
    CANVAS_GLASS_FROSTED_CLASS,
    canvasThemes,
} from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { generationRunAdmission } from "../../../generation/domain/batch";
import { analyzeProjectDependencyImpact, nodeDependencyUpstreamIds, orderDependencyRecompute } from "../../../generation/domain/node-dependencies";
import type { GenerationRunReceipt } from "../../../generation/application/retry";
import { setCanvasAgentHoverHighlight } from "../../shared/canvas-agent-hover-highlight";
import { useCanvasOverlayLayer } from "../../components/canvas-overlay-layer";
import type { CanvasPageModel } from "../canvas-page-model";

const IMPACT_LABEL: Record<string, string> = {
    current: "当前有效",
    "input-changed": "输入已更新",
    "potentially-affected": "可能受影响",
    blocked: "缺少快照",
    cyclic: "循环依赖",
};

function recomputeAdmission(node: CanvasNodeData | undefined) {
    const admission = generationRunAdmission(node, "recompute");
    return admission.allowed ? "" : admission.reason || "当前节点不可重算";
}

function hasUsableResult(node: CanvasNodeData | undefined) {
    if (!node || node.metadata?.status !== "success") return false;
    if (node.type === CanvasNodeType.Text) return Boolean(node.metadata?.content?.trim() || node.metadata?.richText || node.metadata?.prompt?.trim());
    return Boolean(node.metadata?.content?.trim() || node.metadata?.storageKey?.trim());
}

/** 只有媒体/文本节点才需要等待“可用结果”，配置/分组/导演等结构节点不作为阻断上游。 */
function isResultSourceNode(node: CanvasNodeData | undefined) {
    if (!node) return false;
    return node.type === CanvasNodeType.Image || node.type === CanvasNodeType.Panorama || node.type === CanvasNodeType.Video || node.type === CanvasNodeType.Audio || node.type === CanvasNodeType.Text;
}

function usableResultIdentity(node: CanvasNodeData | undefined) {
    if (!hasUsableResult(node)) return undefined;
    return { taskId: node?.metadata?.taskId || "", media: `${node?.metadata?.content || ""}|${node?.metadata?.storageKey || ""}` };
}

/** 重算提交后必须产生新的可用结果（新任务或新媒体）才允许推进下游，避免只凭提交回执虚报下游提交。 */
function hasNewUsableResult(before: CanvasNodeData | undefined, after: CanvasNodeData | undefined) {
    const next = usableResultIdentity(after);
    if (!next) return false;
    const previous = usableResultIdentity(before);
    if (!previous) return true;
    return next.taskId !== previous.taskId || next.media !== previous.media;
}

/** 画布右上角「输入影响」克制微条与轻浮层：只读分析不建单，支持边定位画布核对边勾选按上游顺序受控重算。 */
export function CanvasDependencyImpact({
    view,
    embedded = false,
}: {
    view: CanvasPageModel;
    /** 嵌入画布右上角统一状态条时由外层控制锚点定位与层级。 */
    embedded?: boolean;
}) {
    const { nodes, connections } = view.state;
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const overlayLayer = useCanvasOverlayLayer("dependency-impact");
    const dark = colorTheme === "dark";
    const [open, setOpen] = useState(false);
    const [showRuleHint, setShowRuleHint] = useState(false);
    const [selected, setSelected] = useState<Set<string>>(new Set());
    const [running, setRunning] = useState(false);
    const rootRef = useRef<HTMLDivElement>(null);

    const analysis = useMemo(() => analyzeProjectDependencyImpact(nodes, connections), [nodes, connections]);
    const nodeById = useMemo(() => new Map(nodes.map((node) => [node.id, node])), [nodes]);
    const visible = useMemo(() => analysis.impacts.filter((impact) => impact.status !== "current"), [analysis]);
    const changedKey = analysis.changedNodeIds.join("|");

    useEffect(() => {
        if (!open) return;
        setSelected(new Set(analysis.changedNodeIds));
        // 仅在打开浮层或直接失效集合变化时重置默认勾选，避免用户勾选被文档刷新清空。
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [open, changedKey]);

    useEffect(() => {
        if (!visible.length) setOpen(false);
    }, [visible.length]);

    useEffect(() => {
        if (!open) {
            setCanvasAgentHoverHighlight(null);
            return;
        }
        const closeOnOutside = (event: PointerEvent) => {
            if (running) return;
            if (rootRef.current?.contains(event.target as Node)) return;
            setOpen(false);
        };
        const closeOnEscape = (event: KeyboardEvent) => {
            if (event.key !== "Escape" || running) return;
            event.stopPropagation();
            setOpen(false);
        };
        document.addEventListener("pointerdown", closeOnOutside, true);
        document.addEventListener("keydown", closeOnEscape, true);
        return () => {
            document.removeEventListener("pointerdown", closeOnOutside, true);
            document.removeEventListener("keydown", closeOnEscape, true);
            setCanvasAgentHoverHighlight(null);
        };
    }, [open, running]);

    const orderedSelection = useMemo(() => orderDependencyRecompute(nodes, connections, selected), [nodes, connections, selected]);
    const cyclicNodeIds = analysis.cyclicNodeIds;
    const selectableNodeIds = useMemo(
        () =>
            visible
                .filter((impact) => {
                    const actionable = impact.status === "input-changed" || impact.status === "potentially-affected";
                    return actionable && !cyclicNodeIds.includes(impact.nodeId) && !recomputeAdmission(nodeById.get(impact.nodeId));
                })
                .map((impact) => impact.nodeId),
        [visible, cyclicNodeIds, nodeById],
    );
    const executableSelection = orderedSelection.filter((nodeId) => !cyclicNodeIds.includes(nodeId) && !recomputeAdmission(nodeById.get(nodeId)));
    const allSelected = selectableNodeIds.length > 0 && selectableNodeIds.every((id) => selected.has(id));

    const toggle = (nodeId: string, checked: boolean) => {
        setSelected((current) => {
            const next = new Set(current);
            if (checked) next.add(nodeId);
            else next.delete(nodeId);
            return next;
        });
    };

    const toggleSelectAll = () => {
        if (running || !selectableNodeIds.length) return;
        setSelected(allSelected ? new Set() : new Set(selectableNodeIds));
    };

    const locateNode = (nodeId: string) => {
        if (!view.nodeLayout) return;
        view.nodeLayout.focusNode(nodeId);
    };

    const recompute = () => {
        if (running || !executableSelection.length) return;
        const targets = executableSelection.map((nodeId) => nodeById.get(nodeId)).filter((node): node is CanvasNodeData => Boolean(node));
        setRunning(true);
        setOpen(false);
        setCanvasAgentHoverHighlight(null);
        void (async () => {
            const receipts: GenerationRunReceipt[] = [];
            const unavailable = new Set<string>();
            const pendingReady = new Set<string>();
            const currentNodes = () => view.state.nodesRef?.current ?? view.state.nodes;
            const currentConnections = () => view.state.connectionsRef?.current ?? view.state.connections;
            try {
                if (analysis.cyclicNodeIds.length) {
                    const titles = analysis.cyclicNodeIds.map((id) => nodeById.get(id)?.title || id);
                    view.state.message.warning(`存在循环依赖（${titles.join(" ↔ ")}），环路节点不会自动重算`);
                }
                const executeRecompute = view.tasks.recomputeNode ?? view.tasks.executeRetry;
                for (const nodeId of orderedSelection) {
                    if (analysis.cyclicNodeIds.includes(nodeId)) {
                        receipts.push({ nodeId, intent: "recompute", status: "skipped", reason: "存在循环依赖，环路节点不会自动重算" });
                        unavailable.add(nodeId);
                        continue;
                    }
                    const node = nodeById.get(nodeId) || targets.find((item) => item.id === nodeId);
                    if (!node) continue;
                    const liveNodes = currentNodes();
                    const liveNode = liveNodes.find((item) => item.id === node.id);
                    if (!liveNode) {
                        receipts.push({ nodeId: node.id, intent: "recompute", status: "skipped", reason: "节点不存在" });
                        unavailable.add(node.id);
                        continue;
                    }
                    const admission = recomputeAdmission(liveNode);
                    if (admission) {
                        receipts.push({ nodeId: liveNode.id, intent: "recompute", status: "skipped", reason: admission });
                        unavailable.add(liveNode.id);
                        view.state.message.warning(`${liveNode.title || liveNode.id}：${admission}`);
                        continue;
                    }
                    // 上游必须已经产生可用新结果才推进下游；失败/取消/未就绪的上游阻断其下游。
                    const blockedUpstream = nodeDependencyUpstreamIds(liveNodes, currentConnections(), liveNode.id).find((upstreamId) => {
                        if (unavailable.has(upstreamId) || pendingReady.has(upstreamId)) return true;
                        const upstreamNode = liveNodes.find((item) => item.id === upstreamId);
                        if (!isResultSourceNode(upstreamNode)) return false;
                        return !hasUsableResult(upstreamNode);
                    });
                    if (blockedUpstream) {
                        const upstreamNode = liveNodes.find((item) => item.id === blockedUpstream);
                        const reason = pendingReady.has(blockedUpstream)
                            ? `上游「${upstreamNode?.title || blockedUpstream}」新结果尚未就绪`
                            : `上游「${upstreamNode?.title || blockedUpstream}」重算未产生可用结果`;
                        receipts.push({ nodeId: liveNode.id, intent: "recompute", status: "skipped", reason });
                        unavailable.add(liveNode.id);
                        view.state.message.warning(`${liveNode.title || liveNode.id}：${reason}`);
                        continue;
                    }
                    let outcome: GenerationRunReceipt[];
                    try {
                        const raw = await executeRecompute(liveNode);
                        outcome = Array.isArray(raw) && raw.length > 0 ? raw : [{ nodeId: liveNode.id, intent: "recompute", status: "failed", reason: "未返回任务回执" }];
                    } catch (error) {
                        outcome = [{ nodeId: liveNode.id, intent: "recompute", status: "failed", reason: error instanceof Error && error.message ? error.message : "重算失败" }];
                    }
                    receipts.push(...outcome);
                    const submittedOrRecovered = outcome.every((item) => item.status === "submitted" || item.status === "recovered");
                    if (!submittedOrRecovered) {
                        unavailable.add(liveNode.id);
                    } else {
                        const liveAfter = currentNodes().find((item) => item.id === liveNode.id);
                        if (!hasNewUsableResult(liveNode, liveAfter)) {
                            pendingReady.add(liveNode.id);
                            view.state.message.warning(`${liveNode.title || liveNode.id}：重算任务已提交，新结果尚未就绪，下游节点暂不推进`);
                        }
                    }
                    for (const item of outcome) {
                        if (item.status === "failed") view.state.message.error(`${liveNode.title || liveNode.id}：${item.reason || "重算失败"}`);
                        else if (item.status === "cancelled") view.state.message.warning(`${liveNode.title || liveNode.id}：${item.reason || "重算已取消"}`);
                        else if (item.status === "skipped") view.state.message.warning(`${liveNode.title || liveNode.id}：${item.reason || "已跳过"}`);
                    }
                }
                const count = (status: GenerationRunReceipt["status"]) => receipts.filter((item) => item.status === status).length;
                const submitted = count("submitted");
                const recovered = count("recovered");
                const skipped = count("skipped");
                const failed = count("failed");
                const cancelled = count("cancelled");
                const parts = [
                    submitted ? `提交 ${submitted}` : "",
                    recovered ? `恢复 ${recovered}` : "",
                    skipped ? `跳过 ${skipped}` : "",
                    failed ? `失败 ${failed}` : "",
                    cancelled ? `取消 ${cancelled}` : "",
                ].filter(Boolean);
                if (parts.length) {
                    const summary = `依赖重算结果：${parts.join("，")}`;
                    if (failed || cancelled || skipped) view.state.message.warning(summary);
                    else view.state.message.success(summary);
                }
            } finally {
                setRunning(false);
            }
        })();
    };

    if (!visible.length) return null;

    const triggerBorder = open
        ? (dark ? "rgba(255,255,255,.16)" : "rgba(24,24,27,.16)")
        : (dark ? "rgba(255,255,255,.09)" : "rgba(24,24,27,.09)");
    const triggerBg = open
        ? (dark ? "rgba(20,20,23,.96)" : "rgba(255,255,255,.96)")
        : (dark ? "rgba(22,22,26,.92)" : "rgba(255,255,255,.88)");
    const triggerShadow = dark ? "0 1px 3px rgba(0,0,0,.32)" : "0 1px 2px rgba(15,15,20,.045)";
    const dividerColor = dark ? "rgba(255,255,255,.07)" : "rgba(24,24,27,.065)";
    const checkBorder = dark ? "rgba(255,255,255,.22)" : "rgba(24,24,27,.22)";
    const primaryBg = dark ? "#fafafa" : "#18181b";
    const primaryFg = dark ? "#09090b" : "#fafafa";
    const amberDot = dark ? "#f59e0b" : "#d97706";
    const amberText = dark ? "#fbbf24" : "#b45309";
    const dangerText = dark ? "#f87171" : "#dc2626";
    const popoverStyle = {
        background: dark ? "rgba(20,20,23,.96)" : "rgba(255,255,255,.96)",
        borderColor: dark ? "rgba(255,255,255,.09)" : "rgba(24,24,27,.09)",
        boxShadow: dark ? "0 16px 40px rgba(0,0,0,.56)" : "0 12px 32px rgba(15,15,20,.09), 0 1px 2px rgba(15,15,20,.04)",
        color: theme.node.text,
    };

    const statusColor = (status: string) => {
        if (status === "input-changed") return amberText;
        if (status === "cyclic") return dangerText;
        return theme.node.faint;
    };

    return (
        <div
            ref={rootRef}
            data-canvas-dependency-impact
            data-canvas-no-zoom
            className={embedded ? "pointer-events-auto" : "pointer-events-auto absolute right-4 top-16"}
            style={embedded ? undefined : { zIndex: overlayLayer.zIndex }}
            onPointerDownCapture={embedded ? undefined : overlayLayer.activate}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
        >
            <button
                type="button"
                aria-expanded={open}
                className={`inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-lg border px-2.5 text-xs font-medium transition-colors ${CANVAS_GLASS_FROSTED_CLASS} ${CANVAS_DOCK_HOVER_CLASS}`}
                style={{
                    background: triggerBg,
                    borderColor: triggerBorder,
                    boxShadow: triggerShadow,
                    color: theme.node.text,
                }}
                onClick={() => setOpen((value) => !value)}
            >
                <span className="size-1.5 shrink-0 rounded-full" style={{ background: amberDot }} aria-hidden="true" />
                <span>输入影响</span>
                {" "}
                <span className="tabular-nums" style={{ color: theme.node.muted }}>{visible.length}</span>
            </button>

            {open ? (
                <div
                    role="dialog"
                    aria-label="输入影响与受控重算"
                    className={`absolute right-0 top-full mt-1.5 w-[min(336px,calc(100vw-2rem))] overflow-hidden rounded-xl border text-xs ${CANVAS_GLASS_FROSTED_CLASS}`}
                    style={popoverStyle}
                >
                    <div
                        className="flex items-center justify-between gap-2 border-b px-3 py-2.5"
                        style={{ borderColor: dividerColor }}
                    >
                        <div className="flex items-center gap-1.5">
                            <span className="text-[13px] font-medium" style={{ color: theme.node.text }}>
                                输入影响与受控重算
                            </span>
                            <button
                                type="button"
                                className={`grid size-5 cursor-pointer place-items-center rounded transition-colors ${CANVAS_DOCK_HOVER_CLASS}`}
                                style={{ color: theme.node.faint }}
                                title="查看重算规则"
                                aria-label="查看重算规则"
                                aria-expanded={showRuleHint}
                                onClick={() => setShowRuleHint((value) => !value)}
                            >
                                <Info className="size-3" strokeWidth={1.75} aria-hidden="true" />
                            </button>
                        </div>
                        {selectableNodeIds.length > 0 ? (
                            <button
                                type="button"
                                className="cursor-pointer text-xs opacity-65 transition-opacity hover:opacity-100"
                                style={{ color: theme.node.text }}
                                disabled={running}
                                onClick={toggleSelectAll}
                            >
                                {allSelected ? "取消全选" : "全选"}
                            </button>
                        ) : null}
                    </div>

                    {showRuleHint ? (
                        <div
                            className="border-b px-3 py-2 text-xs leading-relaxed"
                            style={{
                                borderColor: dividerColor,
                                background: dark ? "rgba(255,255,255,.04)" : "rgba(24,24,27,.035)",
                                color: theme.node.muted,
                            }}
                        >
                            检测本身不建单；重算按上游依赖顺序逐节点提交，每个任务仍按当前模型与输入重新报价和授权，未知输入标为待报价。
                        </div>
                    ) : null}

                    {analysis.cyclicNodeIds.length ? (
                        <div
                            className="border-b px-3 py-2 text-xs leading-relaxed"
                            style={{
                                borderColor: dividerColor,
                                color: dangerText,
                            }}
                        >
                            存在循环依赖：{analysis.cyclicNodeIds.map((id) => nodeById.get(id)?.title || id).join(" ↔ ")}，环路节点不会自动重算。
                        </div>
                    ) : null}

                    <div className="max-h-72 overflow-y-auto">
                        {visible.map((impact, index) => {
                            const node = nodeById.get(impact.nodeId);
                            const actionable = impact.status === "input-changed" || impact.status === "potentially-affected";
                            const blockReason = actionable ? recomputeAdmission(node) : "";
                            const disabled = Boolean(blockReason) || running;
                            const checked = selected.has(impact.nodeId);
                            const titles = impact.paths.map((path) => path.map((id) => nodeById.get(id)?.title || id).join(" → "));
                            const summaryText =
                                impact.changes[0]?.message ||
                                (titles[0] ? `路径：${titles[0]}` : "") ||
                                impact.reason ||
                                (impact.cycle?.length ? `环路：${impact.cycle.join(" ↔ ")}` : "");
                            const nodeTitle = node?.title || impact.nodeId;
                            return (
                                <div
                                    key={impact.nodeId}
                                    className={`group/impact-row flex items-start gap-2.5 px-3 py-2.5 transition-colors ${actionable && !disabled ? "cursor-pointer" : ""} ${CANVAS_DOCK_HOVER_CLASS}`}
                                    style={index > 0 ? { borderTop: `1px solid ${dividerColor}` } : undefined}
                                    onMouseEnter={() => {
                                        if (node) setCanvasAgentHoverHighlight(impact.nodeId);
                                    }}
                                    onMouseLeave={() => setCanvasAgentHoverHighlight(null)}
                                    onClick={(event) => {
                                        if (!actionable || disabled) return;
                                        const target = event.target as HTMLElement | null;
                                        if (target?.closest("button,label,input")) return;
                                        toggle(impact.nodeId, !checked);
                                    }}
                                >
                                    {actionable ? (
                                        <label
                                            className={`mt-0.5 inline-flex shrink-0 items-center ${disabled ? "cursor-not-allowed opacity-40" : "cursor-pointer"}`}
                                        >
                                            <input
                                                type="checkbox"
                                                className="sr-only"
                                                checked={checked}
                                                disabled={disabled}
                                                aria-label={`选择 ${nodeTitle}`}
                                                onChange={(event) => toggle(impact.nodeId, event.target.checked)}
                                            />
                                            <span
                                                aria-hidden="true"
                                                className="grid size-[15px] place-items-center rounded-[4px] border transition-colors"
                                                style={{
                                                    borderColor: checked ? primaryBg : checkBorder,
                                                    background: checked ? primaryBg : "transparent",
                                                    color: primaryFg,
                                                }}
                                            >
                                                {checked ? <Check className="size-2.5" strokeWidth={3} /> : null}
                                            </span>
                                        </label>
                                    ) : null}
                                    <div className="min-w-0 flex-1">
                                        <div className="flex items-center gap-2">
                                            <span className="min-w-0 flex-1 truncate text-[13px] font-medium leading-tight" style={{ color: theme.node.text }}>
                                                {nodeTitle}
                                            </span>
                                            <span className="shrink-0 text-xs" style={{ color: statusColor(impact.status) }}>
                                                {IMPACT_LABEL[impact.status] || impact.status}
                                            </span>
                                        </div>
                                        {blockReason ? (
                                            <div className="mt-1 text-xs leading-snug" style={{ color: amberText }}>
                                                {blockReason}
                                            </div>
                                        ) : null}
                                        {summaryText ? (
                                            <div className="mt-0.5 truncate text-xs leading-snug" style={{ color: theme.node.muted }} title={summaryText}>
                                                {summaryText}
                                            </div>
                                        ) : null}
                                        {impact.changes.length > 1 ? (
                                            <div className="mt-0.5 space-y-0.5 text-xs leading-snug" style={{ color: theme.node.faint }}>
                                                {impact.changes.slice(1).map((change, changeIndex) => (
                                                    <div key={`${change.slot}-${changeIndex}`} className="truncate">
                                                        {change.message}
                                                    </div>
                                                ))}
                                            </div>
                                        ) : null}
                                    </div>
                                    {node && Boolean(view.nodeLayout) ? (
                                        <button
                                            type="button"
                                            className={`mt-0.5 grid size-6 shrink-0 cursor-pointer place-items-center rounded-md opacity-0 transition-opacity group-hover/impact-row:opacity-100 group-focus-within/impact-row:opacity-100 ${CANVAS_DOCK_HOVER_CLASS}`}
                                            style={{ color: theme.node.muted }}
                                            title={`定位到：${nodeTitle}`}
                                            aria-label={`定位 ${nodeTitle}`}
                                            onClick={(event) => {
                                                event.stopPropagation();
                                                locateNode(impact.nodeId);
                                            }}
                                        >
                                            <ArrowUpRight className="size-3.5" strokeWidth={1.75} aria-hidden="true" />
                                        </button>
                                    ) : null}
                                </div>
                            );
                        })}
                    </div>

                    <div
                        className="flex items-center justify-between gap-2 border-t px-3 py-2"
                        style={{ borderColor: dividerColor }}
                    >
                        <span className="tabular-nums text-xs" style={{ color: theme.node.muted }}>
                            {executableSelection.length ? `已选 ${executableSelection.length} 项 · 上游优先` : "勾选要重算的节点"}
                        </span>
                        <button
                            type="button"
                            disabled={!executableSelection.length || running}
                            className="inline-flex h-7 cursor-pointer items-center rounded-lg px-2.5 text-xs font-medium transition-opacity disabled:cursor-not-allowed disabled:opacity-35"
                            style={{ background: primaryBg, color: primaryFg }}
                            onClick={recompute}
                        >
                            重算所选
                        </button>
                    </div>
                </div>
            ) : null}
        </div>
    );
}
