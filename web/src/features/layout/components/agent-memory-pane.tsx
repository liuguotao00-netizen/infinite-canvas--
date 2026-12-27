import { useEffect, useMemo, useRef, useState } from "react";
import { App, Button, Empty, Flex, Input, Modal, Tag, Typography } from "antd";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { History, Pencil, Plus, RefreshCw, Trash2, Undo2 } from "lucide-react";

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

const MODE_OPTIONS: Array<{ value: AgentMemoryMode; label: string }> = [
    { value: "auto", label: AGENT_MEMORY_MODE_LABELS.auto },
    { value: "review", label: AGENT_MEMORY_MODE_LABELS.review },
    { value: "off", label: AGENT_MEMORY_MODE_LABELS.off },
];

function changeText(revision: AgentMemoryRevision) {
    return revision.changes.map((change) => {
        if (change.kind === "replace") return `${change.before || ""} → ${change.after || ""}`;
        return change.after || change.before || "";
    }).filter(Boolean).slice(0, 4);
}

function RevisionMeta({ revision }: { revision: AgentMemoryRevision }) {
    const actorLabel = revision.actor === "agent" ? "Agent" : revision.actor === "user" ? "你" : revision.actor === "restore" ? "撤销恢复" : revision.actor;
    return (
        <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-2 text-xs">
                <span className="font-medium text-zinc-800 dark:text-zinc-100">{actorLabel}</span>
                {revision.status === "pending" ? <Tag color="gold">待确认</Tag> : null}
                {revision.status === "rejected" ? <Tag>已拒绝</Tag> : null}
                {revision.restoredAt ? <Tag>已撤销</Tag> : null}
                <span className="text-zinc-400">{new Date(revision.createdAt).toLocaleString("zh-CN", { hour12: false })}</span>
            </div>
            {revision.summary ? <div className="mt-0.5 text-xs text-zinc-500">{revision.summary}</div> : null}
            {changeText(revision).length ? (
                <ul className="mt-1 space-y-0.5 text-[11px] leading-4 text-zinc-500">
                    {changeText(revision).map((line, index) => <li key={index} className="truncate">{line}</li>)}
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

    const docQuery = useQuery({ queryKey: docKey, queryFn: ({ signal }) => fetchAgentMemory(signal), enabled: Boolean(userId) && active, retry: false });
    const revisionsQuery = useQuery({ queryKey: revisionsKey, queryFn: ({ signal }) => fetchAgentMemoryRevisions({ limit: 50 }, signal), enabled: Boolean(userId) && active, retry: false });
    const doc = docQuery.data;
    const revisions = revisionsQuery.data?.revisions || [];
    const pending = revisions.filter((item) => item.status === "pending");

    // 仅在弹窗打开且草稿未产生本地修改（!draftDirty）时从服务端同步，避免后台 refetch 静默覆写用户草稿。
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
        mutationFn: async ({ expectedRevision, entries }: { expectedRevision: number; entries: AgentMemoryEntryInput[] }) => saveAgentMemory({ expectedRevision, entries }),
        onSuccess: (next) => {
            applyDocument(next);
            setEditing(false);
            setDraftDirty(false);
            setDraftBaseRevision(null);
            setSaveError("");
            message.success("长期记忆已保存");
        },
        onError: (error) => {
            const text = error instanceof ApiError && error.status === 409 ? "长期记忆已被其他操作修改，请刷新后重新编辑" : queryErrorMessage(error, "保存长期记忆失败");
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
        mutationFn: ({ revisionId, decision }: { revisionId: string; decision: "approve" | "reject" }) => decideAgentMemoryRevision(revisionId, decision),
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
            onOk: () => saveMutation.mutateAsync({ expectedRevision: doc.revision, entries: doc.entries.filter((entry) => entry.id !== entryId).map((entry) => ({ id: entry.id, section: entry.section, text: entry.text })) }),
        });
    };

    const refreshAll = () => {
        void docQuery.refetch();
        void revisionsQuery.refetch();
    };

    const usedPercent = doc ? Math.min(100, Math.round((doc.charCount * 100) / Math.max(1, doc.capacity))) : 0;
    const busy = modeMutation.isPending || saveMutation.isPending || undoMutation.isPending || decideMutation.isPending;

    if (docQuery.isPending) {
        return <div className="text-sm text-zinc-500">正在读取长期记忆…</div>;
    }
    if (docQuery.isError || !doc) {
        return (
            <Flex vertical gap={8} align="flex-start" className="rounded-xl border border-zinc-200 p-4 dark:border-zinc-800">
                <Typography.Text type="danger">{queryErrorMessage(docQuery.error, "读取长期记忆失败")}</Typography.Text>
                <Button size="small" icon={<RefreshCw className="size-3.5" />} onClick={() => void docQuery.refetch()}>重试</Button>
            </Flex>
        );
    }

    return (
        <div className="flex flex-col gap-4">
            <div className="rounded-xl border border-zinc-200 p-4 dark:border-zinc-800">
                <div className="flex flex-wrap items-start justify-between gap-3">
                    <div>
                        <div className="text-sm font-semibold text-zinc-900 dark:text-zinc-100">长期记忆</div>
                        <div className="mt-1 text-xs leading-5 text-zinc-500">
                            记忆仅属于当前账号，作为数据消息注入 Agent，不构成权限、预算或工具授权。每轮开始时冻结快照，写入或修改在下一轮生效。
                        </div>
                    </div>
                    <div role="group" aria-label="长期记忆模式" className="flex flex-wrap gap-1">
                        {MODE_OPTIONS.map((option) => (
                            <Button
                                key={option.value}
                                size="small"
                                type={doc.mode === option.value ? "primary" : "default"}
                                aria-pressed={doc.mode === option.value}
                                disabled={busy}
                                onClick={() => modeMutation.mutate(option.value)}
                            >
                                {option.label}
                            </Button>
                        ))}
                    </div>
                </div>
                <div className="mt-3 flex flex-wrap items-center gap-3">
                    <div className="h-1.5 min-w-32 flex-1 overflow-hidden rounded-full bg-zinc-200 dark:bg-zinc-800">
                        <div className={`h-full rounded-full transition-all ${usedPercent >= 90 ? "bg-red-500" : "bg-zinc-500 dark:bg-zinc-300"}`} style={{ width: `${usedPercent}%` }} />
                    </div>
                    <span className="text-xs tabular-nums text-zinc-500">{doc.charCount} / {doc.capacity} 字 · 版本 v{doc.revision}</span>
                    <Button size="small" icon={<RefreshCw className="size-3.5" />} disabled={busy} onClick={refreshAll}>刷新</Button>
                    <Button size="small" icon={<History className="size-3.5" />} onClick={() => setHistoryOpen(true)}>修改历史</Button>
                    <Button
                        size="small"
                        type="primary"
                        icon={<Pencil className="size-3.5" />}
                        disabled={busy}
                        onClick={() => {
                            const initial = toEntryInputs(doc.entries);
                            syncedEntriesRef.current = initial;
                            setDraft(initial);
                            setDraftBaseRevision(doc.revision);
                            setDraftDirty(false);
                            setSaveError("");
                            setEditing(true);
                        }}
                    >
                        编辑记忆
                    </Button>
                </div>
                {doc.mode === "review" ? <div className="mt-2 text-xs text-amber-600 dark:text-amber-400">当前为“写入前确认”模式：Agent 的修改会先进入待确认列表，不会直接生效。</div> : null}
                {doc.mode === "off" ? <div className="mt-2 text-xs text-zinc-500">当前已关闭长期记忆：不注入记忆快照，也不向 Agent 暴露 memory_update / memory_search。</div> : null}
            </div>

            {pending.length ? (
                <div className="rounded-xl border border-amber-300/60 p-4 dark:border-amber-500/40">
                    <div className="mb-2 text-sm font-semibold text-zinc-900 dark:text-zinc-100">待确认记忆修改 <Tag color="gold">{pending.length}</Tag></div>
                    <div className="flex flex-col gap-2">
                        {pending.map((revision) => (
                            <div key={revision.id} className="flex items-start gap-2 rounded-lg bg-zinc-50 p-2 dark:bg-zinc-900">
                                <RevisionMeta revision={revision} />
                                <div className="flex shrink-0 gap-1">
                                    <Button size="small" type="primary" loading={busy} onClick={() => decideMutation.mutate({ revisionId: revision.id, decision: "approve" })}>采纳</Button>
                                    <Button size="small" loading={busy} onClick={() => decideMutation.mutate({ revisionId: revision.id, decision: "reject" })}>拒绝</Button>
                                </div>
                            </div>
                        ))}
                    </div>
                </div>
            ) : null}

            <div className="rounded-xl border border-zinc-200 p-4 dark:border-zinc-800">
                <div className="mb-2 text-sm font-semibold text-zinc-900 dark:text-zinc-100">记忆条目</div>
                {!doc.entries.length ? (
                    <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="还没有长期记忆。你可以在聊天中让 Agent 记住偏好，也可以手动添加。" />
                ) : (
                    <div className="flex flex-col gap-1.5">
                        {doc.entries.map((entry) => (
                            <div key={entry.id} className="flex items-start gap-2 rounded-lg border border-zinc-200 px-3 py-2 dark:border-zinc-800">
                                <Tag className="!mt-0.5 shrink-0">{AGENT_MEMORY_SECTION_LABELS[entry.section] || entry.section}</Tag>
                                <div className="min-w-0 flex-1 whitespace-pre-wrap break-words text-sm text-zinc-700 dark:text-zinc-300">{entry.text}</div>
                                <Button type="text" size="small" danger icon={<Trash2 className="size-3.5" />} disabled={busy} aria-label={`删除记忆 ${entry.id}`} onClick={() => removeEntry(entry.id, entry.text)} />
                            </div>
                        ))}
                    </div>
                )}
            </div>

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
                onOk={() => saveMutation.mutate({ expectedRevision: draftBaseRevision ?? doc.revision, entries: draft.filter((item) => item.text.trim()) })}
            >
                <div className="flex flex-col gap-2 pt-2">
                    {saveError ? <Typography.Text type="danger">{saveError}</Typography.Text> : null}
                    <Typography.Text type="secondary" className="text-xs">仅保存跨会话仍成立的偏好、约定和做法；单条不超过 400 字，不能填写链接、节点/任务 ID、密钥或试图改写规则的指令。</Typography.Text>
                    {draft.map((entry, index) => (
                        <div key={entry.id || `new-${index}`} className="flex items-start gap-2">
                            <select
                                aria-label={`记忆分区 ${index + 1}`}
                                className="h-8 rounded-md border border-zinc-300 bg-transparent px-2 text-xs dark:border-zinc-700"
                                value={entry.section}
                                onChange={(event) => updateDraft((current) => current.map((item, at) => at === index ? { ...item, section: event.target.value as AgentMemorySection } : item))}
                            >
                                <option value="user">关于用户</option>
                                <option value="notes">工作笔记</option>
                            </select>
                            <Input.TextArea
                                aria-label={`记忆内容 ${index + 1}`}
                                autoSize={{ minRows: 1, maxRows: 4 }}
                                maxLength={400}
                                value={entry.text}
                                onChange={(event) => updateDraft((current) => current.map((item, at) => at === index ? { ...item, text: event.target.value } : item))}
                            />
                            <Button type="text" danger icon={<Trash2 className="size-3.5" />} aria-label={`移除条目 ${index + 1}`} onClick={() => updateDraft((current) => current.filter((_, at) => at !== index))} />
                        </div>
                    ))}
                    <Button icon={<Plus className="size-3.5" />} onClick={() => updateDraft((current) => [...current, { section: "user", text: "" }])}>添加一条</Button>
                </div>
            </Modal>

            <Modal title="记忆修改历史" open={historyOpen} footer={null} width={640} onCancel={() => setHistoryOpen(false)}>
                <div className="max-h-[60vh] space-y-2 overflow-y-auto pt-2">
                    {!revisions.length ? <div className="py-6 text-center text-xs text-zinc-500">暂无修改历史</div> : null}
                    {revisions.map((revision) => (
                        <div key={revision.id} className="flex items-start gap-2 rounded-lg border border-zinc-200 p-3 dark:border-zinc-800">
                            <RevisionMeta revision={revision} />
                            {revision.canUndo ? (
                                <Button size="small" icon={<Undo2 className="size-3.5" />} loading={undoMutation.isPending} onClick={() => undoMutation.mutate(revision.id)}>撤销</Button>
                            ) : null}
                        </div>
                    ))}
                </div>
            </Modal>
        </div>
    );
}
