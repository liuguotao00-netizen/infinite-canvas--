import { useEffect, useMemo, useState } from "react";
import { createPortal } from "react-dom";
import { BookOpen, Check, FileText, Pencil, Plus, Trash2, X } from "lucide-react";
import { App, Spin, message as staticMessage } from "antd";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useKnowledgeStore } from "@/shared/stores/use-knowledge-store";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { KnowledgeEntryItem } from "@/shared/types/knowledge";
import { knowledgeDomainDotColor } from "@/features/canvas/lib/canvas-knowledge-meta";

type CanvasKnowledgeLibraryModalProps = {
    open: boolean;
    projectId: string;
    onClose: () => void;
};

/**
 * 「我的知识库」居中双栏弹窗（方案 A 改弹窗 · 左列表右详情）：
 * - 左列展示当前账号全部私有知识集，支持新建与删除；
 * - 右列展示选中知识集详情，顶部支持「挂载到当前画布 / 已挂载到画布」与挂载弹层实时同步；
 * - 中间条目列表支持就地编辑与删除；
 * - 底部支持单行回车快速添加规则，并可切换「粘贴 Markdown 批量拆条」。
 */
export function CanvasKnowledgeLibraryModal({
    open,
    projectId,
    onClose,
}: CanvasKnowledgeLibraryModalProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const isDark = colorTheme === "dark";
    const userSources = useKnowledgeStore((state) => state.userSources);
    const entriesBySource = useKnowledgeStore((state) => state.entriesBySource);
    const mountPrefs = useKnowledgeStore((state) => state.mountPrefs);
    const loadingEntriesSourceId = useKnowledgeStore((state) => state.loadingEntriesSourceId);
    const loadSources = useKnowledgeStore((state) => state.loadSources);
    const loadEntries = useKnowledgeStore((state) => state.loadEntries);
    const createSource = useKnowledgeStore((state) => state.createSource);
    const deleteSource = useKnowledgeStore((state) => state.deleteSource);
    const createEntries = useKnowledgeStore((state) => state.createEntries);
    const updateEntry = useKnowledgeStore((state) => state.updateEntry);
    const deleteEntry = useKnowledgeStore((state) => state.deleteEntry);
    const togglePinnedSource = useKnowledgeStore((state) => state.togglePinnedSource);
    const app = App.useApp();
    const message = app.message && typeof app.message.error === "function" ? app.message : staticMessage;

    const [selectedSourceId, setSelectedSourceId] = useState<string | null>(null);
    const [creatingSource, setCreatingSource] = useState(false);
    const [newSourceName, setNewSourceName] = useState("");
    const [newSourceDesc, setNewSourceDesc] = useState("");
    const [newSourceDomain, setNewSourceDomain] = useState("");
    const [savingSource, setSavingSource] = useState(false);

    const [inputMode, setInputMode] = useState<"single" | "markdown">("single");
    const [quickRuleText, setQuickRuleText] = useState("");
    const [markdownText, setMarkdownText] = useState("");
    const [submittingEntry, setSubmittingEntry] = useState(false);

    const [editingEntryId, setEditingEntryId] = useState<string | null>(null);
    const [editTitle, setEditTitle] = useState("");
    const [editContent, setEditContent] = useState("");
    const [savingEdit, setSavingEdit] = useState(false);

    const [confirmDeleteSourceId, setConfirmDeleteSourceId] = useState<string | null>(null);

    const pref = mountPrefs[projectId] ?? { autoSystem: true, preset: "auto" as const, pinnedSourceIds: [] };
    const pinnedSet = useMemo(() => new Set(pref.pinnedSourceIds), [pref.pinnedSourceIds]);

    const currentSource = useMemo(() => {
        if (!userSources.length) return null;
        return userSources.find((item) => item.id === selectedSourceId) ?? userSources[0] ?? null;
    }, [selectedSourceId, userSources]);

    const currentEntries = useMemo<KnowledgeEntryItem[]>(
        () => (currentSource ? entriesBySource[currentSource.id] ?? [] : []),
        [currentSource, entriesBySource],
    );

    useEffect(() => {
        if (!open) return;
        void loadSources().catch((error) => {
            message.error(error instanceof Error ? error.message : "知识库加载失败");
        });
    }, [loadSources, message, open]);

    useEffect(() => {
        if (!open) return;
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.key === "Escape") onClose();
        };
        window.addEventListener("keydown", onKeyDown);
        return () => window.removeEventListener("keydown", onKeyDown);
    }, [onClose, open]);

    useEffect(() => {
        if (!open || !currentSource) return;
        if (entriesBySource[currentSource.id] !== undefined) return;
        void loadEntries(currentSource.id).catch((error) => {
            message.error(error instanceof Error ? error.message : "加载知识条目失败");
        });
    }, [currentSource, entriesBySource, loadEntries, message, open]);

    useEffect(() => {
        setEditingEntryId(null);
        setConfirmDeleteSourceId(null);
    }, [currentSource?.id, open]);

    if (!open) return null;

    const borderColor = isDark ? "rgba(255, 255, 255, 0.095)" : "rgba(24, 24, 27, 0.085)";
    const borderHi = isDark ? "rgba(255, 255, 255, 0.18)" : "rgba(24, 24, 27, 0.16)";
    const panelSolidBg = isDark ? "#18181b" : "#ffffff";
    const surfaceBg = isDark ? "rgba(255, 255, 255, 0.042)" : "rgba(24, 24, 27, 0.036)";
    const hoverBg = isDark ? "rgba(255, 255, 255, 0.07)" : "rgba(24, 24, 27, 0.055)";
    const accentBg = isDark ? "#f4f4f5" : "#18181b";
    const accentFg = isDark ? "#111113" : "#ffffff";
    const backdropBg = isDark ? "rgba(0, 0, 0, 0.56)" : "rgba(15, 23, 42, 0.24)";
    const modalShadow = isDark
        ? "0 32px 84px rgba(0, 0, 0, 0.72), 0 0 0 1px rgba(255, 255, 255, 0.1)"
        : "0 28px 70px rgba(15, 23, 42, 0.20), 0 4px 16px rgba(15, 23, 42, 0.08)";

    const handleCreateSource = async () => {
        const name = newSourceName.trim();
        if (!name || savingSource) return;
        setSavingSource(true);
        try {
            const created = await createSource({
                name,
                description: newSourceDesc.trim() || undefined,
                domain: newSourceDomain.trim() || undefined,
            });
            setSelectedSourceId(created.id);
            setCreatingSource(false);
            setNewSourceName("");
            setNewSourceDesc("");
            setNewSourceDomain("");
            message.success("已新建知识库");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "新建知识库失败");
        } finally {
            setSavingSource(false);
        }
    };

    const handleDeleteSource = async (id: string) => {
        try {
            await deleteSource(id);
            setConfirmDeleteSourceId(null);
            if (selectedSourceId === id) setSelectedSourceId(null);
            message.success("已删除知识库");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "删除知识库失败");
        }
    };

    const handleQuickAddEntry = async () => {
        if (!currentSource || submittingEntry) return;
        const text = quickRuleText.trim();
        if (!text) return;
        setSubmittingEntry(true);
        try {
            await createEntries(currentSource.id, { content: text });
            setQuickRuleText("");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "添加条目失败");
        } finally {
            setSubmittingEntry(false);
        }
    };

    const handleMarkdownBatchImport = async () => {
        if (!currentSource || submittingEntry) return;
        const text = markdownText.trim();
        if (!text) return;
        setSubmittingEntry(true);
        try {
            const created = await createEntries(currentSource.id, { markdownText: text });
            setMarkdownText("");
            setInputMode("single");
            message.success(`已拆分导入 ${created.length} 条规范`);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "批量导入失败");
        } finally {
            setSubmittingEntry(false);
        }
    };

    const startEditEntry = (entry: KnowledgeEntryItem) => {
        setEditingEntryId(entry.id);
        setEditTitle(entry.title);
        setEditContent(entry.guidance || entry.summary || "");
    };

    const saveEditEntry = async () => {
        if (!currentSource || !editingEntryId || savingEdit) return;
        const content = editContent.trim();
        if (!content) return;
        setSavingEdit(true);
        try {
            await updateEntry(currentSource.id, editingEntryId, {
                title: editTitle.trim() || undefined,
                content,
            });
            setEditingEntryId(null);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存条目失败");
        } finally {
            setSavingEdit(false);
        }
    };

    const handleDeleteEntry = async (entryId: string) => {
        if (!currentSource) return;
        try {
            await deleteEntry(currentSource.id, entryId);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "删除条目失败");
        }
    };

    const isCurrentMounted = currentSource ? pinnedSet.has(currentSource.id) : false;
    const isLoadingEntries = Boolean(currentSource && loadingEntriesSourceId === currentSource.id);

    return createPortal(
        <div
            data-canvas-no-zoom
            data-canvas-knowledge-library-modal="true"
            className="fixed inset-0 z-[1350] flex items-center justify-center p-6 backdrop-blur-[6px]"
            style={{ background: backdropBg }}
            onPointerDown={(event) => event.stopPropagation()}
            onWheelCapture={(event) => event.stopPropagation()}
            onClick={(event) => {
                if (event.target === event.currentTarget) onClose();
            }}
        >
            <div
                role="dialog"
                aria-modal="true"
                aria-label="我的知识库"
                className="flex max-h-[min(640px,calc(100vh-48px))] w-[min(700px,100%)] flex-col overflow-hidden rounded-[18px] border"
                style={{
                    background: panelSolidBg,
                    borderColor,
                    boxShadow: modalShadow,
                    color: theme.node.text,
                }}
            >
                {/* 顶栏 */}
                <div
                    className="flex h-12 shrink-0 items-center justify-between border-b px-4"
                    style={{ borderColor }}
                >
                    <div className="flex items-center gap-2">
                        <span className="text-[13.5px] font-semibold">我的知识库</span>
                        <span className="text-[11.5px]" style={{ color: theme.node.faint }}>
                            共 {userSources.length} 份
                        </span>
                    </div>
                    <div className="flex items-center gap-1.5">
                        <button
                            type="button"
                            className="inline-flex h-[27px] cursor-pointer items-center gap-1 rounded-[8px] px-2.5 text-[11.5px] font-medium transition-opacity hover:opacity-90"
                            style={{ background: accentBg, color: accentFg }}
                            onClick={() => setCreatingSource((current) => !current)}
                        >
                            <Plus className="size-3.5" />
                            <span>新建</span>
                        </button>
                        <button
                            type="button"
                            aria-label="关闭知识库弹窗"
                            className="grid size-[26px] cursor-pointer place-items-center rounded-[7px] transition-colors"
                            style={{ color: theme.node.faint }}
                            onMouseEnter={(event) => { event.currentTarget.style.background = hoverBg; }}
                            onMouseLeave={(event) => { event.currentTarget.style.background = "transparent"; }}
                            onClick={onClose}
                        >
                            <X className="size-4" />
                        </button>
                    </div>
                </div>

                {/* 内联新建知识库表单条 */}
                {creatingSource ? (
                    <div
                        className="flex flex-wrap items-center gap-2 border-b px-4 py-2.5"
                        style={{ borderColor, background: surfaceBg }}
                    >
                        <input
                            type="text"
                            placeholder="知识库名称（如：声学品牌 VI 手册）"
                            value={newSourceName}
                            onChange={(event) => setNewSourceName(event.target.value)}
                            onKeyDown={(event) => {
                                if (event.key === "Enter") void handleCreateSource();
                            }}
                            className="h-7 min-w-[180px] flex-1 rounded-[7px] border px-2.5 text-xs outline-none"
                            style={{ background: panelSolidBg, borderColor: borderHi, color: theme.node.text }}
                        />
                        <input
                            type="text"
                            placeholder="领域（可选）"
                            value={newSourceDomain}
                            onChange={(event) => setNewSourceDomain(event.target.value)}
                            className="h-7 w-[110px] rounded-[7px] border px-2 text-xs outline-none"
                            style={{ background: panelSolidBg, borderColor, color: theme.node.text }}
                        />
                        <input
                            type="text"
                            placeholder="简短说明（可选）"
                            value={newSourceDesc}
                            onChange={(event) => setNewSourceDesc(event.target.value)}
                            className="h-7 min-w-[140px] flex-1 rounded-[7px] border px-2 text-xs outline-none"
                            style={{ background: panelSolidBg, borderColor, color: theme.node.text }}
                        />
                        <button
                            type="button"
                            disabled={!newSourceName.trim() || savingSource}
                            className="inline-flex h-7 cursor-pointer items-center rounded-[7px] px-3 text-xs font-medium disabled:cursor-not-allowed disabled:opacity-40"
                            style={{ background: accentBg, color: accentFg }}
                            onClick={() => void handleCreateSource()}
                        >
                            {savingSource ? "创建中…" : "创建"}
                        </button>
                        <button
                            type="button"
                            className="inline-flex h-7 cursor-pointer items-center rounded-[7px] px-2 text-xs"
                            style={{ color: theme.node.muted }}
                            onClick={() => setCreatingSource(false)}
                        >
                            取消
                        </button>
                    </div>
                ) : null}

                {/* 主体双栏 */}
                <div className="grid min-h-[380px] flex-1 grid-cols-1 overflow-hidden sm:grid-cols-[224px_minmax(0,1fr)]">
                    {/* 左列：知识集列表 */}
                    <div
                        className="flex flex-col gap-1 overflow-y-auto border-b p-2.5 sm:border-b-0 sm:border-r"
                        style={{ borderColor, background: surfaceBg }}
                    >
                        {userSources.length ? (
                            userSources.map((source) => {
                                const active = currentSource?.id === source.id;
                                const mounted = pinnedSet.has(source.id);
                                const confirmingDelete = confirmDeleteSourceId === source.id;
                                return (
                                    <div
                                        key={source.id}
                                        className="group flex items-center gap-1 rounded-[9px] pr-1 transition-colors"
                                        style={
                                            active
                                                ? {
                                                      background: panelSolidBg,
                                                      boxShadow: isDark
                                                          ? "0 1px 2px rgba(0,0,0,0.28)"
                                                          : "0 1px 2px rgba(0,0,0,0.06)",
                                                  }
                                                : undefined
                                        }
                                    >
                                        <button
                                            type="button"
                                            className="flex min-w-0 flex-1 cursor-pointer items-center gap-2 px-2.5 py-2 text-left"
                                            onClick={() => setSelectedSourceId(source.id)}
                                        >
                                            <span
                                                className="size-1.5 shrink-0 rounded-full"
                                                style={{ background: knowledgeDomainDotColor(source.domain, source.scope, isDark) }}
                                            />
                                            <span className="min-w-0 flex-1">
                                                <span className="block truncate text-[12.5px] font-medium leading-4" style={{ color: theme.node.text }}>
                                                    {source.name}
                                                </span>
                                                <span className="mt-0.5 block truncate text-[11px] leading-4" style={{ color: theme.node.muted }}>
                                                    {source.entryCount} 条{mounted ? " · 已挂载" : ""}
                                                </span>
                                            </span>
                                        </button>
                                        {confirmingDelete ? (
                                            <span className="flex shrink-0 items-center gap-1 pr-1">
                                                <button
                                                    type="button"
                                                    className="cursor-pointer rounded px-1.5 py-0.5 text-[10.5px] font-medium text-red-500 hover:bg-red-500/10"
                                                    onClick={() => void handleDeleteSource(source.id)}
                                                >
                                                    确认
                                                </button>
                                                <button
                                                    type="button"
                                                    className="cursor-pointer rounded px-1 py-0.5 text-[10.5px]"
                                                    style={{ color: theme.node.muted }}
                                                    onClick={() => setConfirmDeleteSourceId(null)}
                                                >
                                                    取消
                                                </button>
                                            </span>
                                        ) : (
                                            <button
                                                type="button"
                                                aria-label={`删除知识库 ${source.name}`}
                                                className="grid size-6 shrink-0 cursor-pointer place-items-center rounded-md opacity-0 transition-opacity hover:text-red-500 focus-visible:opacity-100 group-hover:opacity-100"
                                                style={{ color: theme.node.faint }}
                                                onClick={() => setConfirmDeleteSourceId(source.id)}
                                            >
                                                <Trash2 className="size-3.5" />
                                            </button>
                                        )}
                                    </div>
                                );
                            })
                        ) : (
                            <div className="flex flex-1 flex-col items-center justify-center gap-2 px-3 py-8 text-center">
                                <BookOpen className="size-5 opacity-40" />
                                <div className="text-xs" style={{ color: theme.node.muted }}>
                                    还没有私有知识库
                                </div>
                                <button
                                    type="button"
                                    className="inline-flex h-7 cursor-pointer items-center gap-1 rounded-[7px] border px-2.5 text-xs font-medium"
                                    style={{ borderColor: borderHi, color: theme.node.text }}
                                    onClick={() => setCreatingSource(true)}
                                >
                                    <Plus className="size-3" />
                                    <span>新建知识库</span>
                                </button>
                            </div>
                        )}
                    </div>

                    {/* 右列：当前知识集详情 */}
                    <div className="flex min-h-0 flex-col p-4">
                        {currentSource ? (
                            <>
                                {/* 顶部标题与挂载切换 */}
                                <div className="flex items-start justify-between gap-3 pb-3">
                                    <div className="min-w-0">
                                        <div className="truncate text-sm font-semibold">{currentSource.name}</div>
                                        <div className="mt-0.5 text-[11.5px]" style={{ color: theme.node.muted }}>
                                            {currentSource.domain || "自定义"} · {currentEntries.length || currentSource.entryCount} 条规则
                                            {currentSource.description ? ` · ${currentSource.description}` : ""}
                                        </div>
                                    </div>
                                    <button
                                        type="button"
                                        aria-pressed={isCurrentMounted}
                                        className="inline-flex h-[27px] shrink-0 cursor-pointer items-center gap-1 rounded-[8px] border px-2.5 text-[11.5px] font-medium transition-colors"
                                        style={
                                            isCurrentMounted
                                                ? { background: accentBg, borderColor: accentBg, color: accentFg }
                                                : { background: surfaceBg, borderColor: borderHi, color: theme.node.text }
                                        }
                                        onClick={() => togglePinnedSource(projectId, currentSource.id)}
                                    >
                                        {isCurrentMounted ? <Check className="size-3" /> : null}
                                        <span>{isCurrentMounted ? "已挂载到画布" : "挂载到当前画布"}</span>
                                    </button>
                                </div>

                                {/* 条目列表 */}
                                <div className="min-h-0 flex-1 overflow-y-auto pr-1">
                                    <Spin spinning={isLoadingEntries} size="small">
                                        {currentEntries.length ? (
                                            <div className="flex flex-col">
                                                {currentEntries.map((entry, idx) => {
                                                    const editing = editingEntryId === entry.id;
                                                    return (
                                                        <div
                                                            key={entry.id}
                                                            className="group py-2.5"
                                                            style={{
                                                                borderBottom: idx === currentEntries.length - 1 ? "none" : `1px solid ${borderColor}`,
                                                            }}
                                                        >
                                                            {editing ? (
                                                                <div className="flex flex-col gap-2">
                                                                    <input
                                                                        type="text"
                                                                        aria-label="编辑条目标题"
                                                                        value={editTitle}
                                                                        onChange={(event) => setEditTitle(event.target.value)}
                                                                        placeholder="条目标题"
                                                                        className="h-7 rounded-[7px] border px-2.5 text-xs outline-none"
                                                                        style={{ background: surfaceBg, borderColor: borderHi, color: theme.node.text }}
                                                                    />
                                                                    <textarea
                                                                        aria-label="编辑条目内容"
                                                                        rows={3}
                                                                        value={editContent}
                                                                        onChange={(event) => setEditContent(event.target.value)}
                                                                        placeholder="规则或事实内容"
                                                                        className="rounded-[7px] border p-2 text-xs leading-5 outline-none"
                                                                        style={{ background: surfaceBg, borderColor: borderHi, color: theme.node.text }}
                                                                    />
                                                                    <div className="flex justify-end gap-1.5">
                                                                        <button
                                                                            type="button"
                                                                            className="h-6 cursor-pointer rounded-[6px] px-2 text-xs"
                                                                            style={{ color: theme.node.muted }}
                                                                            onClick={() => setEditingEntryId(null)}
                                                                        >
                                                                            取消
                                                                        </button>
                                                                        <button
                                                                            type="button"
                                                                            disabled={!editContent.trim() || savingEdit}
                                                                            className="h-6 cursor-pointer rounded-[6px] px-2.5 text-xs font-medium disabled:opacity-40"
                                                                            style={{ background: accentBg, color: accentFg }}
                                                                            onClick={() => void saveEditEntry()}
                                                                        >
                                                                            {savingEdit ? "保存中…" : "保存"}
                                                                        </button>
                                                                    </div>
                                                                </div>
                                                            ) : (
                                                                <div className="flex items-start justify-between gap-2">
                                                                    <div className="min-w-0 flex-1 space-y-0.5">
                                                                        <div className="text-xs font-medium" style={{ color: theme.node.text }}>
                                                                            {entry.title}
                                                                        </div>
                                                                        <div className="whitespace-pre-wrap text-xs leading-[1.55]" style={{ color: theme.node.muted }}>
                                                                            {entry.guidance || entry.summary}
                                                                        </div>
                                                                    </div>
                                                                    <div className="flex shrink-0 items-center gap-0.5 opacity-0 transition-opacity focus-within:opacity-100 group-hover:opacity-100">
                                                                        <button
                                                                            type="button"
                                                                            aria-label={`编辑条目 ${entry.title}`}
                                                                            className="grid size-6 cursor-pointer place-items-center rounded-md transition-colors hover:bg-black/5 dark:hover:bg-white/10"
                                                                            style={{ color: theme.node.muted }}
                                                                            onClick={() => startEditEntry(entry)}
                                                                        >
                                                                            <Pencil className="size-3" />
                                                                        </button>
                                                                        <button
                                                                            type="button"
                                                                            aria-label={`删除条目 ${entry.title}`}
                                                                            className="grid size-6 cursor-pointer place-items-center rounded-md transition-colors hover:text-red-500"
                                                                            style={{ color: theme.node.muted }}
                                                                            onClick={() => void handleDeleteEntry(entry.id)}
                                                                        >
                                                                            <Trash2 className="size-3" />
                                                                        </button>
                                                                    </div>
                                                                </div>
                                                            )}
                                                        </div>
                                                    );
                                                })}
                                            </div>
                                        ) : (
                                            <div className="py-10 text-center text-xs" style={{ color: theme.node.muted }}>
                                                当前知识库暂无条目，在下方快速添加一条规则或粘贴 Markdown 批量拆条
                                            </div>
                                        )}
                                    </Spin>
                                </div>

                                {/* 底部快添区 / Markdown 批量拆条切换 */}
                                <div className="mt-2 border-t pt-2.5" style={{ borderColor }}>
                                    <div className="mb-1.5 flex items-center justify-between">
                                        <span className="text-[11px]" style={{ color: theme.node.faint }}>
                                            {inputMode === "single" ? "单行快添规则" : "粘贴 Markdown 批量拆条"}
                                        </span>
                                        <button
                                            type="button"
                                            className="inline-flex cursor-pointer items-center gap-1 text-[11px] font-medium transition-opacity hover:opacity-75"
                                            style={{ color: theme.node.muted }}
                                            onClick={() => setInputMode((mode) => (mode === "single" ? "markdown" : "single"))}
                                        >
                                            <FileText className="size-3" />
                                            <span>{inputMode === "single" ? "粘贴 Markdown 批量拆条" : "切回单行快添"}</span>
                                        </button>
                                    </div>
                                    {inputMode === "single" ? (
                                        <div className="flex gap-1.5">
                                            <input
                                                type="text"
                                                value={quickRuleText}
                                                onChange={(event) => setQuickRuleText(event.target.value)}
                                                onKeyDown={(event) => {
                                                    if (event.key === "Enter" && !event.nativeEvent.isComposing) {
                                                        event.preventDefault();
                                                        void handleQuickAddEntry();
                                                    }
                                                }}
                                                placeholder="快速添加一条规则或商品事实，回车保存..."
                                                className="h-[30px] flex-1 rounded-[8px] border px-2.5 text-xs outline-none"
                                                style={{ background: surfaceBg, borderColor, color: theme.node.text }}
                                            />
                                            <button
                                                type="button"
                                                disabled={!quickRuleText.trim() || submittingEntry}
                                                className="inline-flex h-[30px] shrink-0 cursor-pointer items-center rounded-[8px] px-3 text-[11.5px] font-medium disabled:cursor-not-allowed disabled:opacity-40"
                                                style={{ background: accentBg, color: accentFg }}
                                                onClick={() => void handleQuickAddEntry()}
                                            >
                                                {submittingEntry ? "保存中…" : "添加"}
                                            </button>
                                        </div>
                                    ) : (
                                        <div className="flex flex-col gap-2">
                                            <textarea
                                                rows={4}
                                                value={markdownText}
                                                onChange={(event) => setMarkdownText(event.target.value)}
                                                placeholder={"粘贴 Markdown 文本，按标题或列表自动拆分为多条规则...\n例如：\n## 排版与留白\n单图有效留白 ≥ 35%，禁用霓虹发光。"}
                                                className="w-full rounded-[8px] border p-2.5 text-xs leading-5 outline-none"
                                                style={{ background: surfaceBg, borderColor, color: theme.node.text }}
                                            />
                                            <div className="flex justify-end">
                                                <button
                                                    type="button"
                                                    disabled={!markdownText.trim() || submittingEntry}
                                                    className="inline-flex h-7 cursor-pointer items-center rounded-[8px] px-3 text-[11.5px] font-medium disabled:cursor-not-allowed disabled:opacity-40"
                                                    style={{ background: accentBg, color: accentFg }}
                                                    onClick={() => void handleMarkdownBatchImport()}
                                                >
                                                    {submittingEntry ? "拆条导入中…" : "批量拆条导入"}
                                                </button>
                                            </div>
                                        </div>
                                    )}
                                </div>
                            </>
                        ) : (
                            <div className="flex flex-1 flex-col items-center justify-center gap-2 text-xs" style={{ color: theme.node.muted }}>
                                <span>选择或新建一份知识库以管理规则条目</span>
                            </div>
                        )}
                    </div>
                </div>
            </div>
        </div>,
        document.body,
    );
}
