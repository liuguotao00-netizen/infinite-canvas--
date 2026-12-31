import { App, Button, Input, Modal, Select } from "antd";
import { useState } from "react";

import { cn } from "@/shared/lib/utils";
import {
    bridgeChipClass,
    getBridgeCommandMeta,
    getBridgePhaseMeta,
    getBridgeReasonLabel,
} from "../lib/labels";
import type { BridgeJob } from "../lib/types";
import { cancelBridgeJob, reconcileBridgeJob } from "../services/bridge-api";

/**
 * 最近运行记录单层卡片表。
 * 移除日常「对账」独立列，仅在任务非终态且 `reconcileState === "outcome_unknown"` 时展示「人工核对」按钮。
 */
export function BridgeJobsTable({
    jobs,
    onRefresh,
    onInspectJob,
}: {
    jobs: BridgeJob[];
    onRefresh: () => void;
    onInspectJob: (job: BridgeJob) => void;
}) {
    const { message } = App.useApp();
    const [reconcileTarget, setReconcileTarget] = useState<BridgeJob | null>(null);
    const [reconcileOutcome, setReconcileOutcome] = useState<"succeeded" | "failed" | "cancelled">("failed");
    const [reconcileNote, setReconcileNote] = useState("");

    const handleCancelJob = async (job: BridgeJob) => {
        try {
            await cancelBridgeJob(job.id);
            message.success("已发送取消请求");
            onRefresh();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "取消失败");
        }
    };

    const handleReconcile = async () => {
        if (!reconcileTarget || !reconcileNote.trim()) {
            message.warning("请填写人工核对说明");
            return;
        }
        try {
            await reconcileBridgeJob(reconcileTarget.id, { outcome: reconcileOutcome, note: reconcileNote.trim() });
            message.success("已记录人工核对结果");
            setReconcileTarget(null);
            setReconcileNote("");
            onRefresh();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "提交核对失败");
        }
    };

    if (jobs.length === 0) {
        return null;
    }

    return (
        <>
            <section id="bridge-jobs" aria-label="最近本地任务">
                <div className="overflow-x-auto border-t border-zinc-950/[0.08] dark:border-white/[0.08]">
                    <table className="w-full border-collapse text-left text-xs">
                        <thead>
                            <tr className="border-b border-zinc-950/[0.06] text-zinc-500 dark:border-white/[0.06] dark:text-zinc-400">
                                <th className="px-5 py-2.5 font-medium">任务摘要</th>
                                <th className="px-4 py-2.5 font-medium">设备</th>
                                <th className="px-4 py-2.5 font-medium">状态</th>
                                <th className="px-5 py-2.5 text-right font-medium">操作</th>
                            </tr>
                        </thead>
                        <tbody className="divide-y divide-zinc-950/[0.06] dark:divide-white/[0.06]">
                            {jobs.map((job) => {
                                const phaseMeta = getBridgePhaseMeta(job.executionPhase);
                                const isTerminal = ["succeeded", "failed", "cancelled", "rejected"].includes(
                                    job.executionPhase,
                                );
                                const needsManualReconcile =
                                    job.reconcileState === "outcome_unknown" && !isTerminal;

                                return (
                                    <tr
                                        key={job.id}
                                        className="transition-colors hover:bg-zinc-50/70 dark:hover:bg-white/[0.02]"
                                    >
                                        <td className="px-5 py-3 align-middle">
                                            <div className="flex items-center gap-2.5">
                                                <span
                                                    className={cn(
                                                        "size-1.5 shrink-0 rounded-full",
                                                        phaseMeta.tone === "ok"
                                                            ? "bg-emerald-500"
                                                            : phaseMeta.tone === "warn" || needsManualReconcile
                                                              ? "bg-amber-500"
                                                              : phaseMeta.tone === "danger"
                                                                ? "bg-rose-500"
                                                                : "bg-zinc-400",
                                                    )}
                                                    aria-hidden="true"
                                                />
                                                <div className="min-w-0">
                                                    <div className="font-medium text-zinc-950 dark:text-zinc-100">
                                                        {job.summary}
                                                    </div>
                                                    {job.summary !== getBridgeCommandMeta(job.command).title ? (
                                                        <div className="text-[11.5px] text-zinc-500">
                                                            {getBridgeCommandMeta(job.command).title}
                                                        </div>
                                                    ) : null}
                                                    {job.progressPct &&
                                                    job.progressPct > 0 &&
                                                    job.progressPct < 100 &&
                                                    ["starting", "running", "submitted"].includes(
                                                        job.executionPhase,
                                                    ) ? (
                                                        <div className="mt-1.5 space-y-1">
                                                            <div className="h-1 w-40 overflow-hidden rounded-full bg-zinc-200 dark:bg-zinc-800">
                                                                <div
                                                                    className="h-full rounded-full bg-zinc-900 dark:bg-zinc-100"
                                                                    style={{ width: `${job.progressPct}%` }}
                                                                />
                                                            </div>
                                                            <div className="font-mono text-[11px] tabular-nums text-zinc-500">
                                                                {job.progressMessage || "执行中"} · {job.progressPct}%
                                                            </div>
                                                        </div>
                                                    ) : null}
                                                    {job.executionPhase === "awaiting_local_elevation" &&
                                                    job.elevationDetail ? (
                                                        <div className="mt-1 text-amber-700 dark:text-amber-300">
                                                            越界原因：{getBridgeReasonLabel(job.elevationDetail)}
                                                            （请在电脑桌面端弹窗确认）
                                                        </div>
                                                    ) : null}
                                                </div>
                                            </div>
                                        </td>
                                        <td className="px-4 py-3 align-middle whitespace-nowrap text-zinc-600 dark:text-zinc-400">
                                            {job.deviceName || job.deviceId}
                                        </td>
                                        <td className="px-4 py-3 align-middle whitespace-nowrap">
                                            <span className={bridgeChipClass(phaseMeta.tone)}>{phaseMeta.label}</span>
                                        </td>
                                        <td className="px-5 py-3 text-right align-middle whitespace-nowrap">
                                            <div className="inline-flex items-center gap-1">
                                                <Button size="small" type="text" onClick={() => onInspectJob(job)}>
                                                    详情
                                                </Button>
                                                {!isTerminal ? (
                                                    <Button
                                                        size="small"
                                                        type="text"
                                                        danger
                                                        onClick={() => void handleCancelJob(job)}
                                                    >
                                                        取消
                                                    </Button>
                                                ) : null}
                                                {needsManualReconcile ? (
                                                    <Button size="small" onClick={() => setReconcileTarget(job)}>
                                                        人工核对
                                                    </Button>
                                                ) : null}
                                            </div>
                                        </td>
                                    </tr>
                                );
                            })}
                        </tbody>
                    </table>
                </div>
            </section>

            <Modal
                open={Boolean(reconcileTarget)}
                onCancel={() => setReconcileTarget(null)}
                onOk={() => void handleReconcile()}
                title="人工核对任务结果"
                okText="提交核对结论"
                centered
                destroyOnHidden
            >
                <div className="space-y-3">
                    <p className="m-0 text-xs text-zinc-500 dark:text-zinc-400">
                        人工核对不会删除原执行记录，也不会自动重跑。请根据电脑端实际情况选择结论：
                    </p>
                    <Select
                        className="w-full"
                        value={reconcileOutcome}
                        onChange={(v) => setReconcileOutcome(v)}
                        options={[
                            { value: "succeeded", label: "确认已在本地成功完成" },
                            { value: "failed", label: "确认执行失败" },
                            { value: "cancelled", label: "确认已停止 / 未发生后续执行" },
                        ]}
                    />
                    <Input.TextArea
                        value={reconcileNote}
                        onChange={(e) => setReconcileNote(e.target.value)}
                        rows={3}
                        placeholder="填写核对依据（例如：已在本地输出目录确认文件生成）"
                        maxLength={500}
                    />
                </div>
            </Modal>
        </>
    );
}
