import { useEffect, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { RotateCcw } from "lucide-react";
import { undoAgentMemoryRevision } from "@/shared/api/agent-memory";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasAgentMemoryUpdate } from "@/shared/types/canvas";
import type { CanvasAgentProtocolIssue } from "@/shared/types/canvas-agent";
import { ThinkingIndicator } from "@/features/canvas/workspace/assistant-ui/elements/thinking-indicator";
import type { CanvasRunStatusData } from "./assistant-ui-adapter";

function useElapsedLabel(active: boolean) {
    const [label, setLabel] = useState<string | undefined>(undefined);
    useEffect(() => {
        if (!active) {
            setLabel(undefined);
            return;
        }
        const start = Date.now();
        setLabel("0s");
        const timer = window.setInterval(() => setLabel(`${Math.floor((Date.now() - start) / 1000)}s`), 1000);
        return () => window.clearInterval(timer);
    }, [active]);
    return label;
}

export function CanvasRunStatusPart({ data }: { data: CanvasRunStatusData }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const status = data.status;
    const active = status === "thinking" || status === "running" || status === "waiting";
    const elapsed = useElapsedLabel(status === "thinking" || status === "running");
    if (!active && !data.activity) return null;
    const label = data.activity
        || data.pendingToolLabel
        || (status === "thinking" ? "正在思考" : status === "running" ? "正在执行" : status === "waiting" ? "等待你处理" : "");
    return (
        <ThinkingIndicator
            role="status"
            label={label}
            elapsed={elapsed}
            className="py-1 font-medium"
            style={{ color: theme.node.muted }}
        />
    );
}

export function CanvasMemoryUpdatesPart({ data }: { data: { updates: CanvasAgentMemoryUpdate[] } }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const queryClient = useQueryClient();
    const [undoneIds, setUndoneIds] = useState<Set<string>>(() => new Set());
    const undo = useMutation({
        mutationFn: (revisionId: string) => undoAgentMemoryRevision(revisionId),
        onSuccess: (_result, revisionId) => {
            setUndoneIds((current) => new Set(current).add(revisionId));
            void queryClient.invalidateQueries({ queryKey: ["agent-memory"] });
        },
    });
    if (!data.updates?.length) return null;
    return (
        <div className="mt-1 w-full space-y-1">
            {data.updates.map((update) => {
                const statusLabel = update.status === "applied" ? "长期记忆已更新" : update.status === "pending_review" ? "等待你确认记忆修改" : "记忆没有变化";
                return (
                    <div key={update.revisionId} className="rounded-lg border px-2.5 py-2 text-[11px] leading-4" style={{ borderColor: theme.node.stroke, background: theme.toolbar.itemHover }}>
                        <div className="flex items-center justify-between gap-2">
                            <span className="font-medium" style={{ color: theme.node.text }}>{statusLabel}</span>
                            {update.status === "applied" && !update.undone && !undoneIds.has(update.revisionId) ? (
                                <button type="button" className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[11px] opacity-70 disabled:opacity-40" disabled={undo.isPending} onClick={() => undo.mutate(update.revisionId)}>
                                    <RotateCcw className="size-3" />撤销
                                </button>
                            ) : null}
                        </div>
                        {update.summary ? <div className="mt-0.5 opacity-65">{update.summary}</div> : null}
                        {update.changes?.slice(0, 3).map((change, index) => (
                            <div key={index} className="mt-0.5 truncate opacity-55">{change.kind === "replace" ? `${change.before || ""} → ${change.after || ""}` : change.after || change.before || ""}</div>
                        ))}
                        {update.status === "pending_review" ? <div className="mt-0.5 opacity-55">请到账户中心「Agent 记忆」采纳或拒绝。</div> : null}
                    </div>
                );
            })}
            {undo.error ? <p role="alert" className="text-red-500">{undo.error.message}</p> : null}
        </div>
    );
}

export function CanvasProtocolIssuesPart({ data }: { data: { issues: CanvasAgentProtocolIssue[] } }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    if (!data.issues?.length) return null;
    return (
        <details className="mt-1 w-full rounded-lg border px-2 py-1.5 text-[11px] leading-4" style={{ borderColor: theme.node.stroke, background: theme.toolbar.itemHover }} data-protocol-issues={data.issues.length}>
            <summary className="cursor-pointer opacity-70">部分事件待核对（{data.issues.length}）</summary>
            <ul className="mt-1 space-y-0.5 text-[10px] opacity-55">
                {data.issues.map((item, index) => (
                    <li key={`${item.code}-${item.sequence ?? 0}-${index}`}>{item.sequence ? `#${item.sequence} ` : ""}{item.message}</li>
                ))}
            </ul>
        </details>
    );
}
