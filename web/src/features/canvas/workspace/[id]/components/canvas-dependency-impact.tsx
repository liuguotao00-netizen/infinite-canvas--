import { useEffect, useMemo, useState } from "react";
import { Alert, Button, Checkbox, Modal, Tag } from "antd";
import { GitBranch, RefreshCw } from "lucide-react";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { generationRunAdmission } from "../../../generation/domain/batch";
import { analyzeProjectDependencyImpact, nodeDependencyUpstreamIds, orderDependencyRecompute } from "../../../generation/domain/node-dependencies";
import type { GenerationRunReceipt } from "../../../generation/application/retry";
import type { CanvasPageModel } from "../canvas-page-model";

const IMPACT_LABEL: Record<string, string> = {
    current: "当前有效",
    "input-changed": "输入已更新",
    "potentially-affected": "可能受影响",
    blocked: "缺少快照",
    cyclic: "循环依赖",
};

const IMPACT_COLOR: Record<string, string> = {
    "input-changed": "orange",
    "potentially-affected": "gold",
    blocked: "default",
    cyclic: "red",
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

/** 画布输入影响入口：只读分析当前文档与消费快照，打开弹窗不建单；勾选后按依赖顺序受控重算。 */
export function CanvasDependencyImpact({ view }: { view: CanvasPageModel }) {
    const { nodes, connections } = view.state;
    const [open, setOpen] = useState(false);
    const [selected, setSelected] = useState<Set<string>>(new Set());
    const [running, setRunning] = useState(false);
    const analysis = useMemo(() => analyzeProjectDependencyImpact(nodes, connections), [nodes, connections]);
    const nodeById = useMemo(() => new Map(nodes.map((node) => [node.id, node])), [nodes]);
    const visible = useMemo(() => analysis.impacts.filter((impact) => impact.status !== "current"), [analysis]);
    const changedKey = analysis.changedNodeIds.join("|");
    useEffect(() => {
        if (!open) return;
        setSelected(new Set(analysis.changedNodeIds));
        // 仅在打开弹窗或直接失效集合变化时重置默认勾选，避免用户勾选被文档刷新清空。
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [open, changedKey]);
    const orderedSelection = useMemo(() => orderDependencyRecompute(nodes, connections, selected), [nodes, connections, selected]);
    const cyclicNodeIds = analysis.cyclicNodeIds;
    const executableSelection = orderedSelection.filter((nodeId) => !cyclicNodeIds.includes(nodeId) && !recomputeAdmission(nodeById.get(nodeId)));

    const toggle = (nodeId: string, checked: boolean) => {
        setSelected((current) => {
            const next = new Set(current);
            if (checked) next.add(nodeId);
            else next.delete(nodeId);
            return next;
        });
    };

    const recompute = () => {
        if (running || !executableSelection.length) return;
        const targets = executableSelection.map((nodeId) => nodeById.get(nodeId)).filter((node): node is CanvasNodeData => Boolean(node));
        setRunning(true);
        setOpen(false);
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

    return (
        <div data-canvas-dependency-impact className="pointer-events-auto fixed right-4 top-16 z-30">
            <Button
                size="small"
                type="text"
                icon={<GitBranch className="size-3.5" />}
                className="!h-7 rounded-full border border-border bg-card/85 px-2.5 text-xs text-foreground backdrop-blur"
                onClick={() => setOpen(true)}
            >
                输入影响 {visible.length}
            </Button>
            <Modal
                open={open}
                title="输入影响与受控重算"
                width={640}
                footer={null}
                centered
                destroyOnHidden
                onCancel={() => (running ? undefined : setOpen(false))}
            >
                <div className="space-y-3">
                    <Alert
                        type="info"
                        showIcon
                        title="检测本身不建单；重算按依赖顺序逐节点提交，每个任务仍按当前模型与输入重新报价和授权，未知输入标为待报价。"
                    />
                    {analysis.cyclicNodeIds.length ? (
                        <Alert
                            type="warning"
                            showIcon
                            title={`存在循环依赖：${analysis.cyclicNodeIds.map((id) => nodeById.get(id)?.title || id).join(" ↔ ")}，环路节点不会自动重算。`}
                        />
                    ) : null}
                    <div className="max-h-[46vh] space-y-2 overflow-y-auto">
                        {visible.map((impact) => {
                            const node = nodeById.get(impact.nodeId);
                            const actionable = impact.status === "input-changed" || impact.status === "potentially-affected";
                            const blockReason = actionable ? recomputeAdmission(node) : "";
                            const titles = impact.paths.map((path) => path.map((id) => nodeById.get(id)?.title || id).join(" → "));
                            return (
                                <div key={impact.nodeId} className="rounded-lg border border-border p-3 text-sm">
                                    <div className="flex items-start gap-2">
                                        {actionable ? (
                                            <Checkbox
                                                checked={selected.has(impact.nodeId)}
                                                disabled={Boolean(blockReason) || running}
                                                onChange={(event) => toggle(impact.nodeId, event.target.checked)}
                                            />
                                        ) : null}
                                        <div className="min-w-0 flex-1">
                                            <div className="flex flex-wrap items-center gap-2">
                                                <span className="truncate font-medium">{node?.title || impact.nodeId}</span>
                                                <Tag color={IMPACT_COLOR[impact.status]}>{IMPACT_LABEL[impact.status] || impact.status}</Tag>
                                                {actionable && blockReason ? <Tag>{blockReason}</Tag> : null}
                                            </div>
                                            {impact.changes.length ? (
                                                <ul className="mt-1 space-y-0.5 text-xs opacity-75">
                                                    {impact.changes.map((change, index) => (
                                                        <li key={`${change.slot}-${index}`}>{change.message}</li>
                                                    ))}
                                                </ul>
                                            ) : null}
                                            {titles.length ? (
                                                <div className="mt-1 text-xs opacity-60">
                                                    {titles.map((title) => (
                                                        <div key={title}>影响路径：{title}</div>
                                                    ))}
                                                </div>
                                            ) : null}
                                            {impact.reason ? <div className="mt-1 text-xs opacity-70">{impact.reason}</div> : null}
                                            {impact.cycle?.length ? <div className="mt-1 text-xs opacity-70">环路：{impact.cycle.join(" ↔ ")}</div> : null}
                                        </div>
                                    </div>
                                </div>
                            );
                        })}
                    </div>
                    <div className="flex items-center justify-between gap-3">
                        <span className="text-xs opacity-65">
                            {executableSelection.length ? `已选 ${executableSelection.length} 个可重算节点（按上游优先排序）` : "请选择可重算节点"}
                        </span>
                        <Button
                            type="primary"
                            size="small"
                            icon={<RefreshCw className="size-3.5" />}
                            disabled={!executableSelection.length || running}
                            onClick={recompute}
                        >
                            重算所选
                        </Button>
                    </div>
                </div>
            </Modal>
        </div>
    );
}
