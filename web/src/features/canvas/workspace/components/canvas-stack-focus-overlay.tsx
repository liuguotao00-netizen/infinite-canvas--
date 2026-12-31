import { useEffect, useLayoutEffect, useMemo, useRef, useState, type PointerEvent as ReactPointerEvent, type RefObject } from "react";
import { createPortal } from "react-dom";
import { AtSign, Download, ExternalLink, Layers, Star, Ungroup, X } from "lucide-react";

import { prefersReducedMotion } from "@/features/canvas/lib/canvas-agent-entrance";
import { getStackMembers, isStackGroupNode } from "@/features/canvas/lib/canvas-stack";
import { CANVAS_GLASS_BACKDROP_CLASS, canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type CanvasNodeData, type Position, type ViewportTransform } from "@/shared/types/canvas";
import { getCanvasNodeIcon } from "./canvas-node-icons";
import { useCanvasOverlayLayer } from "./canvas-overlay-layer";
import { StackCardFace } from "./canvas-stack-preview";

const DRAG_EXTRACT_THRESHOLD_PX = 48;
const FLY_ANIMATION_EASING = "cubic-bezier(0.2, 0, 0, 1)";

type CanvasStackFocusOverlayProps = {
    stackId: string | null;
    nodes: readonly CanvasNodeData[];
    containerRef: RefObject<HTMLDivElement | null>;
    viewport: ViewportTransform;
    readOnly?: boolean;
    onClose: () => void;
    onUnstack: (stackId: string) => void;
    onTakeMember: (stackId: string, memberId: string, dropWorldPos?: Position) => void;
    onPromoteCover: (stackId: string, memberId: string) => void;
    onPreviewMember: (member: CanvasNodeData) => void;
    onSendMembersToAgent?: (members: CanvasNodeData[]) => void;
    onBatchDownloadMembers?: (members: CanvasNodeData[]) => void;
};

function resolveCardHeight(count: number, vw: number, vh: number): number {
    const base = Math.min(280, Math.max(150, vh * 0.36));
    if (count <= 4) return base;
    if (count <= 8) return Math.min(base, Math.max(150, (vw - 160) / (count * 0.85)));
    return Math.max(140, Math.min(196, base * 0.72));
}

/**
 * 堆叠双击全屏扇开聚焦浮层（L3 独立 Portal 组件，屏幕坐标系）：
 * - 打开时拦截底层画布快捷键（Esc 关闭，杜绝误按 Delete 删掉底层整个堆叠）；
 * - 轻点单卡预览，按住外拖 >48px 松手直接换算世界坐标落回画布；
 * - 仅对前 8 张卡片执行 Web Animations API 飞出动效，其余淡入防掉帧。
 */
export function CanvasStackFocusOverlay({
    stackId,
    nodes,
    containerRef,
    viewport,
    readOnly = false,
    onClose,
    onUnstack,
    onTakeMember,
    onPromoteCover,
    onPreviewMember,
    onSendMembersToAgent,
    onBatchDownloadMembers,
}: CanvasStackFocusOverlayProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const isDark = colorTheme === "dark";
    const theme = canvasThemes[colorTheme];
    const overlayLayer = useCanvasOverlayLayer("modal");
    const rowRef = useRef<HTMLDivElement>(null);
    const rootRef = useRef<HTMLDivElement>(null);
    const dragRef = useRef<{
        member: CanvasNodeData;
        el: HTMLElement;
        startX: number;
        startY: number;
        moved: boolean;
    } | null>(null);

    const stack = useMemo(
        () => (stackId ? nodes.find((n) => n.id === stackId && isStackGroupNode(n)) ?? null : null),
        [nodes, stackId],
    );
    const members = useMemo(() => (stack ? getStackMembers(nodes, stack.id) : []), [nodes, stack]);

    const [stageSize, setStageSize] = useState({ width: 1200, height: 760 });

    useEffect(() => {
        if (!stackId) return;
        const measure = () => {
            const rect = containerRef.current?.getBoundingClientRect();
            setStageSize({
                width: rect?.width || window.innerWidth,
                height: rect?.height || window.innerHeight,
            });
        };
        measure();
        window.addEventListener("resize", measure);
        return () => window.removeEventListener("resize", measure);
    }, [containerRef, stackId]);

    // 堆叠被解散或外部删除时自动关闭聚焦浮层。
    useEffect(() => {
        if (stackId && !stack) {
            onClose();
        }
    }, [onClose, stack, stackId]);

    // 展开期间在捕获阶段隔离全局画布快捷键，避免误按 Delete 删掉底层堆叠。
    useEffect(() => {
        if (!stack) return;
        const handleKeyDown = (event: KeyboardEvent) => {
            const target = event.target as HTMLElement | null;
            if (target && (target.tagName === "INPUT" || target.tagName === "TEXTAREA" || target.isContentEditable)) {
                return;
            }
            if (event.key === "Escape") {
                event.preventDefault();
                event.stopImmediatePropagation();
                onClose();
                return;
            }
            if (
                event.key === "Delete" ||
                event.key === "Backspace" ||
                ((event.metaKey || event.ctrlKey) && ["a", "c", "v", "x", "z", "y", "g"].includes(event.key.toLowerCase()))
            ) {
                event.preventDefault();
                event.stopImmediatePropagation();
            }
        };
        window.addEventListener("keydown", handleKeyDown, true);
        return () => window.removeEventListener("keydown", handleKeyDown, true);
    }, [onClose, stack]);

    // 首次挂载时将前 8 张卡片从堆叠屏幕位置平滑扇出。
    useLayoutEffect(() => {
        if (!stack || prefersReducedMotion()) return;
        const row = rowRef.current;
        const root = rootRef.current;
        const containerRect = containerRef.current?.getBoundingClientRect();
        if (!row || !root || !containerRect) return;

        const stackScreenX = containerRect.left + stack.position.x * viewport.k + viewport.x;
        const stackScreenY = containerRect.top + stack.position.y * viewport.k + viewport.y;
        const stackScreenW = stack.width * viewport.k;
        const stackScreenH = stack.height * viewport.k;

        const els = Array.from(row.querySelectorAll<HTMLElement>("[data-stack-focus-card]"));
        const rects = els.map((el) => el.getBoundingClientRect());
        els.forEach((el, index) => {
            const rect = rects[index];
            if (index >= 8) {
                el.animate([{ opacity: 0 }, { opacity: 1 }], {
                    duration: 180,
                    delay: 120,
                    easing: FLY_ANIMATION_EASING,
                    fill: "both",
                });
                return;
            }
            const dx = stackScreenX + stackScreenW / 2 - (rect.left + rect.width / 2);
            const dy = stackScreenY + stackScreenH / 2 - (rect.top + rect.height / 2);
            const scale = Math.max(0.15, Math.min(1, stackScreenW / Math.max(1, rect.width)));
            el.animate(
                [
                    { transform: `translate(${dx}px, ${dy}px) scale(${scale})`, opacity: index < 3 ? 1 : 0 },
                    { transform: "none", opacity: 1 },
                ],
                {
                    duration: 320,
                    delay: Math.min(index * 20, 160),
                    easing: FLY_ANIMATION_EASING,
                    fill: "both",
                },
            );
        });
        // 仅在切换到新的堆叠 ID 时播放入场动效。
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [stack?.id]);

    if (!stack || typeof document === "undefined") return null;

    const cardH = resolveCardHeight(members.length, stageSize.width, stageSize.height);
    const borderColor = isDark ? "rgba(255, 255, 255, 0.12)" : "rgba(15, 23, 42, 0.12)";
    const downloadableCount = members.filter((m) => {
        if (m.type === CanvasNodeType.ColorGrade) {
            const extra = (m.metadata || {}) as Record<string, unknown>;
            return Boolean(
                m.metadata?.storageKey ||
                    m.metadata?.content ||
                    (typeof extra.resultDataUrl === "string" && extra.resultDataUrl.trim()),
            );
        }
        return (
            (m.type === CanvasNodeType.Image ||
                m.type === CanvasNodeType.Panorama ||
                m.type === CanvasNodeType.MediaConversion ||
                m.type === CanvasNodeType.Video ||
                m.type === CanvasNodeType.Audio) &&
            Boolean(m.metadata?.storageKey || m.metadata?.content)
        );
    }).length;

    const handleCardPointerDown = (event: ReactPointerEvent<HTMLDivElement>, member: CanvasNodeData) => {
        if (event.button !== 0) return;
        const target = event.target as HTMLElement | null;
        if (target?.closest("button")) return;
        event.stopPropagation();
        const el = event.currentTarget;
        el.setPointerCapture?.(event.pointerId);
        dragRef.current = { member, el, startX: event.clientX, startY: event.clientY, moved: false };
    };

    const handleCardPointerMove = (event: ReactPointerEvent<HTMLDivElement>) => {
        const drag = dragRef.current;
        if (!drag || readOnly) return;
        const dx = event.clientX - drag.startX;
        const dy = event.clientY - drag.startY;
        if (!drag.moved && Math.hypot(dx, dy) < 6) return;
        if (!drag.moved) {
            drag.moved = true;
            drag.el.getAnimations?.().forEach((anim) => anim.cancel());
            drag.el.style.zIndex = "30";
        }
        const tilt = Math.max(-4, Math.min(4, dx / 60));
        drag.el.style.transform = `translate(${dx}px, ${dy}px) rotate(${tilt}deg)`;
    };

    const handleCardPointerUp = (event: ReactPointerEvent<HTMLDivElement>) => {
        const drag = dragRef.current;
        dragRef.current = null;
        if (!drag) return;
        if (!drag.moved) {
            onPreviewMember(drag.member);
            return;
        }
        const dist = Math.hypot(event.clientX - drag.startX, event.clientY - drag.startY);
        if (readOnly || dist < DRAG_EXTRACT_THRESHOLD_PX) {
            drag.el.style.zIndex = "";
            drag.el.animate?.([{ transform: drag.el.style.transform }, { transform: "none" }], {
                duration: 200,
                easing: FLY_ANIMATION_EASING,
            });
            drag.el.style.transform = "";
            return;
        }
        const containerRect = containerRef.current?.getBoundingClientRect();
        const cardRect = drag.el.getBoundingClientRect();
        if (containerRect) {
            const worldCenterX = (cardRect.left + cardRect.width / 2 - containerRect.left - viewport.x) / viewport.k;
            const worldCenterY = (cardRect.top + cardRect.height / 2 - containerRect.top - viewport.y) / viewport.k;
            onTakeMember(stack.id, drag.member.id, {
                x: worldCenterX - drag.member.width / 2,
                y: worldCenterY - drag.member.height / 2,
            });
        } else {
            onTakeMember(stack.id, drag.member.id);
        }
    };

    const handleCardPointerCancel = () => {
        const drag = dragRef.current;
        dragRef.current = null;
        if (!drag) return;
        drag.el.style.zIndex = "";
        drag.el.style.transform = "";
    };

    return createPortal(
        <div
            ref={rootRef}
            role="dialog"
            aria-modal="true"
            aria-label={`堆叠展开视图：${stack.title || "堆叠"}`}
            data-canvas-no-zoom
            className="fixed inset-0 flex flex-col"
            style={{
                zIndex: Math.max(overlayLayer.zIndex, 1280),
                background: isDark ? "rgba(9, 9, 11, 0.72)" : "rgba(248, 250, 252, 0.74)",
                backdropFilter: "blur(12px)",
                WebkitBackdropFilter: "blur(12px)",
            }}
            onPointerDown={(e) => {
                if (e.target === e.currentTarget && e.button === 0) onClose();
            }}
        >
            {/* 顶部操作条 */}
            <div className="flex shrink-0 items-center justify-center px-4 pt-5">
                <div
                    className={`flex flex-wrap items-center gap-1.5 rounded-2xl border px-3 py-1.5 shadow-lg ${CANVAS_GLASS_BACKDROP_CLASS}`}
                    style={{
                        background: isDark ? "rgba(24, 24, 27, 0.9)" : "rgba(255, 255, 255, 0.94)",
                        borderColor,
                        color: theme.node.text,
                    }}
                    onPointerDown={(e) => e.stopPropagation()}
                >
                    <span className="inline-flex items-center gap-1.5 px-1.5 text-xs font-semibold">
                        <Layers className="size-3.5 opacity-75" />
                        <span className="max-w-[180px] truncate">{stack.title || "堆叠"}</span>
                        <span
                            className="rounded-full px-1.5 py-0.5 text-[10.5px] font-medium tabular-nums"
                            style={{ background: isDark ? "rgba(255,255,255,0.1)" : "rgba(15,23,42,0.07)" }}
                        >
                            {members.length}
                        </span>
                    </span>
                    <span className="h-4 w-px opacity-20" style={{ background: theme.node.text }} />
                    {onSendMembersToAgent ? (
                        <button
                            type="button"
                            onClick={() => {
                                onSendMembersToAgent(members);
                                onClose();
                            }}
                            className="inline-flex h-7 cursor-pointer items-center gap-1 rounded-lg px-2 text-xs transition-colors hover:bg-black/5 dark:hover:bg-white/10"
                        >
                            <AtSign className="size-3.5 opacity-80" />
                            <span>加入对话</span>
                        </button>
                    ) : null}
                    {onBatchDownloadMembers && downloadableCount > 0 ? (
                        <button
                            type="button"
                            onClick={() => onBatchDownloadMembers(members)}
                            className="inline-flex h-7 cursor-pointer items-center gap-1 rounded-lg px-2 text-xs transition-colors hover:bg-black/5 dark:hover:bg-white/10"
                        >
                            <Download className="size-3.5 opacity-80" />
                            <span>全部下载</span>
                        </button>
                    ) : null}
                    {!readOnly ? (
                        <button
                            type="button"
                            onClick={() => onUnstack(stack.id)}
                            className="inline-flex h-7 cursor-pointer items-center gap-1 rounded-lg px-2 text-xs transition-colors hover:bg-black/5 dark:hover:bg-white/10"
                        >
                            <Ungroup className="size-3.5 opacity-80" />
                            <span>取消堆叠</span>
                        </button>
                    ) : null}
                    <span className="h-4 w-px opacity-20" style={{ background: theme.node.text }} />
                    <button
                        type="button"
                        onClick={onClose}
                        className="inline-flex h-7 cursor-pointer items-center gap-1 rounded-lg px-2.5 text-xs font-medium transition-opacity hover:opacity-90"
                        style={{
                            background: theme.node.text,
                            color: isDark ? "#09090b" : "#ffffff",
                        }}
                    >
                        <span>完成</span>
                        <X className="size-3" />
                    </button>
                </div>
            </div>

            {/* 中间卡片流 */}
            <div
                className="flex min-h-0 flex-1 overflow-y-auto px-8 py-6"
                onPointerDown={(e) => {
                    if (e.target === e.currentTarget && e.button === 0) onClose();
                }}
            >
                <div
                    ref={rowRef}
                    className="m-auto flex max-w-full flex-wrap items-start justify-center gap-6"
                    onPointerDown={(e) => {
                        if (e.target === e.currentTarget && e.button === 0) onClose();
                    }}
                >
                    {members.map((member, index) => {
                        const Icon = getCanvasNodeIcon(member.type);
                        const ratio = Math.max(0.55, Math.min(2, (member.width || 1) / Math.max(1, member.height || 1)));
                        const cardW = Math.round(cardH * ratio);
                        const isCover = index === 0;
                        return (
                            <div
                                key={member.id}
                                data-stack-focus-card={member.id}
                                onPointerDown={(e) => handleCardPointerDown(e, member)}
                                onPointerMove={handleCardPointerMove}
                                onPointerUp={handleCardPointerUp}
                                onPointerCancel={handleCardPointerCancel}
                                className="group flex cursor-grab flex-col gap-1.5 select-none active:cursor-grabbing"
                                style={{ width: cardW, touchAction: "none" }}
                            >
                                <div className="flex h-5 items-center justify-between gap-1 px-0.5 text-xs" style={{ color: theme.node.muted }}>
                                    <span className="flex min-w-0 items-center gap-1">
                                        <Icon className="size-3.5 shrink-0 opacity-75" />
                                        <span className="truncate font-medium" style={{ color: theme.node.text }}>
                                            {member.title || "节点"}
                                        </span>
                                    </span>
                                    {!readOnly ? (
                                        <span className="flex shrink-0 items-center gap-0.5 opacity-0 transition-opacity group-hover:opacity-100">
                                            {!isCover ? (
                                                <button
                                                    type="button"
                                                    title="设为堆叠封面"
                                                    onClick={() => onPromoteCover(stack.id, member.id)}
                                                    className="grid size-5 cursor-pointer place-items-center rounded hover:bg-black/10 dark:hover:bg-white/10"
                                                >
                                                    <Star className="size-3" />
                                                </button>
                                            ) : null}
                                            <button
                                                type="button"
                                                title="移出到画布右侧"
                                                onClick={() => onTakeMember(stack.id, member.id)}
                                                className="grid size-5 cursor-pointer place-items-center rounded hover:bg-black/10 dark:hover:bg-white/10"
                                            >
                                                <ExternalLink className="size-3" />
                                            </button>
                                        </span>
                                    ) : null}
                                </div>
                                <div
                                    className="relative overflow-hidden rounded-xl border shadow-md transition-shadow group-hover:shadow-xl"
                                    style={{
                                        width: cardW,
                                        height: cardH,
                                        borderColor,
                                        background: theme.node.panel,
                                    }}
                                >
                                    <StackCardFace node={member} />
                                    {isCover ? (
                                        <span
                                            className="pointer-events-none absolute left-2 top-2 rounded-md px-1.5 py-0.5 text-[10px] font-medium backdrop-blur-md"
                                            style={{
                                                background: isDark ? "rgba(9,9,11,0.72)" : "rgba(255,255,255,0.86)",
                                                color: theme.node.text,
                                                border: `1px solid ${borderColor}`,
                                            }}
                                        >
                                            封面
                                        </span>
                                    ) : null}
                                </div>
                            </div>
                        );
                    })}
                </div>
            </div>

            {/* 底部轻提示 */}
            <div className="pointer-events-none flex shrink-0 justify-center pb-5">
                <div
                    className={`rounded-full border px-3.5 py-1.5 text-xs shadow-sm ${CANVAS_GLASS_BACKDROP_CLASS}`}
                    style={{
                        background: isDark ? "rgba(24, 24, 27, 0.85)" : "rgba(255, 255, 255, 0.9)",
                        borderColor,
                        color: theme.node.muted,
                    }}
                >
                    {readOnly ? "轻点卡片预览 · 按 Esc 或点空白处收起" : "拖动卡片即可放回画布任意位置 · 轻点预览 · Esc 收起"}
                </div>
            </div>
        </div>,
        document.body,
    );
}
