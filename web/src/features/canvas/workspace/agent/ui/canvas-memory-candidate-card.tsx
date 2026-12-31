import { useEffect, useState } from "react";
import { Brain, Check } from "lucide-react";

import type {
    AgentMemoryCandidate,
    AgentMemoryCandidateConfirmItem,
    AgentMemoryCandidateScope,
} from "@/shared/api/agent-memory";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";

type CanvasMemoryCandidateCardProps = {
    candidates: AgentMemoryCandidate[];
    busy: boolean;
    error?: string;
    onConfirm: (items: AgentMemoryCandidateConfirmItem[]) => void;
    onDismiss: (ids?: string[]) => void;
};

/**
 * L3 纯表现层：对话结束后浮现的「要记住这些吗」记忆候选卡。
 * 零 API / Query 直连；支持逐条勾选、点击胶囊一键切换作用域（仅本画布 ⇄ 所有画布）与严格双主题适配。
 */
export function CanvasMemoryCandidateCard({
    candidates,
    busy,
    error,
    onConfirm,
    onDismiss,
}: CanvasMemoryCandidateCardProps) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const [pickedIds, setPickedIds] = useState<string[]>([]);
    const [scopeOverrides, setScopeOverrides] = useState<Record<string, AgentMemoryCandidateScope>>({});

    // 清理已消失候选项的本地选中与作用域覆写状态。
    useEffect(() => {
        const validSet = new Set(candidates.map((item) => item.id));
        setPickedIds((current) => current.filter((id) => validSet.has(id)));
        setScopeOverrides((current) => {
            const next: Record<string, AgentMemoryCandidateScope> = {};
            for (const [id, scope] of Object.entries(current)) {
                if (validSet.has(id)) next[id] = scope;
            }
            return next;
        });
    }, [candidates]);

    if (!candidates.length) return null;

    const togglePick = (id: string) => {
        setPickedIds((current) => (current.includes(id) ? current.filter((item) => item !== id) : [...current, id]));
    };

    const toggleScope = (item: AgentMemoryCandidate) => {
        const currentScope = scopeOverrides[item.id] ?? item.scope;
        const nextScope: AgentMemoryCandidateScope = currentScope === "global" ? "canvas" : "global";
        setScopeOverrides((prev) => ({ ...prev, [item.id]: nextScope }));
    };

    const handleConfirm = () => {
        const items: AgentMemoryCandidateConfirmItem[] = candidates
            .filter((item) => pickedIds.includes(item.id))
            .map((item) => ({
                id: item.id,
                scope: scopeOverrides[item.id] ?? item.scope,
                section: item.section,
            }));
        if (items.length > 0) {
            onConfirm(items);
        }
    };

    return (
        <div
            className="mx-3 mb-2 rounded-xl border px-3 py-2.5 text-xs shadow-xs"
            style={{
                borderColor: theme.node.stroke,
                background: theme.node.panel,
                color: theme.node.text,
            }}
            data-testid="canvas-memory-candidate-card"
        >
            <div className="mb-2 flex items-center justify-between gap-2">
                <div className="flex items-center gap-1.5 font-medium">
                    <Brain className="size-3.5 opacity-75" aria-hidden="true" />
                    <span>要记住这些吗</span>
                </div>
                <span
                    className="rounded-full px-1.5 py-0.5 font-mono text-[10.5px] tabular-nums"
                    style={{ background: theme.toolbar.itemHover, color: theme.node.muted }}
                >
                    {pickedIds.length}/{candidates.length}
                </span>
            </div>

            <div className="space-y-1.5">
                {candidates.map((item) => {
                    const checked = pickedIds.includes(item.id);
                    const effectiveScope = scopeOverrides[item.id] ?? item.scope;
                    return (
                        <div
                            key={item.id}
                            className="flex items-start gap-2 rounded-lg px-2 py-1.5 transition-colors"
                            style={{ background: checked ? theme.toolbar.itemHover : "transparent" }}
                        >
                            <input
                                type="checkbox"
                                checked={checked}
                                disabled={busy}
                                aria-label={`勾选记忆候选：${item.text}`}
                                onChange={() => togglePick(item.id)}
                                className="mt-0.5 size-3.5 shrink-0 cursor-pointer accent-current"
                            />
                            <div className="min-w-0 flex-1">
                                <div className="leading-4.5 break-words">{item.text}</div>
                                <div className="mt-1 flex flex-wrap items-center gap-1.5 text-[10.5px]">
                                    <button
                                        type="button"
                                        disabled={busy}
                                        title="点击切换保存范围（仅本画布 / 所有画布）"
                                        onClick={() => toggleScope(item)}
                                        className="cursor-pointer rounded border px-1.5 py-0.25 transition-opacity hover:opacity-100 disabled:cursor-not-allowed disabled:opacity-40"
                                        style={{
                                            borderColor: theme.node.stroke,
                                            color: theme.node.muted,
                                        }}
                                    >
                                        {effectiveScope === "global" ? "所有画布" : "仅本画布"}
                                    </button>
                                    {item.reason ? (
                                        <span className="truncate opacity-60" title={item.reason}>
                                            {item.reason}
                                        </span>
                                    ) : null}
                                </div>
                            </div>
                        </div>
                    );
                })}
            </div>

            {error ? (
                <p role="alert" className="mt-1.5 mb-0 text-[11px] text-red-500">
                    {error}
                </p>
            ) : null}

            <div className="mt-2.5 flex items-center justify-end gap-2">
                <button
                    type="button"
                    disabled={busy}
                    onClick={() => onDismiss(candidates.map((item) => item.id))}
                    className="cursor-pointer rounded-md px-2 py-1 text-[11.5px] opacity-70 transition-opacity hover:opacity-100 disabled:cursor-not-allowed disabled:opacity-40"
                    style={{ color: theme.node.muted }}
                >
                    不用了
                </button>
                <button
                    type="button"
                    disabled={busy || pickedIds.length === 0}
                    onClick={handleConfirm}
                    className="inline-flex cursor-pointer items-center gap-1 rounded-md border px-2.5 py-1 text-[11.5px] font-medium transition-opacity hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-40"
                    style={{
                        borderColor: theme.node.activeStroke,
                        background: theme.node.activeStroke,
                        color: theme.node.panel,
                    }}
                >
                    <Check className="size-3" aria-hidden="true" />
                    <span>记住选中的</span>
                </button>
            </div>
        </div>
    );
}
