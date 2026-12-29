import { useEffect, useRef, useState } from "react";
import type { MouseEvent, PointerEvent } from "react";
import { createPortal } from "react-dom";

import { ChevronLeft, ChevronRight, FileText, Image as ImageIcon, Layers, Music2, Video, Wrench } from "lucide-react";
import { canvasNodeChipTone, canvasThemes, CANVAS_GLASS_BACKDROP_CLASS } from "@/shared/lib/canvas-theme";
import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { resolveResourceDisplayUrl } from "@/shared/api/resource-access";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { formatReferenceMentionLabel } from "@/features/canvas/lib/canvas-prompt-tokens";
import { hydrateCanvasVideoPreview, peekCanvasVideoPreview } from "@/features/canvas/services/canvas-video-preview";
import { setCanvasAgentHoverHighlight } from "./canvas-agent-hover-highlight";
import { type CanvasResourceReference } from "../utils/canvas-resource-references";
import {
    dismissReferenceChipHoverPreview,
    scheduleReferenceChipHoverPreview,
    updateHoverPreviewImageIfActive,
} from "../primitives/canvas-mention-hover-preview";
import { CanvasVideoPosterThumb } from "./canvas-video-poster-thumb";

const VIDEO_CHIP_PLACEHOLDER_NODE: CanvasNodeData = {
    id: "__chip-video-poster__",
    type: CanvasNodeType.Video,
    title: "视频",
    position: { x: 0, y: 0 },
    width: 160,
    height: 90,
};

type CanvasThemeTokens = (typeof canvasThemes)[keyof typeof canvasThemes];

function isLikelyVideoMediaUrl(url: string, mimeType?: string) {
    if (url.startsWith("data:image/")) return false;
    if (mimeType?.toLowerCase().startsWith("video/")) return true;
    const clean = url.split(/[?#]/, 1)[0].toLowerCase();
    return /\.(mp4|webm|mov|m4v|ogg|ogv)$/.test(clean);
}

const UUID_FILE_NAME_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}(?:\.[a-z0-9]+)?$/i;

function readableMentionSummary(reference: CanvasResourceReference): string {
    const raw = (reference.text || reference.title || "").trim();
    if (raw && !UUID_FILE_NAME_PATTERN.test(raw)) return raw;
    if (reference.kind === "image") return "图片素材";
    if (reference.kind === "video") return "视频素材";
    if (reference.kind === "audio") return "音频素材";
    return "文本节点";
}

type MentionSkillCandidate = {
    id: string;
    name: string;
    description?: string;
};

/** 提示词芯片输入框的 DOM 序列化、提及菜单与参考资源预览辅助。 */
export function MentionMenu({
    rect,
    references,
    skills = [],
    query = "",
    activeIndex,
    theme,
    title,
    onSelect,
    onSelectSkill,
}: {
    rect: DOMRect | null;
    references: CanvasResourceReference[];
    skills?: readonly MentionSkillCandidate[];
    query?: string;
    activeIndex: number;
    theme: CanvasThemeTokens;
    title?: string;
    onSelect: (reference: CanvasResourceReference) => void;
    onSelectSkill?: (skill: MentionSkillCandidate) => void;
}) {
    const selectedRef = useRef(false);
    const activeItemRef = useRef<HTMLButtonElement | null>(null);
    const isDark = theme.canvas.background === canvasThemes.dark.canvas.background;
    const colorTheme = isDark ? "dark" : "light";
    const hasRefs = references.length > 0;
    const hasSkills = skills.length > 0 && Boolean(onSelectSkill);
    const isDrilldownRoot = !query.trim() && hasSkills;
    const [drillLayer, setDrillLayer] = useState<"root" | "nodes" | "skills">("root");

    useEffect(() => {
        if (!isDrilldownRoot) setDrillLayer("root");
    }, [isDrilldownRoot]);

    useEffect(() => {
        activeItemRef.current?.scrollIntoView?.({ block: "nearest" });
    }, [activeIndex, drillLayer, references, skills]);

    const selectReference = (reference: CanvasResourceReference) => {
        if (selectedRef.current) return;
        selectedRef.current = true;
        onSelect(reference);
    };
    const selectSkill = (skill: MentionSkillCandidate) => {
        if (selectedRef.current || !onSelectSkill) return;
        selectedRef.current = true;
        onSelectSkill(skill);
    };
    const stopCanvasInteraction = (event: PointerEvent | MouseEvent) => {
        event.stopPropagation();
    };

    const borderColor = isDark ? "rgba(255, 255, 255, 0.10)" : "rgba(24, 24, 27, 0.10)";
    const activeBg = isDark ? "rgba(255, 255, 255, 0.095)" : "rgba(24, 24, 27, 0.075)";
    const skillIconBg = isDark ? "rgba(255, 255, 255, 0.065)" : "rgba(24, 24, 27, 0.05)";
    const surfaceBg = isDark ? "rgba(24, 24, 27, 0.94)" : "rgba(255, 255, 255, 0.95)";
    const footerBg = isDark ? "rgba(255, 255, 255, 0.025)" : "rgba(24, 24, 27, 0.025)";
    const panelShadow = isDark
        ? "0 24px 56px rgba(0, 0, 0, 0.58), 0 2px 10px rgba(0, 0, 0, 0.34)"
        : "0 18px 46px rgba(15, 23, 42, 0.12), 0 2px 8px rgba(15, 23, 42, 0.05)";

    const renderReferenceRow = (reference: CanvasResourceReference, index: number) => {
        const displayLabel = formatReferenceMentionLabel(reference.label, reference.mentionToken);
        const tone = canvasNodeChipTone(reference.kind, colorTheme);
        const active = index === activeIndex;
        return (
            <button
                key={reference.id}
                ref={active ? activeItemRef : undefined}
                type="button"
                className="flex h-9 w-full min-w-0 shrink-0 cursor-pointer items-center gap-2 rounded-[9px] px-2 text-left transition-colors hover:bg-black/[0.055] dark:hover:bg-white/[0.065]"
                style={{ background: active ? activeBg : undefined, color: theme.node.text }}
                onPointerDown={(event) => {
                    event.preventDefault();
                    event.stopPropagation();
                    selectReference(reference);
                }}
                onClick={(event) => {
                    event.preventDefault();
                    event.stopPropagation();
                    selectReference(reference);
                }}
            >
                <ReferencePreview reference={reference} colorTheme={colorTheme} />
                <span className="shrink-0 whitespace-nowrap text-xs font-semibold" style={{ color: tone.color }}>
                    {displayLabel}
                </span>
                <span className="min-w-0 flex-1 truncate text-[11.5px]" style={{ color: theme.node.muted }}>
                    {readableMentionSummary(reference)}
                </span>
            </button>
        );
    };

    const renderSkillRow = (skill: MentionSkillCandidate, flatIndex: number) => {
        const active = flatIndex === activeIndex;
        return (
            <button
                key={`skill:${skill.id}`}
                ref={active ? activeItemRef : undefined}
                type="button"
                className="flex h-9 w-full min-w-0 shrink-0 cursor-pointer items-center gap-2 rounded-[9px] px-2 text-left transition-colors hover:bg-black/[0.055] dark:hover:bg-white/[0.065]"
                style={{ background: active ? activeBg : undefined, color: theme.node.text }}
                onPointerDown={(event) => {
                    event.preventDefault();
                    event.stopPropagation();
                    selectSkill(skill);
                }}
                onClick={(event) => {
                    event.preventDefault();
                    event.stopPropagation();
                    selectSkill(skill);
                }}
            >
                <span
                    className="grid size-6 shrink-0 place-items-center rounded-[6px]"
                    style={{ background: skillIconBg, color: theme.node.muted }}
                >
                    <Wrench className="size-3.5" strokeWidth={1.8} />
                </span>
                <span className="shrink-0 whitespace-nowrap text-xs font-semibold" style={{ color: theme.node.text }}>
                    {skill.name}
                </span>
                {skill.description ? (
                    <span className="min-w-0 flex-1 truncate text-[11.5px]" style={{ color: theme.node.muted }}>
                        {skill.description}
                    </span>
                ) : null}
            </button>
        );
    };

    // 统一按展开后高度计算上下方向，彻底避免底部输入时二级列表掉出屏幕底边
    const menuWidth = 308;
    const maxListHeight = 248;
    const activeItemCount = isDrilldownRoot
        ? drillLayer === "root"
            ? (hasRefs ? 1 : 0) + (hasSkills ? 1 : 0)
            : drillLayer === "nodes"
              ? references.length
              : skills.length
        : references.length + (hasSkills ? skills.length : 0);
    const headerHeight = (isDrilldownRoot && drillLayer !== "root") ? 34 : title ? 26 : 0;
    const footerHeight = 29;
    const estimatedHeight = Math.min(maxListHeight, activeItemCount * 38 + 12) + headerHeight + footerHeight;
    // 在根层也预留足够高度判断方向，确保点进第二层时始终稳稳向上展开
    const placementCheckHeight = isDrilldownRoot && drillLayer === "root" ? Math.max(estimatedHeight, 260) : estimatedHeight;
    const gap = 6;
    const anchor = rect || { left: 16, top: 16, right: 16, bottom: 16, width: 0, height: 0 };
    const left = clamp(anchor.left, 8, window.innerWidth - menuWidth - 8);
    const showAbove = anchor.bottom + gap + placementCheckHeight > window.innerHeight && anchor.top - gap - estimatedHeight >= 8;
    const top = clamp(showAbove ? anchor.top - gap - estimatedHeight : anchor.bottom + gap, 8, window.innerHeight - estimatedHeight - 8);

    // 单浮层内分层钻取模式（第一层选分类 -> 同浮层进入第二层列表）
    if (isDrilldownRoot) {
        return createPortal(
            <div
                data-canvas-resource-mention-menu="true"
                className={`fixed z-[1300] w-[308px] overflow-hidden rounded-[14px] border shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
                style={{ left, top, background: surfaceBg, borderColor, color: theme.node.text, boxShadow: panelShadow }}
                onPointerDown={stopCanvasInteraction}
                onMouseDown={stopCanvasInteraction}
                onClick={(event) => event.stopPropagation()}
            >
                {drillLayer !== "root" ? (
                    <div
                        className="flex h-[34px] items-center justify-between border-b px-2"
                        style={{ borderColor }}
                    >
                        <button
                            type="button"
                            className="inline-flex cursor-pointer items-center gap-1 rounded-md px-1.5 py-1 !text-[12.5px] font-medium transition-colors hover:bg-black/[0.055] dark:hover:bg-white/[0.065]"
                            style={{ color: theme.node.text }}
                            onPointerDown={(event) => {
                                event.preventDefault();
                                event.stopPropagation();
                                setDrillLayer("root");
                            }}
                        >
                            <ChevronLeft className="size-3.5" style={{ color: theme.node.muted }} />
                            <span className="text-[12.5px] font-medium">{drillLayer === "nodes" ? "画布节点" : "创作技能"}</span>
                        </button>
                        <span className="pr-1.5 text-[11px] tabular-nums" style={{ color: theme.node.faint }}>
                            {drillLayer === "nodes" ? `${references.length} 项` : `${skills.length} 项`}
                        </span>
                    </div>
                ) : null}

                <div className="flex max-h-[248px] flex-col gap-0.5 overflow-y-auto p-1.5">
                    {drillLayer === "root" ? (
                        <>
                            {hasRefs ? (
                                <button
                                    type="button"
                                    className="flex h-[34px] w-full cursor-pointer items-center justify-between gap-2 rounded-[9px] px-2 text-left !text-[12.5px] font-medium transition-colors hover:bg-black/[0.055] dark:hover:bg-white/[0.065]"
                                    style={{ color: theme.node.text }}
                                    onPointerDown={(event) => {
                                        event.preventDefault();
                                        event.stopPropagation();
                                        setDrillLayer("nodes");
                                    }}
                                >
                                    <span className="flex items-center gap-2">
                                        <Layers className="size-3.5 shrink-0" strokeWidth={1.8} style={{ color: theme.node.muted }} />
                                        <span className="text-[12.5px] font-medium leading-4">画布节点</span>
                                    </span>
                                    <span className="flex items-center gap-1 text-[11px] tabular-nums" style={{ color: theme.node.faint }}>
                                        <span>{references.length}</span>
                                        <ChevronRight className="size-3.5" />
                                    </span>
                                </button>
                            ) : null}
                            {hasSkills ? (
                                <button
                                    type="button"
                                    className="flex h-[34px] w-full cursor-pointer items-center justify-between gap-2 rounded-[9px] px-2 text-left !text-[12.5px] font-medium transition-colors hover:bg-black/[0.055] dark:hover:bg-white/[0.065]"
                                    style={{ color: theme.node.text }}
                                    onPointerDown={(event) => {
                                        event.preventDefault();
                                        event.stopPropagation();
                                        setDrillLayer("skills");
                                    }}
                                >
                                    <span className="flex items-center gap-2">
                                        <Wrench className="size-3.5 shrink-0" strokeWidth={1.8} style={{ color: theme.node.muted }} />
                                        <span className="text-[12.5px] font-medium leading-4">创作技能</span>
                                    </span>
                                    <span className="flex items-center gap-1 text-[11px] tabular-nums" style={{ color: theme.node.faint }}>
                                        <span>{skills.length}</span>
                                        <ChevronRight className="size-3.5" />
                                    </span>
                                </button>
                            ) : null}
                        </>
                    ) : drillLayer === "nodes" ? (
                        references.map((reference, index) => renderReferenceRow(reference, index))
                    ) : (
                        skills.map((skill, idx) => renderSkillRow(skill, references.length + idx))
                    )}
                </div>

                <div
                    className="flex items-center justify-between border-t px-2.5 py-1.5 text-[10.5px]"
                    style={{ borderColor, background: footerBg, color: theme.node.faint }}
                >
                    <span>{drillLayer === "root" ? "选择分类或继续输入搜词" : "点击直接插入"}</span>
                    <span>{drillLayer === "root" ? "Esc 关闭" : "↑↓ 选择 · ↵ 插入"}</span>
                </div>
            </div>,
            document.body,
        );
    }

    // 有搜索关键词或无技能时，直接展示紧凑单层/分层结果列表
    const showSections = hasSkills;

    return createPortal(
        <div
            data-canvas-resource-mention-menu="true"
            className={`fixed z-[1300] w-[308px] overflow-hidden rounded-[14px] border shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
            style={{ left, top, background: surfaceBg, borderColor, color: theme.node.text, boxShadow: panelShadow }}
            onPointerDown={stopCanvasInteraction}
            onMouseDown={stopCanvasInteraction}
            onClick={(event) => {
                event.stopPropagation();
            }}
        >
            {title ? (
                <div className="px-3 pb-0.5 pt-2 text-[11px] font-medium" style={{ color: theme.node.muted }}>
                    {title}
                </div>
            ) : null}
            <div className="flex max-h-[248px] flex-col gap-0.5 overflow-y-auto p-1.5">
                {hasRefs ? (
                    <>
                        {showSections ? (
                            <div className="px-2 pb-0.5 pt-1 text-[10.5px] font-medium leading-4" style={{ color: theme.node.faint }}>
                                画布节点
                            </div>
                        ) : null}
                        {references.map((reference, index) => renderReferenceRow(reference, index))}
                    </>
                ) : null}

                {hasRefs && hasSkills ? (
                    <div className="mx-1.5 my-1 h-px shrink-0" style={{ background: borderColor }} />
                ) : null}

                {hasSkills ? (
                    <>
                        <div className="px-2 pb-0.5 pt-1 text-[10.5px] font-medium leading-4" style={{ color: theme.node.faint }}>
                            创作技能
                        </div>
                        {skills.map((skill, idx) => renderSkillRow(skill, references.length + idx))}
                    </>
                ) : null}
            </div>
            <div
                className="flex items-center justify-between border-t px-2.5 py-1.5 text-[10.5px]"
                style={{ borderColor, background: footerBg, color: theme.node.faint }}
            >
                <span>{hasSkills ? "引用画布节点 / 技能" : "引用画布节点"}</span>
                <span>↑↓ 选择 · ↵ 插入</span>
            </div>
        </div>,
        document.body,
    );
}

function ReferencePreview({ reference, colorTheme }: { reference: CanvasResourceReference; colorTheme: "light" | "dark" }) {
    const previewUrl = useResourceAccessUrl(reference.storageKey, reference.previewUrl, {
        variant: "original",
        enabled: reference.kind === "image",
    });
    const tone = canvasNodeChipTone(reference.kind, colorTheme);
    if (reference.kind === "image" && previewUrl) {
        return <img src={previewUrl} alt="" className="size-6 shrink-0 rounded-[6px] object-cover" />;
    }
    if (reference.kind === "video") {
        return (
            <CanvasVideoPosterThumb
                storageKey={reference.storageKey}
                fallbackUrl={reference.previewUrl}
                alt=""
                className="size-6 shrink-0 rounded-[6px] bg-black object-cover"
                fallbackIcon={
                    <span className="grid size-6 shrink-0 place-items-center rounded-[6px]" style={{ background: tone.background, color: tone.color }}>
                        <Video className="size-3.5" />
                    </span>
                }
            />
        );
    }
    const Icon = reference.kind === "audio" ? Music2 : reference.kind === "image" ? ImageIcon : FileText;
    return (
        <span className="grid size-6 shrink-0 place-items-center rounded-[6px]" style={{ background: tone.background, color: tone.color }}>
            <Icon className="size-3.5" />
        </span>
    );
}

/** 原地同步芯片内联缩略图与预览地址，避免聚焦编辑期间因参考图更新而重置光标。 */
export function syncReferenceChipPreview(chip: HTMLElement, reference: CanvasResourceReference) {
    if (reference.kind !== "image" && reference.kind !== "video") return;
    const nextUrl = reference.previewUrl?.trim() || "";
    if (!nextUrl || (reference.kind === "video" && isLikelyVideoMediaUrl(nextUrl, reference.mimeType))) return;
    if (chip.dataset.refPreviewUrl === nextUrl) return;
    chip.dataset.refPreviewUrl = nextUrl;
    const existingThumb = chip.querySelector<HTMLImageElement>("[data-canvas-ref-thumb='true']");
    if (existingThumb) {
        existingThumb.src = nextUrl;
    } else {
        const thumb = document.createElement("img");
        thumb.src = nextUrl;
        thumb.alt = reference.title || chip.dataset.refLabel || "";
        thumb.draggable = false;
        thumb.dataset.canvasRefThumb = "true";
        thumb.className = "h-[18px] w-[18px] shrink-0 rounded-[3px] object-cover";
        chip.appendChild(thumb);
        chip.classList.add("cursor-pointer");
    }
    updateHoverPreviewImageIfActive(chip, nextUrl);
}

type ReferenceChipOptions = {
    /** 传入时在芯片尾部追加轻量 hover 移除按钮，仅由对话输入区等显式开启的场景启用。 */
    onRemove?: (chip: HTMLElement, reference: CanvasResourceReference) => void;
};

/** 创建统一内联资源引用胶囊：文字标签在前，图片/视频封面 18×18 缩略图紧随其后，支持点击大图、180ms 悬停浮层与画布节点同步高亮。 */
export function createReferenceChip(
    reference: CanvasResourceReference,
    theme: CanvasThemeTokens,
    onImagePreview: (url: string) => void,
    options?: ReferenceChipOptions,
) {
    const wrapper = document.createElement("span");
    wrapper.contentEditable = "false";
    const displayLabel = formatReferenceMentionLabel(reference.label, reference.mentionToken);
    wrapper.dataset.refLabel = displayLabel;
    wrapper.dataset.refNodeId = reference.nodeId;
    wrapper.dataset.refKind = reference.kind;
    wrapper.dataset.canvasRefChip = "true";
    const colorTheme = theme.canvas.background === canvasThemes.dark.canvas.background ? "dark" : "light";
    const chipTone = canvasNodeChipTone(reference.kind, colorTheme);
    wrapper.className = "group/ref-chip mx-0.5 inline-flex max-w-48 select-none items-center gap-1 rounded-md border px-1.5 py-0.5 text-xs font-medium leading-none align-middle transition-colors";
    wrapper.style.background = chipTone.background;
    wrapper.style.borderColor = chipTone.borderColor;
    wrapper.style.color = chipTone.color;
    wrapper.title = reference.text || reference.title || displayLabel;

    wrapper.addEventListener("mouseenter", () => {
        wrapper.style.background = chipTone.hoverBackground;
        wrapper.style.borderColor = chipTone.hoverBorderColor;
    });
    wrapper.addEventListener("mouseleave", () => {
        wrapper.style.background = chipTone.background;
        wrapper.style.borderColor = chipTone.borderColor;
    });

    const labelEl = document.createElement("span");
    labelEl.className = "truncate";
    labelEl.textContent = displayLabel;
    wrapper.appendChild(labelEl);

    let removeButton: HTMLButtonElement | null = null;
    if (options?.onRemove) {
        removeButton = document.createElement("button");
        removeButton.type = "button";
        removeButton.dataset.canvasRefRemove = "true";
        removeButton.setAttribute("aria-label", `移除引用 ${displayLabel}`);
        removeButton.title = "移除引用";
        removeButton.textContent = "×";
        removeButton.className = "ml-0.5 inline-flex size-3.5 shrink-0 cursor-pointer items-center justify-center rounded text-[11px] leading-none opacity-45 transition-opacity hover:bg-black/10 hover:opacity-100 group-hover/ref-chip:opacity-85 dark:hover:bg-white/15";
        removeButton.addEventListener("pointerdown", (event) => {
            event.preventDefault();
            event.stopPropagation();
        });
        removeButton.addEventListener("click", (event) => {
            event.preventDefault();
            event.stopPropagation();
            dismissReferenceChipHoverPreview(wrapper);
            if (reference.nodeId) setCanvasAgentHoverHighlight(null);
            options.onRemove?.(wrapper, reference);
        });
    }

    const appendThumbOrBeforeRemove = (thumb: HTMLImageElement) => {
        if (removeButton && removeButton.parentElement === wrapper) {
            wrapper.insertBefore(thumb, removeButton);
        } else {
            wrapper.appendChild(thumb);
        }
    };

    if (reference.nodeId) {
        wrapper.addEventListener("mouseenter", () => {
            setCanvasAgentHoverHighlight(reference.nodeId);
        });
        wrapper.addEventListener("mouseleave", () => {
            setCanvasAgentHoverHighlight(null);
        });
        wrapper.addEventListener("pointerdown", () => {
            setCanvasAgentHoverHighlight(null);
        });
    }

    if (reference.kind === "image" || reference.kind === "video") {
        let thumbImg: HTMLImageElement | null = null;
        let videoFallbackAttempted = false;

        const getPreviewUrl = () => wrapper.dataset.refPreviewUrl || "";

        const mountThumb = (url: string) => {
            if (!url) return;
            wrapper.dataset.refPreviewUrl = url;
            if (!thumbImg) {
                thumbImg = document.createElement("img");
                thumbImg.alt = reference.title || displayLabel;
                thumbImg.draggable = false;
                thumbImg.dataset.canvasRefThumb = "true";
                thumbImg.className = "h-[18px] w-[18px] shrink-0 rounded-[3px] object-cover";
                if (reference.kind === "video") {
                    thumbImg.addEventListener("error", () => {
                        thumbImg?.remove();
                        thumbImg = null;
                        delete wrapper.dataset.refPreviewUrl;
                        wrapper.classList.remove("cursor-pointer");
                        if (!videoFallbackAttempted) {
                            videoFallbackAttempted = true;
                            hydrateVideoPoster();
                        }
                    });
                }
                appendThumbOrBeforeRemove(thumbImg);
            }
            thumbImg.src = url;
            if (reference.kind === "image") wrapper.classList.add("cursor-pointer");
            updateHoverPreviewImageIfActive(wrapper, url);
        };

        const hydrateVideoPoster = () => {
            const rawUrl = reference.previewUrl?.trim() || "";
            const resolveSource = reference.storageKey
                ? resolveResourceDisplayUrl(reference.storageKey, rawUrl).catch(() => rawUrl)
                : Promise.resolve(rawUrl);
            void resolveSource.then((sourceUrl) => {
                if (!sourceUrl || !wrapper.isConnected) return;
                const cached = peekCanvasVideoPreview(sourceUrl);
                if (cached) {
                    mountThumb(cached);
                    return;
                }
                return hydrateCanvasVideoPreview(VIDEO_CHIP_PLACEHOLDER_NODE, sourceUrl)
                    .then((posterUrl) => {
                        if (posterUrl && wrapper.isConnected) mountThumb(posterUrl);
                    })
                    .catch(() => undefined);
            });
        };

        if (reference.kind === "image") {
            const initialUrl = reference.previewUrl?.trim() || "";
            if (initialUrl) mountThumb(initialUrl);
            if (reference.storageKey) {
                void resolveResourceDisplayUrl(reference.storageKey, initialUrl)
                    .then((resolved) => {
                        if (!resolved || resolved === getPreviewUrl()) return;
                        if (wrapper.isConnected) mountThumb(resolved);
                    })
                    .catch(() => undefined);
            }
            wrapper.addEventListener("click", (event) => {
                const url = getPreviewUrl();
                if (!url) return;
                event.preventDefault();
                event.stopPropagation();
                dismissReferenceChipHoverPreview(wrapper, { suppressAnchor: true, resetWarm: true });
                onImagePreview(url);
            });
        } else {
            const rawPreview = reference.previewUrl?.trim() || "";
            const cachedPoster = rawPreview ? peekCanvasVideoPreview(rawPreview) : undefined;
            const directPoster = cachedPoster || (rawPreview && !isLikelyVideoMediaUrl(rawPreview, reference.mimeType) ? rawPreview : "");
            if (directPoster) {
                mountThumb(directPoster);
            } else if (reference.storageKey || rawPreview) {
                videoFallbackAttempted = true;
                hydrateVideoPoster();
            }
        }

        wrapper.addEventListener("mouseenter", () => {
            if (!getPreviewUrl()) return;
            scheduleReferenceChipHoverPreview({
                anchor: wrapper,
                getPreviewUrl,
                kind: reference.kind,
                label: displayLabel,
                subtitle: reference.title,
                theme,
            });
        });
        wrapper.addEventListener("mouseleave", () => {
            dismissReferenceChipHoverPreview(wrapper);
        });
        wrapper.addEventListener("pointerdown", () => {
            dismissReferenceChipHoverPreview(wrapper, { suppressAnchor: true, resetWarm: true });
        });
    } else if (reference.kind === "text" && reference.text?.trim()) {
        const textPreview = reference.text.trim();
        wrapper.addEventListener("mouseenter", () => {
            scheduleReferenceChipHoverPreview({
                anchor: wrapper,
                textPreview,
                kind: "text",
                label: displayLabel,
                subtitle: reference.title,
                theme,
            });
        });
        wrapper.addEventListener("mouseleave", () => {
            dismissReferenceChipHoverPreview(wrapper);
        });
        wrapper.addEventListener("pointerdown", () => {
            dismissReferenceChipHoverPreview(wrapper, { suppressAnchor: true, resetWarm: true });
        });
    }

    if (removeButton) {
        wrapper.appendChild(removeButton);
    }

    return wrapper;
}

export type SkillSlashCandidate = {
    id: string;
    name: string;
    description?: string;
    source: "system" | "user";
};

/** 句中 `/` 或 `、` 触发的轻量技能点名浮层。 */
export function SkillSlashMenu({
    rect,
    skills,
    activeIndex,
    theme,
    onSelect,
}: {
    rect: DOMRect | null;
    skills: SkillSlashCandidate[];
    activeIndex: number;
    theme: CanvasThemeTokens;
    onSelect: (skill: SkillSlashCandidate) => void;
}) {
    const selectedRef = useRef(false);
    const activeItemRef = useRef<HTMLButtonElement | null>(null);
    const isDark = theme.canvas.background === canvasThemes.dark.canvas.background;

    useEffect(() => {
        activeItemRef.current?.scrollIntoView?.({ block: "nearest" });
    }, [activeIndex, skills]);

    const selectSkill = (skill: SkillSlashCandidate) => {
        if (selectedRef.current) return;
        selectedRef.current = true;
        onSelect(skill);
    };
    const stopCanvasInteraction = (event: PointerEvent | MouseEvent) => {
        event.stopPropagation();
    };
    const menuWidth = 312;
    const maxListHeight = 228;
    const footerHeight = 29;
    const menuHeight = Math.min(maxListHeight, Math.max(1, skills.length) * 44 + 12) + footerHeight;
    const gap = 6;
    const anchor = rect || { left: 16, top: 16, right: 16, bottom: 16, width: 0, height: 0 };
    const left = clamp(anchor.left, 8, window.innerWidth - menuWidth - 8);
    const showAbove = anchor.bottom + gap + menuHeight > window.innerHeight && anchor.top - gap - menuHeight >= 8;
    const top = clamp(showAbove ? anchor.top - gap - menuHeight : anchor.bottom + gap, 8, window.innerHeight - menuHeight - 8);
    const borderColor = isDark ? "rgba(255, 255, 255, 0.10)" : "rgba(24, 24, 27, 0.10)";

    return createPortal(
        <div
            data-canvas-skill-slash-menu="true"
            className={`fixed z-[1300] w-[312px] overflow-hidden rounded-[14px] border shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
            style={{
                left,
                top,
                background: isDark ? "rgba(24, 24, 27, 0.94)" : "rgba(255, 255, 255, 0.95)",
                borderColor,
                color: theme.node.text,
                boxShadow: isDark
                    ? "0 24px 56px rgba(0, 0, 0, 0.58), 0 2px 10px rgba(0, 0, 0, 0.34)"
                    : "0 18px 46px rgba(15, 23, 42, 0.12), 0 2px 8px rgba(15, 23, 42, 0.05)",
            }}
            onPointerDown={stopCanvasInteraction}
            onMouseDown={stopCanvasInteraction}
            onClick={(event) => event.stopPropagation()}
        >
            <div className="flex max-h-[228px] flex-col gap-0.5 overflow-y-auto p-1.5">
                {skills.map((skill, index) => {
                    const active = index === activeIndex;
                    return (
                        <button
                            key={skill.id}
                            ref={active ? activeItemRef : undefined}
                            type="button"
                            className="flex w-full min-w-0 shrink-0 cursor-pointer items-center gap-2 rounded-[9px] px-2 py-1.5 text-left transition-colors hover:bg-black/[0.055] dark:hover:bg-white/[0.065]"
                            style={{
                                background: active
                                    ? isDark
                                        ? "rgba(255, 255, 255, 0.095)"
                                        : "rgba(24, 24, 27, 0.075)"
                                    : undefined,
                                color: theme.node.text,
                            }}
                            onPointerDown={(event) => {
                                event.preventDefault();
                                event.stopPropagation();
                                selectSkill(skill);
                            }}
                            onClick={(event) => {
                                event.preventDefault();
                                event.stopPropagation();
                                selectSkill(skill);
                            }}
                        >
                            <span
                                className="grid size-6 shrink-0 place-items-center rounded-[6px]"
                                style={{
                                    background: isDark ? "rgba(139, 92, 246, 0.16)" : "rgba(124, 58, 237, 0.10)",
                                    color: isDark ? "#c4b5fd" : "#6d28d9",
                                }}
                            >
                                <Wrench className="size-3.5" />
                            </span>
                            <span className="min-w-0 flex-1">
                                <span className="flex items-center gap-1.5">
                                    <span className="truncate text-xs font-semibold">{skill.name}</span>
                                    <span className="shrink-0 text-[10px]" style={{ color: theme.node.faint }}>
                                        {skill.source === "user" ? "我的" : "通用"}
                                    </span>
                                </span>
                                {skill.description ? (
                                    <span className="block truncate text-[11px]" style={{ color: theme.node.muted }}>
                                        {skill.description}
                                    </span>
                                ) : null}
                            </span>
                        </button>
                    );
                })}
            </div>
            <div
                className="flex items-center justify-between border-t px-2.5 py-1.5 text-[10.5px]"
                style={{
                    borderColor,
                    background: isDark ? "rgba(255, 255, 255, 0.025)" : "rgba(24, 24, 27, 0.025)",
                    color: theme.node.faint,
                }}
            >
                <span>点名本轮技能</span>
                <span>↑↓ 选择 · ↵ 插入</span>
            </div>
        </div>,
        document.body,
    );
}

type SkillChipOptions = {
    description?: string;
    onRemove?: (chip: HTMLElement) => void;
};

/** 创建内联技能点名芯片：渲染可读技能名（未命中兜底「技能包」），序列化回写为 `@[skill:<id>]`。 */
export function createSkillChip(
    skillId: string,
    skillName: string,
    theme: CanvasThemeTokens,
    wrenchIcon: SVGSVGElement,
    options?: SkillChipOptions,
) {
    const isDark = theme.canvas.background === canvasThemes.dark.canvas.background;
    const displayName = skillName.trim() || "技能包";
    const wrapper = document.createElement("span");
    wrapper.contentEditable = "false";
    wrapper.dataset.skillMentionId = skillId;
    wrapper.dataset.canvasSkillChip = "true";
    wrapper.className = "group/skill-chip mx-0.5 inline-flex max-w-48 select-none items-center gap-1 rounded-md border px-1.5 py-0.5 text-xs font-medium leading-none align-middle transition-colors";
    wrapper.style.background = isDark ? "rgba(139, 92, 246, 0.16)" : "rgba(124, 58, 237, 0.08)";
    wrapper.style.borderColor = isDark ? "rgba(167, 139, 250, 0.32)" : "rgba(124, 58, 237, 0.22)";
    wrapper.style.color = isDark ? "#ddd6fe" : "#6d28d9";
    wrapper.title = options?.description ? `${displayName} · ${options.description}` : displayName;

    const icon = wrenchIcon.cloneNode(true) as SVGSVGElement;
    icon.classList.remove("hidden");
    const text = document.createElement("span");
    text.className = "block truncate";
    text.textContent = displayName;
    wrapper.append(icon, text);

    if (options?.onRemove) {
        const removeButton = document.createElement("button");
        removeButton.type = "button";
        removeButton.dataset.canvasRefRemove = "true";
        removeButton.setAttribute("aria-label", `移除技能 ${displayName}`);
        removeButton.title = "移除点名";
        removeButton.textContent = "×";
        removeButton.className = "ml-0.5 inline-flex size-3.5 shrink-0 cursor-pointer items-center justify-center rounded text-[11px] leading-none opacity-45 transition-opacity hover:bg-black/10 hover:opacity-100 group-hover/skill-chip:opacity-85 dark:hover:bg-white/15";
        removeButton.addEventListener("pointerdown", (event) => {
            event.preventDefault();
            event.stopPropagation();
        });
        removeButton.addEventListener("click", (event) => {
            event.preventDefault();
            event.stopPropagation();
            options.onRemove?.(wrapper);
        });
        wrapper.appendChild(removeButton);
    }

    return wrapper;
}

export function appendReferenceChip(
    editor: HTMLElement,
    reference: CanvasResourceReference,
    theme: CanvasThemeTokens,
    onImagePreview: (url: string) => void,
    pending = false,
    caret?: Range | null,
    options?: ReferenceChipOptions,
) {
    const chip = createReferenceChip(reference, theme, onImagePreview, options);
    if (pending) chip.dataset.pendingReference = "true";
    if (caret && editor.contains(caret.startContainer)) {
        const trailingSpace = document.createTextNode(" ");
        caret.insertNode(trailingSpace);
        trailingSpace.before(" ", chip);
        caret.setStartAfter(trailingSpace);
        caret.collapse(true);
        return;
    }
    let line = editor;
    while (true) {
        let last = line.lastChild;
        while (last?.nodeType === Node.TEXT_NODE && !last.textContent) last = last.previousSibling;
        if (last instanceof HTMLElement && (last.tagName === "DIV" || last.tagName === "P")) {
            line = last;
            continue;
        }
        if (last instanceof HTMLBRElement) last.remove();
        break;
    }
    line.append(document.createTextNode(" "), chip, document.createTextNode(" "));
    editor.scrollTop = editor.scrollHeight;
}

export function removeReferenceChip(chip: HTMLElement) {
    dismissReferenceChipHoverPreview(chip);
    setCanvasAgentHoverHighlight(null);
    const parent = chip.parentElement;
    const previousSibling = chip.previousSibling;
    const nextSibling = chip.nextSibling;
    if (previousSibling?.nodeType === Node.TEXT_NODE) previousSibling.textContent = (previousSibling.textContent || "").replace(/[ \u00A0]$/, "");
    if (nextSibling?.nodeType === Node.TEXT_NODE) nextSibling.textContent = (nextSibling.textContent || "").replace(/^[ \u00A0]/, "");
    chip.remove();
    parent?.normalize();
}

export {
    cleanupStaleTrailingBreaks,
    deleteCharsBeforeCaret,
    getCaretRect,
    insertPromptLineBreak,
    isEmptyEditorPlaceholder,
    placeCaretAtEnd,
    referenceIdsFromEditor,
    removeActiveMention,
    removeActiveSkillSlash,
    serializePromptEditor,
    serializePromptNodes,
    textBeforeCaret,
} from "./canvas-prompt-chip-dom";

export function deleteAdjacentChip(key: string) {
    const selection = window.getSelection();
    if (!selection?.rangeCount || !selection.isCollapsed) return false;
    const range = selection.getRangeAt(0);
    const target = adjacentReferenceNode(range, key);
    if (!target) return false;
    dismissReferenceChipHoverPreview(target);
    target.parentNode?.normalize();
    const previousSibling = target.previousSibling;
    const nextSibling = target.nextSibling;
    if (previousSibling?.nodeType === Node.TEXT_NODE) previousSibling.textContent = (previousSibling.textContent || "").replace(/[ \u00A0]$/, "");
    if (nextSibling?.nodeType === Node.TEXT_NODE) nextSibling.textContent = (nextSibling.textContent || "").replace(/^[ \u00A0]/, "");
    const nextCaretNode = document.createTextNode("");
    target.replaceWith(nextCaretNode);
    range.setStart(nextCaretNode, 0);
    range.collapse(true);
    selection.removeAllRanges();
    selection.addRange(range);
    return true;
}

function adjacentReferenceNode(range: Range, key: string) {
    const container = range.startContainer;
    const offset = range.startOffset;
    const previous = key === "Backspace";
    if (container.nodeType === Node.TEXT_NODE) {
        const text = container.textContent || "";
        if ((previous && offset > 0) || (!previous && offset < text.length)) return null;
        return findReferenceSibling(container, previous);
    }
    const children = Array.from(container.childNodes);
    return findReferenceSibling(children[previous ? offset - 1 : offset] || container, previous, true);
}

function findReferenceSibling(node: Node, previous: boolean, includeSelf = false): HTMLElement | null {
    let current: Node | null = includeSelf ? node : previous ? node.previousSibling : node.nextSibling;
    while (current && current.nodeType === Node.TEXT_NODE && !(current.textContent || "").trim()) {
        current = previous ? current.previousSibling : current.nextSibling;
    }
    return current instanceof HTMLElement && (current.dataset.refLabel || current.dataset.skillMentionId || current.dataset.knowledgeMentionId) ? current : null;
}

function clamp(value: number, min: number, max: number) {
    if (max < min) return min;
    return Math.min(Math.max(value, min), max);
}
