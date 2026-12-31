import { useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { BookOpen, Check, ChevronRight, Search } from "lucide-react";
import { App, Button, Spin, Tooltip, message as staticMessage } from "antd";

import { CANVAS_GLASS_BACKDROP_CLASS, canvasThemes } from "@/shared/lib/canvas-theme";
import { useKnowledgeStore } from "@/shared/stores/use-knowledge-store";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import { KNOWLEDGE_PRESET_OPTIONS, knowledgePresetLabel } from "@/features/canvas/lib/canvas-knowledge-meta";

type CanvasAgentKnowledgePopoverProps = {
    projectId: string;
    onInsertKnowledge?: (sourceId: string) => void;
    onOpenLibrary: () => void;
};

/**
 * 画布系统知识库挂载弹层（方案 E · 苹果 / Linear 极致原生克制流）：
 * - 固定 312px 紧凑原生菜单骨架，严格仅 13px（标题）/ 12px（其余全部文字）两档字号；
 * - 零多余底槽、零装饰图标框：仅用 1px 发丝线、对勾选中态与柔和悬停表达层级；
 * - 系统知识库关闭时自动收起场景行；我的知识库单列勾选即固定挂载，悬停平滑显露 `#` 点名。
 */
export function CanvasAgentKnowledgePopover({
    projectId,
    onInsertKnowledge,
    onOpenLibrary,
}: CanvasAgentKnowledgePopoverProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const isDark = colorTheme === "dark";
    const userId = useUserStore((state) => state.user?.id ?? "");
    const userSources = useKnowledgeStore((state) => state.userSources);
    const isLoading = useKnowledgeStore((state) => state.isLoading);
    const mountPrefs = useKnowledgeStore((state) => state.mountPrefs);
    const loadSources = useKnowledgeStore((state) => state.loadSources);
    const setAutoSystem = useKnowledgeStore((state) => state.setAutoSystem);
    const setPresets = useKnowledgeStore((state) => state.setPresets);
    const togglePreset = useKnowledgeStore((state) => state.togglePreset);
    const togglePinnedSource = useKnowledgeStore((state) => state.togglePinnedSource);
    const app = App.useApp();
    const message = app.message && typeof app.message.error === "function" ? app.message : staticMessage;

    const buttonRef = useRef<HTMLSpanElement>(null);
    const panelRef = useRef<HTMLDivElement>(null);
    const [open, setOpen] = useState(false);
    const [buttonRect, setButtonRect] = useState<DOMRect | null>(null);
    const [query, setQuery] = useState("");

    const pref = mountPrefs[projectId] ?? { autoSystem: true, presets: [], pinnedSourceIds: [] };
    const pinnedSet = useMemo(() => new Set(pref.pinnedSourceIds), [pref.pinnedSourceIds]);

    const activeSources = useMemo(
        () => userSources.filter((source) => source.status !== "disabled"),
        [userSources],
    );

    const activeSourceIds = useMemo(() => new Set(activeSources.map((source) => source.id)), [activeSources]);

    const filteredSources = useMemo(() => {
        const keyword = query.trim().toLowerCase();
        if (!keyword) return activeSources;
        return activeSources.filter((source) =>
            `${source.name} ${source.description || ""} ${source.domain || ""}`.toLowerCase().includes(keyword),
        );
    }, [activeSources, query]);

    useEffect(() => {
        if (open || (pref.pinnedSourceIds.length > 0 && !userSources.length)) {
            void loadSources().catch((error) => {
                if (open) message.error(error instanceof Error ? error.message : "知识库加载失败");
            });
        }
    }, [loadSources, message, open, pref.pinnedSourceIds.length, userId, userSources.length]);

    useEffect(() => {
        if (!open) return;
        const syncPosition = () => setButtonRect(buttonRef.current?.getBoundingClientRect() || null);
        const closeOnOutsidePointer = (event: PointerEvent) => {
            const target = event.target;
            if (!(target instanceof Node)) return;
            if (buttonRef.current?.contains(target) || panelRef.current?.contains(target)) return;
            if (document.activeElement instanceof HTMLElement && panelRef.current?.contains(document.activeElement)) {
                document.activeElement.blur();
            }
            setOpen(false);
        };
        const closeOnEsc = (event: KeyboardEvent) => {
            if (event.key === "Escape") setOpen(false);
        };

        syncPosition();
        window.addEventListener("resize", syncPosition);
        window.addEventListener("scroll", syncPosition, true);
        window.addEventListener("pointerdown", closeOnOutsidePointer, true);
        window.addEventListener("keydown", closeOnEsc);
        return () => {
            window.removeEventListener("resize", syncPosition);
            window.removeEventListener("scroll", syncPosition, true);
            window.removeEventListener("pointerdown", closeOnOutsidePointer, true);
            window.removeEventListener("keydown", closeOnEsc);
        };
    }, [open]);

    const effectivePinnedCount = useMemo(() => {
        if (!activeSources.length) return pref.pinnedSourceIds.length;
        return pref.pinnedSourceIds.filter((id) => activeSourceIds.has(id)).length;
    }, [activeSourceIds, activeSources.length, pref.pinnedSourceIds]);

    const badgeCount = effectivePinnedCount + (pref.autoSystem ? pref.presets.length : 0);

    const tooltipText = useMemo(() => {
        const parts: string[] = [];
        if (pref.autoSystem) {
            parts.push(
                pref.presets.length === 0
                    ? "系统知识库：智能自动"
                    : `场景：${pref.presets.map(knowledgePresetLabel).join("、")}`,
            );
        } else {
            parts.push("系统知识库已暂停");
        }
        if (effectivePinnedCount > 0) {
            const names = pref.pinnedSourceIds
                .map((id) => activeSources.find((source) => source.id === id)?.name)
                .filter((name): name is string => Boolean(name));
            parts.push(names.length ? `已挂载：${names.join("、")}` : `已挂载 ${effectivePinnedCount} 份知识库`);
        }
        return parts.join(" · ");
    }, [activeSources, effectivePinnedCount, pref.autoSystem, pref.pinnedSourceIds, pref.presets]);

    const hairline = isDark ? "rgba(255, 255, 255, 0.09)" : "rgba(15, 23, 42, 0.08)";
    const borderStrong = isDark ? "rgba(255, 255, 255, 0.28)" : "rgba(15, 23, 42, 0.22)";
    const hoverBg = isDark ? "rgba(255, 255, 255, 0.06)" : "rgba(15, 23, 42, 0.045)";
    const activeSoftBg = isDark ? "rgba(255, 255, 255, 0.105)" : "rgba(15, 23, 42, 0.075)";
    const solidBg = isDark ? "#16161a" : "#ffffff";
    const accentBg = isDark ? "#f4f4f5" : "#18181b";
    const accentFg = isDark ? "#111113" : "#ffffff";

    const panel = open && buttonRect ? (() => {
        const width = 312;
        const gap = 8;
        const margin = 12;
        const style = {
            position: "fixed" as const,
            zIndex: 1200,
            width,
            maxWidth: "calc(100vw - 24px)",
            left: Math.max(margin, Math.min(window.innerWidth - width - margin, buttonRect.left)),
            bottom: window.innerHeight - buttonRect.top + gap,
            maxHeight: Math.max(280, buttonRect.top - margin * 2),
            background: isDark ? "rgba(22, 22, 26, 0.97)" : "rgba(255, 255, 255, 0.97)",
            border: `1px solid ${hairline}`,
            borderRadius: 16,
            boxShadow: isDark
                ? "0 32px 72px rgba(0, 0, 0, 0.66), 0 2px 12px rgba(0, 0, 0, 0.42)"
                : "0 28px 68px rgba(15, 23, 42, 0.12), 0 2px 10px rgba(15, 23, 42, 0.05)",
            overflow: "hidden",
            color: theme.node.text,
            fontSize: 12,
            lineHeight: "18px",
        };

        return createPortal(
            <div
                ref={panelRef}
                data-canvas-knowledge-popover="true"
                className={`flex flex-col p-1.5 ${CANVAS_GLASS_BACKDROP_CLASS}`}
                style={style}
                onPointerDown={(event) => event.stopPropagation()}
                onMouseDown={(event) => event.stopPropagation()}
                onClick={(event) => event.stopPropagation()}
            >
                {/* 系统知识库开关行 */}
                <button
                    type="button"
                    role="switch"
                    aria-checked={pref.autoSystem}
                    aria-label="系统知识库"
                    className="flex h-9 w-full cursor-pointer items-center justify-between gap-2.5 rounded-[8px] px-2.5 text-left transition-colors"
                    style={{ background: "transparent" }}
                    onMouseEnter={(event) => {
                        event.currentTarget.style.background = hoverBg;
                    }}
                    onMouseLeave={(event) => {
                        event.currentTarget.style.background = "transparent";
                    }}
                    onClick={() => setAutoSystem(projectId, !pref.autoSystem)}
                >
                    <span className="truncate text-[13px] font-semibold leading-5" style={{ color: theme.node.text }}>
                        系统知识库
                    </span>
                    <span
                        aria-hidden="true"
                        className="relative inline-block h-[18px] w-[32px] shrink-0 rounded-full transition-colors"
                        style={{ background: pref.autoSystem ? accentBg : borderStrong }}
                    >
                        <span
                            className="absolute top-[2px] left-[2px] size-[14px] rounded-full transition-transform"
                            style={{
                                background: pref.autoSystem ? accentFg : solidBg,
                                transform: pref.autoSystem ? "translateX(14px)" : "translateX(0px)",
                            }}
                        />
                    </span>
                </button>

                {/* 快捷场景行（支持多选切换，空选即智能自动；总开关关闭时自动收起） */}
                {pref.autoSystem ? (
                    <div className="grid grid-cols-4 gap-1 px-1 pb-1 pt-0.5">
                        {(() => {
                            const isAuto = pref.presets.length === 0;
                            return (
                                <button
                                    type="button"
                                    aria-pressed={isAuto}
                                    className="inline-flex h-7 cursor-pointer items-center justify-center rounded-[7px] px-1 text-[12px] leading-[18px] transition-colors"
                                    style={{
                                        background: isAuto ? activeSoftBg : "transparent",
                                        color: isAuto ? theme.node.text : theme.node.muted,
                                        fontWeight: isAuto ? 500 : 400,
                                    }}
                                    onMouseEnter={(event) => {
                                        if (!isAuto) event.currentTarget.style.background = hoverBg;
                                    }}
                                    onMouseLeave={(event) => {
                                        if (!isAuto) event.currentTarget.style.background = "transparent";
                                    }}
                                    onClick={() => setPresets(projectId, [])}
                                >
                                    智能自动
                                </button>
                            );
                        })()}
                        {KNOWLEDGE_PRESET_OPTIONS.map((option) => {
                            const active = pref.presets.includes(option.value);
                            return (
                                <button
                                    key={option.value}
                                    type="button"
                                    aria-pressed={active}
                                    className="inline-flex h-7 cursor-pointer items-center justify-center rounded-[7px] px-1 text-[12px] leading-[18px] transition-colors"
                                    style={{
                                        background: active ? activeSoftBg : "transparent",
                                        color: active ? theme.node.text : theme.node.muted,
                                        fontWeight: active ? 500 : 400,
                                    }}
                                    onMouseEnter={(event) => {
                                        if (!active) event.currentTarget.style.background = hoverBg;
                                    }}
                                    onMouseLeave={(event) => {
                                        if (!active) event.currentTarget.style.background = "transparent";
                                    }}
                                    onClick={() => togglePreset(projectId, option.value)}
                                >
                                    {option.label}
                                </button>
                            );
                        })}
                    </div>
                ) : null}

                <div className="mx-2 my-1 h-px" style={{ background: hairline }} />

                {/* 我的知识库区块头 + 融入式无框搜索 */}
                <div className="flex items-center justify-between px-2.5 py-1 text-[12px] leading-[18px]" style={{ color: theme.node.faint }}>
                    <span>我的知识库</span>
                    <span className="tabular-nums">
                        {effectivePinnedCount > 0 ? `已选 ${effectivePinnedCount}` : "点选固定"}
                    </span>
                </div>

                {activeSources.length > 0 || query ? (
                    <div className="flex h-8 items-center gap-2 px-2.5">
                        <Search className="size-3.5 shrink-0" style={{ color: theme.node.faint }} />
                        <input
                            type="text"
                            placeholder="搜索知识库..."
                            value={query}
                            onChange={(event) => setQuery(event.target.value)}
                            className="min-w-0 flex-1 border-0 bg-transparent text-[12px] leading-[18px] outline-none"
                            style={{ color: theme.node.text }}
                        />
                        {query ? (
                            <button
                                type="button"
                                aria-label="清空知识库搜索"
                                onClick={() => setQuery("")}
                                className="cursor-pointer text-[12px] leading-none opacity-55 transition-opacity hover:opacity-100"
                            >
                                ×
                            </button>
                        ) : null}
                    </div>
                ) : null}

                {/* 极简原生菜单单列 */}
                <div className="max-h-[216px] overflow-y-auto">
                    <Spin spinning={isLoading} size="small">
                        {filteredSources.length ? (
                            <div className="flex flex-col">
                                {filteredSources.map((source) => {
                                    const pinned = pinnedSet.has(source.id);
                                    return (
                                        <div
                                            key={source.id}
                                            className="group relative flex h-9 items-center rounded-[8px] transition-colors"
                                            style={{ background: "transparent" }}
                                            onMouseEnter={(event) => {
                                                event.currentTarget.style.background = hoverBg;
                                            }}
                                            onMouseLeave={(event) => {
                                                event.currentTarget.style.background = "transparent";
                                            }}
                                        >
                                            <button
                                                type="button"
                                                role="checkbox"
                                                aria-checked={pinned}
                                                className="flex h-full min-w-0 flex-1 cursor-pointer items-center gap-2.5 px-2.5 text-left"
                                                onClick={() => togglePinnedSource(projectId, source.id)}
                                            >
                                                <span
                                                    aria-hidden="true"
                                                    className="grid w-4 shrink-0 place-items-center"
                                                    style={{ color: theme.node.text }}
                                                >
                                                    {pinned ? <Check className="size-3.5" strokeWidth={2.4} /> : null}
                                                </span>
                                                <span
                                                    className="min-w-0 flex-1 truncate text-[12px] leading-[18px]"
                                                    style={{
                                                        color: theme.node.text,
                                                        fontWeight: pinned ? 500 : 400,
                                                    }}
                                                    title={source.description ? `${source.name} · ${source.description}` : source.name}
                                                >
                                                    {source.name}
                                                </span>
                                                <span
                                                    className="shrink-0 text-[12px] leading-[18px] tabular-nums transition-opacity group-hover:opacity-0"
                                                    style={{ color: theme.node.faint }}
                                                >
                                                    {source.entryCount}
                                                </span>
                                            </button>
                                            {onInsertKnowledge ? (
                                                <button
                                                    type="button"
                                                    title="临时插入 # 点名到输入框"
                                                    aria-label={`点名 ${source.name}`}
                                                    className="absolute right-2 h-6 shrink-0 cursor-pointer rounded-[6px] border px-2 text-[12px] font-medium leading-[18px] opacity-0 transition-opacity focus-visible:opacity-100 group-hover:opacity-100"
                                                    style={{
                                                        background: solidBg,
                                                        borderColor: hairline,
                                                        color: theme.node.text,
                                                    }}
                                                    onClick={() => {
                                                        onInsertKnowledge(source.id);
                                                        setOpen(false);
                                                    }}
                                                >
                                                    #
                                                </button>
                                            ) : null}
                                        </div>
                                    );
                                })}
                            </div>
                        ) : (
                            <div
                                className="px-2.5 py-5 text-center text-[12px] leading-[18px]"
                                style={{ color: theme.node.faint }}
                            >
                                {activeSources.length ? "未找到匹配的知识库" : "暂无我的知识库"}
                            </div>
                        )}
                    </Spin>
                </div>

                <div className="mx-2 my-1 h-px" style={{ background: hairline }} />

                {/* 底部管理入口行 */}
                <button
                    type="button"
                    className="flex h-9 w-full cursor-pointer items-center justify-between rounded-[8px] px-2.5 text-left transition-colors"
                    style={{ background: "transparent", color: theme.node.text }}
                    onMouseEnter={(event) => {
                        event.currentTarget.style.background = hoverBg;
                    }}
                    onMouseLeave={(event) => {
                        event.currentTarget.style.background = "transparent";
                    }}
                    onClick={() => {
                        setOpen(false);
                        onOpenLibrary();
                    }}
                >
                    <span className="text-[12px] font-medium leading-[18px]">管理我的知识库</span>
                    <ChevronRight className="size-3.5" style={{ color: theme.node.faint }} />
                </button>
            </div>,
            document.body,
        );
    })() : null;

    const highlighted = badgeCount > 0;

    return (
        <>
            <span ref={buttonRef} className="relative inline-flex">
                <Tooltip title={tooltipText} open={open ? false : undefined}>
                    <Button
                        type="text"
                        className="!h-7 !min-w-7 !rounded-lg !px-1.5"
                        style={{
                            color: highlighted ? (isDark ? "#93c5fd" : "#1d4ed8") : theme.node.muted,
                            background: highlighted
                                ? (isDark ? "rgba(96, 165, 250, 0.14)" : "rgba(37, 99, 235, 0.085)")
                                : undefined,
                        }}
                        aria-label="知识库"
                        aria-expanded={open}
                        onClick={() => setOpen((current) => !current)}
                    >
                        <span className="inline-flex items-center gap-1">
                            <BookOpen className="size-3.5" />
                            {badgeCount > 0 ? (
                                <span className="text-[11px] font-semibold tabular-nums leading-none">
                                    {badgeCount}
                                </span>
                            ) : null}
                        </span>
                    </Button>
                </Tooltip>
            </span>
            {panel}
        </>
    );
}
