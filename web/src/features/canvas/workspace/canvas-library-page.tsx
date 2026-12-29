import { useEffect, useMemo, useRef, useState } from "react";
import { useNavigate } from "react-router";
import { keepPreviousData, useInfiniteQuery } from "@tanstack/react-query";
import { App, Button, Input, Select } from "antd";
import { Download, FileUp, Plus, Trash2 } from "lucide-react";

import { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/auth-gate";
import { useUserStore } from "@/shared/stores/use-user-store";
import { CanvasDeleteProjectsDialog } from "./components/canvas-delete-projects-dialog";
import { CanvasRecoveryPanel } from "./components/canvas-recovery-panel";
import { CanvasProjectCard } from "./components/canvas-project-card";
import { canvasDraftNavigationState, useCanvasStore } from "@/features/canvas";
import { useCanvasUiStore } from "./stores/use-canvas-ui-store";
import { exportCanvasProjects } from "./utils/canvas-export";
import { importCanvasZipFile } from "@/features/canvas/services/canvas-zip-import";
import { mergeCanvasLibraryProjects } from "@/features/canvas/lib/canvas-library-merge";
import { listRemoteCanvasProjectsPage, type CanvasLibrarySummary } from "@/shared/api/user-data";
import { cancelPendingCanvasDeletes, listPendingCanvasDeletes, loadCanvasProjectForEditing, localPendingCanvasProjects, retryPendingCanvasDeletes } from "@/shared/runtime-bridge";
import { CanvasNodeType } from "@/shared/types/canvas";

export default function CanvasPage() {
    const { message } = App.useApp();
    const navigate = useNavigate();
    const inputRef = useRef<HTMLInputElement>(null);
    const loadMoreRef = useRef<HTMLDivElement>(null);
    const user = useUserStore((state) => state.user);
    const sessionHydrated = useUserStore((state) => state.isReady);
    const hydrated = useCanvasStore((state) => state.hydrated);
    const localProjects = useCanvasStore((state) => state.projects);
    const createProject = useCanvasStore((state) => state.createProject);
    const importProject = useCanvasStore((state) => state.importProject);
    const selectedIds = useCanvasUiStore((state) => state.selectedProjectIds);
    const setSelectedIds = useCanvasUiStore((state) => state.setSelectedProjectIds);
    const setDeleteIds = useCanvasUiStore((state) => state.setDeleteProjectIds);
    const [keyword, setKeyword] = useState("");
    const [debouncedKeyword, setDebouncedKeyword] = useState("");
    const [sort, setSort] = useState<"updated" | "name" | "nodes">("updated");
    const [importing, setImporting] = useState(false);
    const [exportingSelected, setExportingSelected] = useState(false);

    useEffect(() => {
        const timer = window.setTimeout(() => setDebouncedKeyword(keyword.trim()), 250);
        return () => window.clearTimeout(timer);
    }, [keyword]);

    const libraryQuery = useInfiniteQuery({
        queryKey: ["canvas-library", user?.id, sort, debouncedKeyword],
        queryFn: ({ pageParam, signal }) => listRemoteCanvasProjectsPage({ page: pageParam, pageSize: 40, sort, query: debouncedKeyword, signal }),
        initialPageParam: 1,
        getNextPageParam: (last) => (last.hasMore ? last.page + 1 : undefined),
        placeholderData: (previousData, previousQuery) => (sessionHydrated && previousQuery?.queryKey[1] === user?.id ? keepPreviousData(previousData) : undefined),
        staleTime: 60_000,
        enabled: Boolean(user?.id) && sessionHydrated,
    });

    const remoteProjects = useMemo(() => libraryQuery.data?.pages.flatMap((page) => page.projects) || [], [libraryQuery.data]);
    const localSummaries = useMemo<CanvasLibrarySummary[]>(
        () =>
            localProjects.map((project) => ({
                id: project.id,
                title: project.title,
                revision: project.revision,
                createdAt: project.createdAt,
                updatedAt: project.updatedAt,
                nodeCount: project.nodes.length,
                previewNodes: project.nodes
                    .filter(
                        (node) =>
                            (node.type === CanvasNodeType.Image || node.type === CanvasNodeType.Panorama || node.type === CanvasNodeType.Video)
                            && Boolean(node.metadata?.storageKey?.trim() || node.metadata?.previewContent?.trim() || node.metadata?.content?.trim()),
                    )
                    .slice(0, 4),
            })),
        [localProjects],
    );
    // 只合并经过同一关键词/排序过滤的本地待同步项，不无条件追加全部本地缓存。
    const pendingLocal = useMemo(() => {
        if (!user || !sessionHydrated) return [];
        try {
            return localPendingCanvasProjects();
        } catch {
            return [];
        }
    }, [localProjects, libraryQuery.dataUpdatedAt, sessionHydrated, user]);
    const { projects, pendingIds } = useMemo(() => {
        if (!user) return { projects: localSummaries, pendingIds: new Set<string>() };
        return mergeCanvasLibraryProjects(remoteProjects, pendingLocal, { query: debouncedKeyword, sort });
    }, [debouncedKeyword, localSummaries, pendingLocal, remoteProjects, sort, user]);
    const pendingDeleteEntries = useMemo(() => {
        if (!user || !sessionHydrated) return [];
        try {
            return listPendingCanvasDeletes();
        } catch {
            return [];
        }
    }, [localProjects, libraryQuery.dataUpdatedAt, sessionHydrated, user]);

    useEffect(() => {
        const node = loadMoreRef.current;
        if (!node || !libraryQuery.hasNextPage) return;
        const observer = new IntersectionObserver((entries) => {
            if (entries.some((entry) => entry.isIntersecting)) void libraryQuery.fetchNextPage().catch(() => undefined);
        });
        observer.observe(node);
        return () => observer.disconnect();
    }, [libraryQuery]);

    const requireLogin = () => {
        if (user) return true;
        message.warning(LOGIN_REQUIRED_MESSAGE);
        return false;
    };
    const createAndEnter = () => {
        if (!requireLogin()) return;
        const id = createProject(`没烦恼创作 ${projects.length + 1}`);
        navigate(`/canvas/${id}`, { state: canvasDraftNavigationState(id) });
    };

    const importCanvas = async (file?: File) => {
        if (!file || importing) return;
        setImporting(true);
        try {
            const result = await importCanvasZipFile(file);
            result.projects.forEach((project) => importProject(project));
            message.success(`已导入 ${result.projects.length} 个画布`);
        } catch (error) {
            const detail = error instanceof Error && error.message.trim() ? error.message.trim() : "请选择有效的画布压缩包";
            message.error(`导入失败：${detail}`);
        } finally {
            setImporting(false);
            if (inputRef.current) inputRef.current.value = "";
        }
    };

    const exportSelected = async () => {
        if (exportingSelected) return;
        setExportingSelected(true);
        try {
            const loaded = [];
            for (const id of selectedIds) {
                const project = (await loadCanvasProjectForEditing(id).catch(() => undefined)) || localProjects.find((item) => item.id === id);
                if (project) loaded.push(project);
            }
            if (!loaded.length) {
                message.error("导出画布失败：未找到可导出的画布内容");
                return;
            }
            await exportCanvasProjects(loaded, `没烦恼创作-${loaded.length}个项目`);
        } catch (error) {
            const detail = error instanceof Error && error.message.trim() ? error.message.trim() : "请稍后重试";
            message.error(`导出画布失败：${detail}`);
        } finally {
            setExportingSelected(false);
        }
    };

    const visibleProjectIds = useMemo(() => projects.map((project) => project.id), [projects]);
    const allVisibleSelected = visibleProjectIds.length > 0 && visibleProjectIds.every((id) => selectedIds.includes(id));

    return (
        <main className="hover-scrollbar h-full overflow-auto bg-background text-zinc-950 dark:text-zinc-100">
            <div className="mx-auto flex w-full max-w-6xl flex-col gap-4 px-6 py-5">
                <header className="flex flex-wrap items-center justify-between gap-3 border-b border-zinc-200 pb-3 dark:border-zinc-800">
                    <h1 className="text-xl font-semibold">没烦恼创作</h1>
                    <div className="flex items-center gap-2">
                        <Button type="primary" disabled={!hydrated} icon={<Plus className="size-4" />} onClick={createAndEnter}>
                            新建画布
                        </Button>
                        <Button disabled={!hydrated || importing} loading={importing} icon={<FileUp className="size-4" />} onClick={() => inputRef.current?.click()}>
                            {importing ? "正在导入..." : "导入画布"}
                        </Button>
                    </div>
                </header>

                {user ? (
                    <div className="flex flex-wrap items-center gap-2">
                        <Input allowClear value={keyword} onChange={(event) => setKeyword(event.target.value)} placeholder="搜索画布" className="max-w-xs" />
                        <Select
                            value={sort}
                            onChange={setSort}
                            options={[
                                { value: "updated", label: "按更新时间" },
                                { value: "name", label: "按名称" },
                                { value: "nodes", label: "按节点数" },
                            ]}
                            className="w-36"
                        />
                    </div>
                ) : null}

                {selectedIds.length ? (
                    <section
                        aria-label="已选画布批量操作"
                        className="flex flex-wrap items-center gap-2 rounded-xl border border-zinc-200 bg-zinc-50/90 px-3.5 py-2 text-xs dark:border-zinc-800 dark:bg-zinc-900/70"
                    >
                        <strong className="font-medium text-zinc-900 dark:text-zinc-100">已选 {selectedIds.length} 个画布</strong>
                        {!allVisibleSelected && visibleProjectIds.length > 0 ? (
                            <Button size="small" type="text" onClick={() => setSelectedIds(visibleProjectIds)}>
                                全选当前列表
                            </Button>
                        ) : null}
                        <Button size="small" type="text" onClick={() => setSelectedIds([])}>
                            取消选择
                        </Button>
                        <div className="ml-auto flex items-center gap-2">
                            <Button
                                size="small"
                                disabled={!hydrated || exportingSelected}
                                loading={exportingSelected}
                                icon={<Download className="size-3.5" />}
                                onClick={() => void exportSelected()}
                            >
                                导出
                            </Button>
                            <Button
                                size="small"
                                danger
                                disabled={!hydrated}
                                icon={<Trash2 className="size-3.5" />}
                                onClick={() => setDeleteIds(selectedIds)}
                            >
                                删除
                            </Button>
                        </div>
                    </section>
                ) : null}

                {pendingDeleteEntries.length ? (
                    <section role="status" className="flex flex-wrap items-center gap-2 rounded-lg border border-amber-300 bg-amber-50 px-3 py-2 text-xs text-amber-800 dark:border-amber-800 dark:bg-amber-950/30 dark:text-amber-300">
                        <span>
                            有 {pendingDeleteEntries.length} 个画布尚未完成云端删除
                            {pendingDeleteEntries[0]?.error ? `（${pendingDeleteEntries[0].error}）` : ""}
                        </span>
                        <Button size="small" onClick={() => void retryPendingCanvasDeletes().catch(() => undefined)}>
                            重试删除
                        </Button>
                        <Button size="small" onClick={() => void cancelPendingCanvasDeletes(pendingDeleteEntries.map((entry) => entry.projectId)).catch(() => undefined)}>
                            撤销删除
                        </Button>
                    </section>
                ) : null}

                <CanvasRecoveryPanel key={user?.id || "guest"} />

                {!hydrated || (user && libraryQuery.isLoading) ? (
                    <section className="flex min-h-40 items-center justify-center border-y border-zinc-200 text-sm text-zinc-500 dark:border-zinc-800">正在加载画布...</section>
                ) : (
                    <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
                        <CreateCanvasCard disabled={!hydrated} onClick={createAndEnter} />
                        {projects.map((project) => (
                            <CanvasProjectCard
                                key={project.id}
                                project={project}
                                remote={Boolean(user) && !pendingIds.has(project.id)}
                                pending={pendingIds.has(project.id)}
                                onDuplicated={() => void libraryQuery.refetch()}
                            />
                        ))}
                    </div>
                )}
                {user && libraryQuery.hasNextPage ? <div ref={loadMoreRef} className="h-8" /> : null}
            </div>

            <input ref={inputRef} type="file" accept="application/zip,.zip" className="hidden" onChange={(event) => void importCanvas(event.target.files?.[0])} />
            <CanvasDeleteProjectsDialog />
        </main>
    );
}

function CreateCanvasCard({ disabled, onClick }: { disabled: boolean; onClick: () => void }) {
    return (
        <button
            type="button"
            disabled={disabled}
            onClick={onClick}
            className="flex h-40 flex-col items-center justify-center gap-2 rounded-2xl border border-dashed border-zinc-300 bg-transparent px-3.5 py-4 text-zinc-500 transition hover:border-zinc-400 hover:bg-zinc-100 hover:text-zinc-950 disabled:cursor-not-allowed disabled:opacity-50 dark:border-zinc-700 dark:hover:border-zinc-500 dark:hover:bg-white/5 dark:hover:text-zinc-100"
        >
            <span className="grid size-8 place-items-center rounded-full border border-current/20">
                <Plus className="size-4" />
            </span>
            <span className="text-sm font-medium">新建画布</span>
        </button>
    );
}
