"use client";

import { useEffect, useRef, useState } from "react";
import { ChevronDown, ListTodo } from "lucide-react";

import {
    CANVAS_DOCK_HOVER_CLASS,
    CANVAS_FLOATING_DOCK_SHELL_CLASS,
    CANVAS_GLASS_BACKDROP_CLASS,
    canvasDockSurface,
    canvasGlassPanelSurface,
    canvasThemes,
} from "@/lib/canvas-theme";
import type { GenerationTask } from "@/services/api/task-center";
import { useThemeStore } from "@/stores/use-theme-store";

export function CanvasActiveTaskPanel({ tasks }: { tasks: GenerationTask[] }) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const dockStyle = { ...canvasDockSurface(colorTheme), color: theme.node.muted };
    const panelStyle = { ...canvasGlassPanelSurface(colorTheme), border: `1px solid ${theme.toolbar.glassBorder}`, color: theme.node.text };
    const [open, setOpen] = useState(false);
    const rootRef = useRef<HTMLDivElement>(null);

    useEffect(() => {
        if (!open) return;
        const close = (event: PointerEvent) => {
            if (rootRef.current?.contains(event.target as Node)) return;
            setOpen(false);
        };
        document.addEventListener("pointerdown", close, true);
        return () => document.removeEventListener("pointerdown", close, true);
    }, [open]);

    useEffect(() => {
        if (!tasks.length) setOpen(false);
    }, [tasks.length]);

    if (!tasks.length) return null;

    return (
        <div
            ref={rootRef}
            className="pointer-events-auto absolute right-4 top-16 z-[80]"
            data-canvas-no-zoom
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            <div className={`flex h-10 items-center rounded-full border ${CANVAS_FLOATING_DOCK_SHELL_CLASS}`} style={dockStyle} role="group" aria-label="当前画布生成任务">
                <button
                    type="button"
                    className={`flex h-full items-center gap-2 rounded-full px-3 text-xs font-medium ${CANVAS_DOCK_HOVER_CLASS}`}
                    aria-expanded={open}
                    onClick={() => setOpen((value) => !value)}
                >
                    <ListTodo className="size-3.5 shrink-0" strokeWidth={1.75} aria-hidden="true" />
                    <span>{tasks.length} 个进行中任务</span>
                    <ChevronDown className={`size-3 shrink-0 opacity-70 transition-transform duration-150 ${open ? "rotate-180" : ""}`} strokeWidth={1.75} aria-hidden="true" />
                </button>
            </div>
            {open ? (
                <ul
                    className={`thin-scrollbar mt-2 max-h-64 w-64 overflow-auto rounded-[var(--r-xl)] p-2 text-xs ${CANVAS_GLASS_BACKDROP_CLASS}`}
                    style={panelStyle}
                    aria-label="进行中任务列表"
                >
                    {tasks.map((task) => (
                        <li key={task.id} className={`flex items-center justify-between gap-2 rounded-lg px-2 py-2 ${CANVAS_DOCK_HOVER_CLASS}`}>
                            <span className="min-w-0 truncate">{task.type || "生成任务"}</span>
                            <span className="shrink-0 opacity-70">{task.status}</span>
                        </li>
                    ))}
                </ul>
            ) : null}
        </div>
    );
}