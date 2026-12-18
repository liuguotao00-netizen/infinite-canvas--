"use client";

import { Check, Download, Pencil, Trash2, X } from "lucide-react";
import { useNavigate } from "react-router";
import { App, Button, Input } from "antd";

import { LOGIN_REQUIRED_MESSAGE } from "@/lib/auth-gate";
import { useUserStore } from "@/stores/use-user-store";
import { useCanvasStore } from "@/stores/use-canvas-store";
import { useCanvasUiStore } from "../stores/use-canvas-ui-store";
import { exportCanvasProjects } from "../utils/canvas-export";
import { loadCanvasProjectForEditing } from "@/services/user-data-sync";
import type { CanvasLibrarySummary } from "@/services/api/user-data";

export function CanvasProjectCard({ project }: { project: CanvasLibrarySummary }) {
    const { message } = App.useApp();
    const navigate = useNavigate();
    const user = useUserStore((state) => state.user);
    const renameProject = useCanvasStore((state) => state.renameProject);
    const selectedIds = useCanvasUiStore((state) => state.selectedProjectIds);
    const editingId = useCanvasUiStore((state) => state.editingProjectId);
    const editingTitle = useCanvasUiStore((state) => state.editingProjectTitle);
    const startEditing = useCanvasUiStore((state) => state.startEditingProject);
    const setEditingTitle = useCanvasUiStore((state) => state.setEditingProjectTitle);
    const stopEditing = useCanvasUiStore((state) => state.stopEditingProject);
    const toggleSelected = useCanvasUiStore((state) => state.toggleSelectedProjectId);
    const setDeleteIds = useCanvasUiStore((state) => state.setDeleteProjectIds);
    const editing = editingId === project.id;
    const selected = selectedIds.includes(project.id);
    const open = () => {
        if (!user) {
            message.warning(LOGIN_REQUIRED_MESSAGE);
            return;
        }
        navigate(`/canvas/${project.id}`);
    };
    const saveTitle = () => {
        renameProject(project.id, editingTitle);
        stopEditing();
    };

    return (
        <article className="group flex min-h-32 cursor-pointer flex-col justify-between rounded-xl bg-zinc-100 px-3.5 py-4 transition hover:bg-zinc-200/80 dark:bg-white/5 dark:hover:bg-white/10" onClick={() => !editing && open()}>
            <div className="flex items-start gap-2.5">
                <input
                    type="checkbox"
                    checked={selected}
                    onClick={(event) => event.stopPropagation()}
                    onChange={(event) => toggleSelected(project.id, event.target.checked)}
                    className="mt-0.5 size-3.5 accent-zinc-950 dark:accent-zinc-100"
                    aria-label={`选择 ${project.title}`}
                />
                {editing ? (
                    <Input className="min-w-0" size="small" value={editingTitle} onClick={(event) => event.stopPropagation()} onChange={(event) => setEditingTitle(event.target.value)} onKeyDown={(event) => event.key === "Enter" && saveTitle()} autoFocus />
                ) : (
                    <button
                        type="button"
                        className="min-w-0 cursor-pointer text-left"
                        onClick={(event) => {
                            event.stopPropagation();
                            open();
                        }}
                    >
                        <h2 className="truncate text-base font-semibold leading-snug">{project.title}</h2>
                        <p className="mt-1 text-xs leading-4 text-zinc-600 dark:text-zinc-400">
                            {project.nodeCount} 个节点
                        </p>
                    </button>
                )}
            </div>
            <div className="mt-3 flex items-end justify-between gap-2">
                <p className="text-[11px] text-zinc-500">更新于 {new Date(project.updatedAt).toLocaleString("zh-CN", { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" })}</p>
                <div className="flex items-center gap-0.5" onClick={(event) => event.stopPropagation()}>
                    {editing ? (
                        <>
                            <Button type="text" size="small" shape="circle" icon={<Check className="size-3.5" />} onClick={saveTitle} aria-label="保存名称" />
                            <Button type="text" size="small" shape="circle" icon={<X className="size-3.5" />} onClick={stopEditing} aria-label="取消重命名" />
                        </>
                    ) : (
                        <>
                            <Button
                                type="text"
                                size="small"
                                shape="circle"
                                icon={<Download className="size-3.5" />}
                                onClick={() =>
                                    void loadCanvasProjectForEditing(project.id)
                                        .then((loaded) => loaded && exportCanvasProjects([loaded], project.title || "没烦恼创作"))
                                        .catch(() => undefined)
                                }
                                aria-label="导出"
                            />
                            <Button type="text" size="small" shape="circle" icon={<Pencil className="size-3.5" />} onClick={() => startEditing(project.id, project.title)} aria-label="重命名" />
                            <Button type="text" size="small" shape="circle" icon={<Trash2 className="size-3.5" />} onClick={() => setDeleteIds([project.id])} aria-label="删除" />
                        </>
                    )}
                </div>
            </div>
        </article>
    );
}
