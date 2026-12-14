"use client";

import { ChevronDown, Eye, Film, Image as ImageIcon } from "lucide-react";
import { useEffect, useId, useState, type ReactNode } from "react";

import { canvasThemes, type CanvasTheme } from "@/lib/canvas-theme";

export function AdminModelCapabilityPreview({
    capability,
    model,
    detail,
    children,
}: {
    capability: "image" | "video";
    model: string;
    detail?: string;
    children: (theme: CanvasTheme) => ReactNode;
}) {
    const [theme, setTheme] = useState<CanvasTheme>(canvasThemes.dark);
    const [expanded, setExpanded] = useState(false);
    useEffect(() => {
        setTheme(window.matchMedia("(prefers-color-scheme: light)").matches ? canvasThemes.light : canvasThemes.dark);
    }, []);
    const controlsId = useId();
    const Icon = capability === "image" ? ImageIcon : Film;
    return (
        <aside aria-label="创作端预览" className="admin-model-capability-preview order-first min-w-0 self-start lg:sticky lg:top-2 lg:order-last">
            <h3 className="mb-3 hidden items-center gap-2 text-sm font-semibold lg:flex">
                <Eye size={16} />
                创作端预览
            </h3>
            <button
                type="button"
                aria-expanded={expanded}
                aria-controls={controlsId}
                className="flex w-full items-center gap-2 rounded-md border border-solid border-neutral-200 px-3 py-2 text-sm font-medium lg:hidden dark:border-white/15"
                onClick={() => setExpanded(!expanded)}
            >
                <Eye size={16} />
                创作端预览
                <ChevronDown size={14} className={`ml-auto transition-transform ${expanded ? "rotate-180" : ""}`} />
            </button>
            <div
                id={controlsId}
                className={`${expanded ? "mt-2" : "hidden"} min-w-0 rounded-lg border border-solid p-4 lg:mt-0 lg:block`}
                style={{ background: theme.node.panel, color: theme.node.text, borderColor: theme.node.stroke }}
            >
                <div className="mb-3 flex min-w-0 items-start gap-2 border-b pb-3" style={{ borderColor: theme.node.stroke }}>
                    <Icon size={16} className="mt-0.5 shrink-0" />
                    <div className="min-w-0">
                        <strong className="block break-all text-sm">{model || (capability === "image" ? "图片模型" : "视频模型")}</strong>
                        {detail ? (
                            <span className="text-xs" style={{ color: theme.node.muted }}>
                                {detail}
                            </span>
                        ) : null}
                    </div>
                </div>
                <fieldset disabled className="min-w-0 border-0 p-0 m-0 opacity-100 [&_*]:pointer-events-none">
                    {children(theme)}
                </fieldset>
            </div>
        </aside>
    );
}