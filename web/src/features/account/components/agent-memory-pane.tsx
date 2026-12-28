import { useEffect, useMemo, useRef, useState } from "react";
import { App, Button, Input, Modal, Select, Typography } from "antd";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronDown, History, Pencil, Plus, RefreshCw, Trash2, Undo2 } from "lucide-react";

import {
    AGENT_MEMORY_MODE_LABELS,
    AGENT_MEMORY_SECTION_LABELS,
    agentMemoryQueryKey,
    agentMemoryRevisionsQueryKey,
    decideAgentMemoryRevision,
    fetchAgentMemory,
    fetchAgentMemoryRevisions,
    saveAgentMemory,
    undoAgentMemoryRevision,
    updateAgentMemoryMode,
    type AgentMemoryDocument,
    type AgentMemoryEntryInput,
    type AgentMemoryMode,
    type AgentMemoryRevision,
    type AgentMemorySection,
} from "@/shared/api/agent-memory";
import { ApiError, queryErrorMessage } from "@/shared/api/client";
import { cn } from "@/shared/lib/utils";

const MODE_OPTIONS: Array<{ value: AgentMemoryMode; label: string }> = [
    { value: "auto", label: AGENT_MEMORY_MODE_LABELS.auto },
    { value: "review", label: AGENT_MEMORY_MODE_LABELS.review },
    { value: "off", label: AGENT_MEMORY_MODE_LABELS.off },
];

function changeText(revision: AgentMemoryRevision) {
    return revision.changes
        .map((change) => {
            if (change.kind === "replace") return `${change.before || ""} → ${change.after || ""}`;
            return change.after || change.before || "";
        })
        .filter(Boolean)
        .slice(0, 4);
}

function RevisionMeta({ revision }: { revision: AgentMemoryRevision }) {
    const actorLabel =
        revision.actor === "agent"
            ? "Agent"
            : revision.actor === "user"
              ? "你"
              : revision.actor === "restore"
                ? "撤销恢复"
                : revision.actor;
    return (
        <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-2 text-xs">
                <span className="font-medium text-zinc-900 dark:text-zinc-100">{actorLabel}</span>
                {revision.status === "pending" ? <span className="text-amber-600 dark:text-amber-400">待确认</span> : null}
                {revision.status === "rejected" ? <span className="text-zinc-400">已拒绝</span> : null}
                {revision.restoredAt ? <span className="text-zinc-400">已撤销</span> : null}
                <span className="font-mono text-[11px] text-zinc-400">
                    {new Date(revision.createdAt).toLocaleString("zh-CN", { hour12: false })}
                </span>
            </div>
            {revision.summary ? <div className="mt-1 text-xs text-zinc-500 dark:text-zinc-400">{revision.summary}</div> : null}
            {changeText(revision).length ? (
                <ul className="mt-1.5 mb-0 space-y-0.5 pl-4 text-xs leading-5 text-zinc-600 dark:text-zinc-400">
                    {changeText(revision).map((line, index) => (
                        <li key={index} className="truncate">
                            {line}
                        </li>
                    ))}
                </ul>
            ) : null}
        </div>
    );
}

function toEntryInputs(entries: AgentMemoryDocument["entries"]): AgentMemoryEntryInput[] {
    return entries.map((entry) => ({ id: entry.id, section: entry.section, text: entry.text }));
}

function memoryEntriesEqual(a: AgentMemoryEntryInput[], b: AgentMemoryEntryInput[]): boolean {
    if (a.length !== b.length) return false;
    for (let i = 0; i < a.length; i += 1) {
        if ((a[i]?.id || "") !== (b[i]?.id || "")) return false;
        if (a[i]?.section !== b[i]?.section) return false;
        if (a[i]?.text !== b[i]?.text) return false;
    }
    return true;
}

export function AgentMemoryPane({ userId, active = true }: { userId: string; active?: boolean }) {
    const { message, modal } = App.useApp();
    const queryClient = useQueryClient();
    const docKey = useMemo(() => agentMemoryQueryKey(userId), [userId]);
    const revisionsKey = useMemo(() => agentMemoryRevisionsQueryKey(userId), [userId]);
    const [editing, setEditing] = useState(false);
    const [historyOpen, setHistoryOpen] = useState(false);
    const [draft, setDraft] = useState<AgentMemoryEntryInput[]>([]);
    const [draftDirty, setDraftDirty] = useState(false);
    const [draftBaseRevision, setDraftBaseRevision] = useState<number | null>(null);
    const syncedEntriesRef = useRef<AgentMemoryEntryInput[]>([]);
    const [saveError, setSaveError] = useState("");

    const docQuery = useQuery({
        queryKey: docKey,
        queryFn: ({ signal }) => fetchAgentMemory(signal),
        enabled: Boolean(userId) && active,
        retry: false,
    });
    const revisionsQuery = useQuery({
        queryKey: revisionsKey,
        queryFn: ({ signal }) => fetchAgentMemoryRevisions({ limit: 50 }, signal),
        enabled: Boolean(userId) && active,
        retry: false,
    });
    const doc = docQuery.data;
    const revisions = revisionsQuery.data?.revisions || [];
    const pending = revisions.filter((item) => item.status === "pending");

    useEffect(() => {
        if (!editing || !doc || draftDirty) return;
        const next = toEntryInputs(doc.entries);
        syncedEntriesRef.current = next;
        setDraft(next);
        setDraftBaseRevision(doc.revision);
    }, [doc, draftDirty, editing]);

    const updateDraft = (updater: (current: AgentMemoryEntryInput[]) => AgentMemoryEntryInput[]) => {
        setDraft((current) => {
            const next = updater(current);
            setDraftDirty(!memoryEntriesEqual(next, syncedEntriesRef.current));
            return next;
        });
    };

    const applyDocument = (next: AgentMemoryDocument) => {
        queryClient.setQueryData(docKey, next);
        void queryClient.invalidateQueries({ queryKey: revisionsKey });
    };

    const modeMutation = useMutation({
        mutationFn: (mode: AgentMemoryMode) => updateAgentMemoryMode(mode),
        onSuccess: (next) => {
            queryClient.setQueryData(docKey, next);
            message.success(next.mode === "off" ? "已关闭长期记忆" : "记忆模式已更新");
        },
        onError: (error) => message.error(queryErrorMessage(error, "更新记忆模式失败")),
    });

    const saveMutation = useMutation({
        mutationFn: async ({ expectedRevision, entries }: { expectedRevision: number; entries: AgentMemoryEntryInput[] }) =>
            saveAgentMemory({ expectedRevision, entries }),
        onSuccess: (next) => {
            applyDocument(next);
            setEditing(false);
            setDraftDirty(false);
            setDraftBaseRevision(null);
            setSaveError("");
            message.success("长期记忆已保存");
        },
        onError: (error) => {
            const text =
                error instanceof ApiError && error.status === 409
                    ? "长期记忆已被其他操作修改，请刷新后重新编辑"
                    : queryErrorMessage(error, "保存长期记忆失败");
            setSaveError(text);
            message.error(text);
        },
    });

    const undoMutation = useMutation({
        mutationFn: (revisionId: string) => undoAgentMemoryRevision(revisionId),
        onSuccess: (next) => {
            applyDocument(next);
            message.success("已撤销该次记忆修改");
        },
        onError: (error) => message.error(queryErrorMessage(error, "撤销失败")),
    });

    const decideMutation = useMutation({
        mutationFn: ({ revisionId, decision }: { revisionId: string; decision: "approve" | "reject" }) =>
            decideAgentMemoryRevision(revisionId, decision),
        onSuccess: (next, variables) => {
            applyDocument(next);
            message.success(variables.decision === "approve" ? "已采纳该记忆修改" : "已拒绝该记忆修改");
        },
        onError: (error) => message.error(queryErrorMessage(error, "处理待确认记忆失败")),
    });

    const removeEntry = (entryId: string, text: string) => {
        if (!doc) return;
        modal.confirm({
            title: "删除这条记忆？",
            content: text,
            okText: "删除",
            cancelText: "取消",
            okButtonProps: { danger: true },
            onOk: () =>
                saveMutation.mutateAsync({
                    expectedRevision: doc.revision,
                    entries: doc.entries
                        .filter((entry) => entry.id !== entryId)
                        .map((entry) => ({ id: entry.id, section: entry.section, text: entry.text })),
                }),
        });
    };

    const openEditor = (appendEmpty = false) => {
        if (!doc) return;
        const initial = toEntryInputs(doc.entries);
        syncedEntriesRef.current = initial;
        setDraft(appendEmpty && initial.length === 0 ? [{ section: "user", text: "" }] : initial);
        setDraftBaseRevision(doc.revision);
        setDraftDirty(false);
        setSaveError("");
        setEditing(true);
    };

    const refreshAll = () => {
        void docQuery.refetch();
        void revisionsQuery.refetch();
    };

    const usedPercent = doc ? Math.min(100, Math.round((doc.charCount * 100) / Math.max(1, doc.capacity))) : 0;
    const busy = modeMutation.isPending || saveMutation.isPending || undoMutation.isPending || decideMutation.isPending;

    if (docQuery.isPending) {
        return <div className="py-4 text-sm text-zinc-500">正在读取长期记忆…</div>;
    }
    if (docQuery.isError || !doc) {
        return (
            <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-red-200/70 bg-red-50/40 px-4 py-3 text-sm text-red-600 dark:border-red-900/50 dark:bg-red-950/20 dark:text-red-400">
                <span>{queryErrorMessage(docQuery.error, "读取长期记忆失败")}</span>
                <Button size="small" icon={<RefreshCw className="size-3.5" />} onClick={() => void docQuery.refetch()}>
                    重试
                </Button>
            </div>
        );
    }

    return (
        <div className="space-y-6">
            {/* 分组 1：记忆设置 */}
            <section>
                <div className="mb-2 px-1 text-xs font-medium text-zinc-500 dark:text-zinc-400">记忆设置</div>
                <div className="divide-y divide-zinc-200/60 overflow-hidden rounded-xl border border-zinc-200/75 bg-zinc-50/55 dark:divide-zinc-800/70 dark:border-zinc-800/80 dark:bg-zinc-900/45">
                    <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3">
                        <div className="min-w-0">
                            <div className="text-[13.5px] font-medium text-zinc-900 dark:text-zinc-100">记录方式</div>
                            <div className="mt-0.5 text-xs text-zinc-500 dark:text-zinc-400">
                                {doc.mode === "review"
                                    ? "Agent 的修改会先进入待确认列表，采纳后生效"
                                    : doc.mode === "off"
                                      ? "已关闭记忆，不注入也不记录新偏好"
                                      : "自动记住你的审美与习惯，跨对话持续生效"}
                            </div>
                        </div>
                        <Select
                            aria-label="长期记忆模式"
                            value={doc.mode}
                            disabled={busy}
                            options={MODE_OPTIONS}
                            suffixIcon={<ChevronDown className="size-3.5 text-zinc-400" />}
                            onChange={(value) => modeMutation.mutate(value as AgentMemoryMode)}
                            className="!w-36"
                        />
                    </div>

                    <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3">
                        <div className="flex min-w-[200px] flex-1 items-center gap-3">
                            <span className="shrink-0 text-[13.5px] font-medium text-zinc-900 dark:text-zinc-100">容量</span>
                            <div className="h-1.5 max-w-[160px] flex-1 overflow-hidden rounded-full bg-zinc-200/90 dark:bg-zinc-800">
                                <div
                                    className={cn(
                                        "h-full rounded-full transition-[width]",
                                        doc.charCount > 0 && "min-w-[6px]",
                                        usedPercent >= 90 ? "bg-red-500" : "bg-zinc-900 dark:bg-zinc-200",
                                    )}
                                    style={{ width: `${usedPercent}%` }}
                                />
                            </div>
                            <span className="shrink-0 font-mono text-xs tabular-nums text-zinc-500 dark:text-zinc-400">
                                {doc.charCount} / {doc.capacity} 字
                            </span>
                        </div>
                        <div className="flex shrink-0 items-center gap-2">
                            <button
                                type="button"
                                disabled={busy}
                                onClick={refreshAll}
                                aria-label="刷新"
                                title="刷新"
                                className="inline-flex size-8 items-center justify-center rounded-lg !text-zinc-400 transition-colors hover:!bg-zinc-200/60 hover:!text-zinc-900 disabled:opacity-40 dark:!text-zinc-500 dark:hover:!bg-zinc-800 dark:hover:!text-zinc-100"
                            >
                                <RefreshCw className="size-3.5" />
                            </button>
                            <button
                                type="button"
                                onClick={() => setHistoryOpen(true)}
                                className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-zinc-200 !bg-white px-3 text-xs font-medium !text-zinc-700 transition-colors hover:border-zinc-300 hover:!text-zinc-950 dark:border-zinc-700 dark:!bg-zinc-900 dark:!text-zinc-300"
                            >
                                <History className="size-3.5" />
                                <span>修改历史</span>
                            </button>
                            <button
                                type="button"
                                disabled={busy}
                                onClick={() => openEditor(false)}
                                className="inline-flex h-8 items-center gap-1.5 rounded-lg !bg-zinc-950 px-3 text-xs font-medium !text-white transition-colors hover:!bg-zinc-800 disabled:opacity-50 dark:!bg-zinc-50 dark:!text-zinc-950 dark:hover:!bg-zinc-200"
                            >
                                <Pencil className="size-3.5" />
                                <span>编辑记忆</span>
                            </button>
                        </div>
                    </div>
                </div>
            </section>

            {/* 待确认记忆修改 */}
            {pending.length ? (
                <section>
                    <div className="mb-2 flex items-center gap-2 px-1">
                        <span className="text-xs font-medium text-amber-700 dark:text-amber-400">待确认记忆修改</span>
                        <span className="font-mono text-[11px] tabular-nums text-amber-600 dark:text-amber-400">
                            {pending.length}
                        </span>
                    </div>
                    <div className="divide-y divide-amber-200/60 overflow-hidden rounded-xl border border-amber-200/80 bg-amber-50/35 dark:divide-amber-900/40 dark:border-amber-900/50 dark:bg-amber-950/15">
                        {pending.map((revision) => (
                            <div key={revision.id} className="flex flex-wrap items-start justify-between gap-3 px-4 py-3">
                                <RevisionMeta revision={revision} />
                                <div className="flex shrink-0 gap-2">
                                    <button
                                        type="button"
                                        disabled={busy}
                                        onClick={() => decideMutation.mutate({ revisionId: revision.id, decision: "approve" })}
                                        className="inline-flex h-7 items-center rounded-md !bg-zinc-950 px-3 text-xs font-medium !text-white transition-colors hover:!bg-zinc-800 disabled:opacity-50 dark:!bg-zinc-50 dark:!text-zinc-950"
                                    >
                                        采纳
                                    </button>
                                    <button
                                        type="button"
                                        disabled={busy}
                                        onClick={() => decideMutation.mutate({ revisionId: revision.id, decision: "reject" })}
                                        className="inline-flex h-7 items-center rounded-md border border-zinc-200 !bg-white px-3 text-xs font-medium !text-zinc-700 transition-colors hover:border-zinc-300 disabled:opacity-50 dark:border-zinc-800 dark:!bg-zinc-900 dark:!text-zinc-300"
                                    >
                                        拒绝
                                    </button>
                                </div>
                            </div>
                        ))}
                    </div>
                </section>
            ) : null}

            {/* 分组 2：记忆条目 */}
            <section>
                <div className="mb-2 flex items-center justify-between px-1">
                    <span className="text-xs font-medium text-zinc-500 dark:text-zinc-400">
                        记忆条目{doc.entries.length > 0 ? ` · ${doc.entries.length}` : ""}
                    </span>
                </div>
                <div className="divide-y divide-zinc-200/60 overflow-hidden rounded-xl border border-zinc-200/75 bg-zinc-50/55 dark:divide-zinc-800/70 dark:border-zinc-800/80 dark:bg-zinc-900/45">
                    {!doc.entries.length ? (
                        <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-5">
                            <div>
                                <div className="text-[13.5px] font-medium text-zinc-900 dark:text-zinc-100">还没有记录任何记忆</div>
                                <div className="mt-0.5 text-xs text-zinc-500 dark:text-zinc-400">
                                    在对话中告诉 Agent 你的偏好即可自动记住，或点击右侧手动添加
                                </div>
                            </div>
                            <button
                                type="button"
                                disabled={busy}
                                onClick={() => openEditor(true)}
                                className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg border border-zinc-200 !bg-white px-3 text-xs font-medium !text-zinc-700 transition-colors hover:border-zinc-300 hover:!text-zinc-950 dark:border-zinc-700 dark:!bg-zinc-900 dark:!text-zinc-300"
                            >
                                <Plus className="size-3.5" />
                                <span>添加记忆</span>
                            </button>
                        </div>
                    ) : (
                        doc.entries.map((entry) => (
                            <div
                                key={entry.id}
                                className="flex items-start gap-3 px-4 py-3 transition-colors hover:bg-white/70 dark:hover:bg-zinc-900/70"
                            >
                                <span className="mt-0.5 shrink-0 rounded-md bg-zinc-200/70 px-2 py-0.5 text-[11px] font-medium text-zinc-700 dark:bg-zinc-800 dark:text-zinc-300">
                                    {AGENT_MEMORY_SECTION_LABELS[entry.section] || entry.section}
                                </span>
                                <div className="min-w-0 flex-1 whitespace-pre-wrap break-words text-[13.5px] leading-6 text-zinc-800 dark:text-zinc-200">
                                    {entry.text}
                                </div>
                                <Button
                                    type="text"
                                    size="small"
                                    danger
                                    icon={<Trash2 className="size-3.5" />}
                                    disabled={busy}
                                    aria-label={`删除记忆 ${entry.id}`}
                                    onClick={() => removeEntry(entry.id, entry.text)}
                                />
                            </div>
                        ))
                    )}
                </div>
            </section>

            <Modal
                title="编辑长期记忆"
                open={editing}
                width={640}
                okText="保存"
                cancelText="取消"
                confirmLoading={saveMutation.isPending}
                onCancel={() => {
                    if (saveMutation.isPending) return;
                    setEditing(false);
                    setDraftDirty(false);
                    setDraftBaseRevision(null);
                }}
                onOk={() =>
                    saveMutation.mutate({
                        expectedRevision: draftBaseRevision ?? doc.revision,
                        entries: draft.filter((item) => item.text.trim()),
                    })
                }
            >
                <div className="flex flex-col gap-2.5 pt-2">
                    {saveError ? <Typography.Text type="danger">{saveError}</Typography.Text> : null}
                    <Typography.Text type="secondary" className="text-xs">
                        仅保存跨会话仍成立的偏好、约定和做法；单条不超过 400 字，不能填写链接、节点/任务 ID、密钥或试图改写规则的指令。
                    </Typography.Text>
                    {draft.map((entry, index) => (
                        <div key={entry.id || `new-${index}`} className="flex items-start gap-2">
                            <select
                                aria-label={`记忆分区 ${index + 1}`}
                                className="h-8 rounded-lg border border-zinc-300 bg-transparent px-2 text-xs dark:border-zinc-700"
                                value={entry.section}
                                onChange={(event) =>
                                    updateDraft((current) =>
                                        current.map((item, at) =>
                                            at === index ? { ...item, section: event.target.value as AgentMemorySection } : item,
                                        ),
                                    )
                                }
                            >
                                <option value="user">关于用户</option>
                                <option value="notes">工作笔记</option>
                            </select>
                            <Input.TextArea
                                aria-label={`记忆内容 ${index + 1}`}
                                autoSize={{ minRows: 1, maxRows: 4 }}
                                maxLength={400}
                                value={entry.text}
                                onChange={(event) =>
                                    updateDraft((current) =>
                                        current.map((item, at) => (at === index ? { ...item, text: event.target.value } : item)),
                                    )
                                }
                            />
                            <Button
                                type="text"
                                danger
                                icon={<Trash2 className="size-3.5" />}
                                aria-label={`移除条目 ${index + 1}`}
                                onClick={() => updateDraft((current) => current.filter((_, at) => at !== index))}
                            />
                        </div>
                    ))}
                    <Button
                        icon={<Plus className="size-3.5" />}
                        onClick={() => updateDraft((current) => [...current, { section: "user", text: "" }])}
                    >
                        添加一条
                    </Button>
                </div>
            </Modal>

            <Modal title="记忆修改历史" open={historyOpen} footer={null} width={640} onCancel={() => setHistoryOpen(false)}>
                <div className="max-h-[60vh] divide-y divide-zinc-100 overflow-y-auto pt-1 dark:divide-zinc-800/80">
                    {!revisions.length ? <div className="py-8 text-center text-xs text-zinc-500">暂无修改历史</div> : null}
                    {revisions.map((revision) => (
                        <div key={revision.id} className="flex items-start gap-3 py-3">
                            <RevisionMeta revision={revision} />
                            {revision.canUndo ? (
                                <Button
                                    size="small"
                                    icon={<Undo2 className="size-3.5" />}
                                    loading={undoMutation.isPending}
                                    onClick={() => undoMutation.mutate(revision.id)}
                                >
                                    撤销
                                </Button>
                            ) : null}
                        </div>
                    ))}
                </div>
            </Modal>
        </div>
    );
}
