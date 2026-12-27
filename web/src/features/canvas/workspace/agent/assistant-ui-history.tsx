import { useEffect, useMemo, useState } from "react";
import { Button, Modal } from "antd";
import { Check, Pencil, Trash2, X } from "lucide-react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasAssistantSession } from "@/shared/types/canvas";
import { isSessionRunning, validateSessionTitle, type SessionCleanupFailure, type SessionCleanupFailureStage } from "./canvas-agent-session";

type RenameDraft = {
    sessionId: string;
    draft: string;
    error: string;
    saving: boolean;
};

type CanvasSessionHistoryProps = {
    sessions: CanvasAssistantSession[];
    activeSessionId: string | null;
    isRunning: boolean;
    checkedIds: string[];
    onCheckedIdsChange: (ids: string[]) => void;
    onSwitchSession: (sessionId: string) => void;
    onRenameSession: (sessionId: string, title: string) => Promise<void> | void;
    onDeleteSession: (sessionId: string) => void;
    onRequestBatchDelete: (ids: string[]) => void;
};

/** 历史会话列表：只处理当前模式下可见会话；支持行内重命名（确认/取消/空白与保存失败提示）和明确勾选批量删除。 */
export function CanvasSessionHistory({
    sessions,
    activeSessionId,
    isRunning,
    checkedIds,
    onCheckedIdsChange,
    onSwitchSession,
    onRenameSession,
    onDeleteSession,
    onRequestBatchDelete,
}: CanvasSessionHistoryProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const [editing, setEditing] = useState<RenameDraft | null>(null);
    const checkedSet = useMemo(() => new Set(checkedIds), [checkedIds]);
    const checkedSessions = useMemo(() => sessions.filter((session) => checkedSet.has(session.id)), [sessions, checkedSet]);
    const runningIds = useMemo(
        () => new Set(sessions.filter((session) => isSessionRunning(session, activeSessionId, isRunning)).map((session) => session.id)),
        [sessions, activeSessionId, isRunning],
    );
    const checkedRunningCount = checkedSessions.filter((session) => runningIds.has(session.id)).length;
    const allChecked = sessions.length > 0 && checkedSessions.length === sessions.length;

    useEffect(() => {
        if (editing && !sessions.some((session) => session.id === editing.sessionId)) setEditing(null);
    }, [sessions, editing]);

    const toggleAll = () => {
        onCheckedIdsChange(allChecked ? [] : sessions.map((session) => session.id));
    };

    const toggleOne = (sessionId: string, checked: boolean) => {
        const next = new Set(checkedSessions.map((session) => session.id));
        if (checked) next.add(sessionId);
        else next.delete(sessionId);
        onCheckedIdsChange(sessions.filter((session) => next.has(session.id)).map((session) => session.id));
    };

    const startRename = (session: CanvasAssistantSession) => {
        if (editing?.saving) return;
        setEditing({ sessionId: session.id, draft: session.title || "", error: "", saving: false });
    };

    const cancelRename = () => {
        if (editing?.saving) return;
        setEditing(null);
    };

    const commitRename = async () => {
        if (!editing || editing.saving) return;
        const validation = validateSessionTitle(editing.draft);
        if (!validation.ok) {
            setEditing({ ...editing, error: validation.message });
            return;
        }
        const target = sessions.find((session) => session.id === editing.sessionId);
        if (!target) {
            setEditing(null);
            return;
        }
        if (validation.title === target.title.trim()) {
            setEditing(null);
            return;
        }
        setEditing({ ...editing, saving: true, error: "" });
        try {
            await onRenameSession(editing.sessionId, validation.title);
            setEditing(null);
        } catch (error) {
            setEditing({
                ...editing,
                saving: false,
                error: error instanceof Error && error.message.trim() ? error.message : "会话标题保存失败",
            });
        }
    };

    return (
        <div className="flex min-h-0 flex-1 flex-col">
            <div
                className="flex flex-wrap items-center gap-2 border-b px-4 py-2 text-xs"
                style={{ borderColor: theme.node.stroke, color: theme.node.muted }}
            >
                <label className="flex cursor-pointer select-none items-center gap-1.5">
                    <input
                        type="checkbox"
                        checked={allChecked}
                        disabled={!sessions.length}
                        onChange={toggleAll}
                        aria-label="全选当前可见会话"
                        className="size-3.5 cursor-pointer"
                        style={{ accentColor: theme.node.activeStroke }}
                    />
                    <span>全选</span>
                </label>
                <span aria-live="polite">
                    已选 {checkedSessions.length} 个{checkedSessions.length && checkedRunningCount ? `（${checkedRunningCount} 个运行中）` : ""}
                </span>
                <button
                    type="button"
                    disabled={!checkedSessions.length}
                    onClick={() => onRequestBatchDelete(checkedSessions.map((session) => session.id))}
                    className="ml-auto inline-flex h-6 items-center rounded-md px-1.5 transition disabled:cursor-not-allowed disabled:opacity-40"
                    style={{ color: checkedSessions.length ? "#dc2626" : theme.node.muted }}
                    title="删除已勾选的可见会话"
                >
                    删除所选
                </button>
            </div>
            <div className="[scrollbar-gutter:stable] min-h-0 flex-1 overflow-y-auto px-4 py-3">
                {sessions.length ? (
                    <div className="space-y-1">
                        {sessions.map((session) => {
                            const active = activeSessionId === session.id;
                            const running = runningIds.has(session.id);
                            const checked = checkedSet.has(session.id);
                            const isEditing = editing?.sessionId === session.id;
                            const title = session.title || "新对话";
                            return (
                                <div
                                    key={session.id}
                                    data-session-id={session.id}
                                    className="group flex items-start gap-2 rounded-lg px-2 py-1.5 transition"
                                    style={{ background: active ? theme.node.fill : undefined, color: theme.node.text }}
                                >
                                    <input
                                        type="checkbox"
                                        checked={checked}
                                        onChange={(event) => toggleOne(session.id, event.target.checked)}
                                        aria-label={`选择会话 ${title}`}
                                        className="mt-1 size-3.5 shrink-0 cursor-pointer"
                                        style={{ accentColor: theme.node.activeStroke }}
                                    />
                                    {isEditing && editing ? (
                                        <div className="min-w-0 flex-1">
                                            <div className="flex items-center gap-1">
                                                <input
                                                    autoFocus
                                                    value={editing.draft}
                                                    disabled={editing.saving}
                                                    aria-label="会话标题"
                                                    onChange={(event) => setEditing({ ...editing, draft: event.target.value, error: "" })}
                                                    onKeyDown={(event) => {
                                                        if (event.key === "Enter") {
                                                            event.preventDefault();
                                                            void commitRename();
                                                        } else if (event.key === "Escape") {
                                                            event.preventDefault();
                                                            cancelRename();
                                                        }
                                                    }}
                                                    className="min-w-0 flex-1 rounded-md border px-2 py-1 text-sm outline-none"
                                                    style={{ background: theme.node.panel, borderColor: theme.node.stroke, color: theme.node.text }}
                                                />
                                                <button
                                                    type="button"
                                                    aria-label="确认重命名"
                                                    title="确认"
                                                    disabled={editing.saving}
                                                    onClick={() => void commitRename()}
                                                    className="inline-flex size-6 shrink-0 items-center justify-center rounded-md transition disabled:opacity-40"
                                                    style={{ color: theme.node.muted }}
                                                >
                                                    <Check className="size-3.5" />
                                                </button>
                                                <button
                                                    type="button"
                                                    aria-label="取消重命名"
                                                    title="取消"
                                                    disabled={editing.saving}
                                                    onClick={cancelRename}
                                                    className="inline-flex size-6 shrink-0 items-center justify-center rounded-md transition disabled:opacity-40"
                                                    style={{ color: theme.node.muted }}
                                                >
                                                    <X className="size-3.5" />
                                                </button>
                                            </div>
                                            {editing.error ? (
                                                <div role="alert" className="mt-1 text-xs" style={{ color: "#dc2626" }}>
                                                    {editing.error}
                                                </div>
                                            ) : null}
                                        </div>
                                    ) : (
                                        <>
                                            <button
                                                type="button"
                                                className="min-w-0 flex-1 truncate text-left text-sm"
                                                title={title}
                                                onClick={() => {
                                                    setEditing(null);
                                                    onSwitchSession(session.id);
                                                }}
                                            >
                                                {title}
                                            </button>
                                            {running ? (
                                                <span
                                                    className="shrink-0 rounded px-1.5 py-0.5 text-[10px]"
                                                    style={{ background: theme.node.panel, color: theme.node.label }}
                                                >
                                                    运行中
                                                </span>
                                            ) : null}
                                            <div className="flex shrink-0 items-center gap-0.5 opacity-60 transition group-hover:opacity-100 focus-within:opacity-100">
                                                <button
                                                    type="button"
                                                    aria-label={`重命名会话 ${title}`}
                                                    title="重命名会话"
                                                    onClick={() => startRename(session)}
                                                    className="inline-flex size-6 items-center justify-center rounded-md"
                                                    style={{ color: theme.node.muted }}
                                                >
                                                    <Pencil className="size-3.5" />
                                                </button>
                                                <button
                                                    type="button"
                                                    aria-label={`删除会话 ${title}`}
                                                    title="删除会话"
                                                    onClick={() => onDeleteSession(session.id)}
                                                    className="inline-flex size-6 items-center justify-center rounded-md"
                                                    style={{ color: theme.node.muted }}
                                                >
                                                    <Trash2 className="size-3.5" />
                                                </button>
                                            </div>
                                        </>
                                    )}
                                </div>
                            );
                        })}
                    </div>
                ) : (
                    <div className="py-8 text-center text-xs" style={{ color: theme.node.faint }}>
                        暂无历史会话
                    </div>
                )}
            </div>
        </div>
    );
}

const STAGE_LABELS: Record<SessionCleanupFailureStage, string> = {
    platform_delete: "平台会话清理",
    codex_archive: "Codex 线程归档",
};

type CanvasSessionDeleteModalProps = {
    open: boolean;
    sessions: CanvasAssistantSession[];
    activeSessionId: string | null;
    isRunning: boolean;
    failures: SessionCleanupFailure[];
    deleting: boolean;
    onCancel: () => void;
    onConfirm: () => void;
};

/** 批量/单条删除确认弹窗：确认前分别展示取消执行与删除历史的范围、运行状态及部分失败重试项。 */
export function CanvasSessionDeleteModal({
    open,
    sessions,
    activeSessionId,
    isRunning,
    failures,
    deleting,
    onCancel,
    onConfirm,
}: CanvasSessionDeleteModalProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const runningIds = useMemo(
        () => new Set(sessions.filter((session) => isSessionRunning(session, activeSessionId, isRunning)).map((session) => session.id)),
        [sessions, activeSessionId, isRunning],
    );
    const runningCount = runningIds.size;
    const canSubmit = sessions.length > 0 && !deleting;
    return (
        <Modal
            title={failures.length ? "重试删除失败会话？" : "删除会话历史？"}
            open={open}
            centered
            onCancel={deleting ? undefined : onCancel}
            maskClosable={!deleting}
            closable={!deleting}
            footer={[
                <Button key="cancel" onClick={onCancel} disabled={deleting}>
                    取消
                </Button>,
                <Button key="confirm" danger type="primary" loading={deleting} disabled={!canSubmit} onClick={onConfirm}>
                    {failures.length ? `重试失败项（${sessions.length}）` : `确认删除（${sessions.length}）`}
                </Button>,
            ]}
        >
            <div className="space-y-3 text-sm">
                <div>
                    <div className="mb-1 font-medium">删除范围（{sessions.length} 个已勾选会话）</div>
                    <ul className="list-disc space-y-1 pl-5 text-xs opacity-70">
                        {sessions.map((session) => (
                            <li key={session.id}>
                                {session.title || "新对话"}
                                {runningIds.has(session.id) ? "（运行中）" : ""}
                            </li>
                        ))}
                    </ul>
                </div>
                <div>
                    <div className="mb-1 font-medium">取消执行</div>
                    <p className="text-xs leading-5 opacity-70">
                        {runningCount > 0
                            ? `其中 ${runningCount} 个会话正在运行：确认后将先取消当前 Agent 执行并等待停止，再删除会话历史。已提交的生成任务与账单不会因此删除或自动退款，按任务既有规则处理。`
                            : "所选会话当前均未运行，不会取消任何正在执行的 Agent。"}
                    </p>
                </div>
                <div>
                    <div className="mb-1 font-medium">删除历史</div>
                    <p className="text-xs leading-5 opacity-70">
                        将删除所选会话的本地记录与平台 Agent 数据（Run、事件、Pi 快照、工具调用、工作记录、等待、权限、检查点及可清理审批/尝试）；独立长期记忆、已交付任务与真实账单保留。Codex 会话同时归档原线程；任一步失败会保留该项并允许重试。
                    </p>
                </div>
                {failures.length ? (
                    <div role="alert" className="rounded-md border px-3 py-2 text-xs" style={{ borderColor: theme.node.stroke }}>
                        <div className="mb-1 font-medium">以下会话未完成删除，可重试：</div>
                        <ul className="list-disc space-y-1 pl-5 opacity-70">
                            {failures.map((failure) => (
                                <li key={`${failure.sessionId}:${failure.stage}`}>
                                    {failure.title}：{STAGE_LABELS[failure.stage]}失败：{failure.message}
                                </li>
                            ))}
                        </ul>
                    </div>
                ) : null}
            </div>
        </Modal>
    );
}
