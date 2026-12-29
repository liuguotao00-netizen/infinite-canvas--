import { useEffect, useRef } from "react";
import type { MouseEvent, PointerEvent } from "react";
import { createPortal } from "react-dom";

import { FileText, Image as ImageIcon, Music2, Video, Wrench } from "lucide-react";
import { canvasNodeChipTone, canvasThemes, CANVAS_GLASS_BACKDROP_CLASS } from "@/shared/lib/canvas-theme";
import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { resolveResourceDisplayUrl } from "@/shared/api/resource-access";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { formatReferenceMentionLabel, matchActiveMention, matchActiveSkillSlash } from "@/features/canvas/lib/canvas-prompt-tokens";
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

/** 提示词芯片输入框的 DOM 序列化、提及菜单与参考资源预览辅助。 */
export function MentionMenu({
    rect,
    references,
    activeIndex,
    theme,
    title,
    onSelect,
}: {
    rect: DOMRect | null;
    references: CanvasResourceReference[];
    activeIndex: number;
    theme: CanvasThemeTokens;
    title?: string;
    onSelect: (reference: CanvasResourceReference) => void;
}) {
    const selectedRef = useRef(false);
    const activeItemRef = useRef<HTMLButtonElement | null>(null);
    const isDark = theme.canvas.background === canvasThemes.dark.canvas.background;
    const colorTheme = isDark ? "dark" : "light";

    useEffect(() => {
        activeItemRef.current?.scrollIntoView?.({ block: "nearest" });
    }, [activeIndex, references]);

    const selectReference = (reference: CanvasResourceReference) => {
        if (selectedRef.current) return;
        selectedRef.current = true;
        onSelect(reference);
    };
    const stopCanvasInteraction = (event: PointerEvent | MouseEvent) => {
        event.stopPropagation();
    };
    const menuWidth = 304;
    const maxListHeight = 228;
    const headerHeight = title ? 26 : 0;
    const footerHeight = 29;
    const menuHeight = Math.min(maxListHeight, references.length * 38 + 12) + headerHeight + footerHeight;
    const gap = 6;
    const anchor = rect || { left: 16, top: 16, right: 16, bottom: 16, width: 0, height: 0 };
    const left = clamp(anchor.left, 8, window.innerWidth - menuWidth - 8);
    const showAbove = anchor.bottom + gap + menuHeight > window.innerHeight && anchor.top - gap - menuHeight >= 8;
    const top = clamp(showAbove ? anchor.top - gap - menuHeight : anchor.bottom + gap, 8, window.innerHeight - menuHeight - 8);
    const borderColor = isDark ? "rgba(255, 255, 255, 0.10)" : "rgba(24, 24, 27, 0.10)";

    return createPortal(
        <div
            data-canvas-resource-mention-menu="true"
            className={`fixed z-[1300] w-[304px] overflow-hidden rounded-[14px] border shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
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
            onClick={(event) => {
                event.stopPropagation();
            }}
        >
            {title ? (
                <div className="px-3 pb-0.5 pt-2 text-[11px] font-medium" style={{ color: theme.node.muted }}>
                    {title}
                </div>
            ) : null}
            <div className="flex max-h-[228px] flex-col gap-0.5 overflow-y-auto p-1.5">
                {references.map((reference, index) => {
                    const displayLabel = formatReferenceMentionLabel(reference.label, reference.mentionToken);
                    const tone = canvasNodeChipTone(reference.kind, colorTheme);
                    const active = index === activeIndex;
                    return (
                        <button
                            key={reference.id}
                            ref={active ? activeItemRef : undefined}
                            type="button"
                            className="flex h-9 w-full min-w-0 shrink-0 cursor-pointer items-center gap-2 rounded-[9px] px-2 text-left transition-colors hover:bg-black/[0.055] dark:hover:bg-white/[0.065]"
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
                <span>引用画布节点</span>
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

export function referenceIdsFromEditor(editor: HTMLElement) {
    return Array.from(new Set(Array.from(editor.querySelectorAll<HTMLElement>("[data-ref-node-id]")).map((chip) => chip.dataset.refNodeId).filter((id): id is string => Boolean(id))));
}

export function serializePromptEditor(editor: HTMLElement) {
    return serializePromptNodes(editor.childNodes).replace(/\uFEFF/g, "");
}

export function isEmptyEditorPlaceholder(editor: HTMLElement) {
    if (editor.childNodes.length !== 1) return false;
    const child = editor.firstChild;
    if (!(child instanceof HTMLElement)) return false;
    if (child.tagName === "BR") return true;
    return (child.tagName === "DIV" || child.tagName === "P")
        && child.childNodes.length <= 1
        && (!child.firstChild || child.firstChild instanceof HTMLBRElement);
}

export function serializePromptNodes(nodes: NodeListOf<ChildNode>, state = { text: "", emptyLine: true, pendingBr: false }, group = { hasContent: false, afterBlock: false }) {
    // BR 延后到下一段行内内容再输出，块边界负责换行并丢弃行末占位 BR；末尾撑行哨兵 BR 始终忽略；
    // 句中主动点名的 Skill 芯片精准序列化为 `@[skill:<id>]`，与正文保持唯一权威双向同步。
    nodes.forEach((node) => {
        const element = node instanceof HTMLElement ? node : null;
        if (element?.dataset.trailingBr === "true") return;
        const skillMentionId = element?.dataset.skillMentionId;
        const text = node.nodeType === Node.TEXT_NODE
            ? node.textContent || ""
            : skillMentionId
                ? `@[skill:${skillMentionId}]`
                : element?.dataset.refLabel;
        const block = element?.tagName === "DIV" || element?.tagName === "P";
        const br = element?.tagName === "BR";
        if (!text && !block && !br) {
            if (element) serializePromptNodes(element.childNodes, state, group);
            return;
        }
        if (block || group.afterBlock) {
            if (group.hasContent && (state.emptyLine || !state.text.endsWith("\n"))) state.text += "\n";
            state.pendingBr = false;
            state.emptyLine = true;
            group.afterBlock = false;
        }
        if (block) {
            serializePromptNodes(element!.childNodes, state);
            state.pendingBr = false;
            group.afterBlock = true;
        } else {
            if (state.pendingBr) {
                state.text += "\n";
                state.emptyLine = true;
            }
            state.pendingBr = br;
            if (text) {
                state.text += text;
                state.emptyLine = false;
            }
        }
        group.hasContent = true;
    });
    return state.text;
}

/** 清理不再位于行尾的撑行哨兵 `<br data-trailing-br="true">`，保持 DOM 整洁。 */
export function cleanupStaleTrailingBreaks(editor: HTMLElement) {
    const sentinels = Array.from(editor.querySelectorAll<HTMLBRElement>("br[data-trailing-br='true']"));
    for (const sentinel of sentinels) {
        if (sentinel !== editor.lastChild) sentinel.remove();
    }
}

/** 在当前光标处无损插入一个 `\n` 换行节点；若处于编辑器末尾，附带撑行哨兵 BR 确保新行可见且序列化零多余空行。 */
export function insertPromptLineBreak(editor: HTMLElement) {
    const selection = window.getSelection();
    let range = selection?.rangeCount ? selection.getRangeAt(0) : null;
    if (!range || !editor.contains(range.startContainer)) {
        placeCaretAtEnd(editor);
        range = selection?.rangeCount ? selection.getRangeAt(0) : null;
    }
    if (!range) return;

    range.deleteContents();
    const newlineNode = document.createTextNode("\n");
    range.insertNode(newlineNode);
    range.setStartAfter(newlineNode);
    range.collapse(true);

    // 若换行节点后已无任何有效内容，补一颗 data-trailing-br="true" 撑开可视空行高度。
    const hasFollowingContent = hasVisibleContentAfter(newlineNode, editor);
    if (!hasFollowingContent) {
        cleanupStaleTrailingBreaks(editor);
        if (!(newlineNode.nextSibling instanceof HTMLBRElement && newlineNode.nextSibling.dataset.trailingBr === "true")) {
            const sentinel = document.createElement("br");
            sentinel.dataset.trailingBr = "true";
            newlineNode.after(sentinel);
        }
    }

    selection?.removeAllRanges();
    selection?.addRange(range);
}

function hasVisibleContentAfter(node: Node, boundary: HTMLElement): boolean {
    let current: Node | null = node;
    while (current && current !== boundary) {
        let sibling = current.nextSibling;
        while (sibling) {
            if (sibling instanceof HTMLBRElement && sibling.dataset.trailingBr === "true") {
                sibling = sibling.nextSibling;
                continue;
            }
            if (sibling.nodeType === Node.TEXT_NODE) {
                if ((sibling.textContent || "").replace(/\uFEFF/g, "").length > 0) return true;
            } else {
                return true;
            }
            sibling = sibling.nextSibling;
        }
        current = current.parentNode;
    }
    return false;
}

/** 从当前光标向前删除指定数量的可编辑字符（遇到原子芯片立即停止）。 */
export function deleteCharsBeforeCaret(length: number, editor?: HTMLElement | null) {
    if (length <= 0) return;
    const selection = window.getSelection();
    if (!selection?.rangeCount) return;
    const range = selection.getRangeAt(0);
    let remaining = length;
    if (range.startContainer.nodeType === Node.TEXT_NODE) {
        const textNode = range.startContainer as Text;
        const cut = Math.min(range.startOffset, remaining);
        if (cut > 0) {
            range.setStart(textNode, range.startOffset - cut);
            range.deleteContents();
            remaining -= cut;
        }
    }

    // 处理光标位于元素边界或目标文本跨越多个相邻文本节点的边缘情况（遇到原子芯片立即停止）。
    let guard = 0;
    while (remaining > 0 && guard++ < 32) {
        const prevText = findPreviousEditableTextNode(range, editor || closestPromptEditor(range.startContainer));
        if (!prevText) break;
        const value = prevText.data;
        const cut = Math.min(value.length, remaining);
        prevText.deleteData(value.length - cut, cut);
        remaining -= cut;
        if (!prevText.data.length) prevText.remove();
    }
}

export function removeActiveMention(editor?: HTMLElement | null) {
    const active = matchActiveMention(textBeforeCaret());
    if (!active) return;
    deleteCharsBeforeCaret(active.tokenLength, editor);
}

export function removeActiveSkillSlash(editor?: HTMLElement | null) {
    const active = matchActiveSkillSlash(textBeforeCaret());
    if (!active) return;
    deleteCharsBeforeCaret(active.tokenLength, editor);
}

function findPreviousEditableTextNode(range: Range, boundary: Element | null): Text | null {
    const container = range.startContainer;
    let current: Node | null =
        container.nodeType === Node.TEXT_NODE
            ? container.previousSibling
            : container.childNodes[range.startOffset - 1] || null;

    while (current) {
        if (current instanceof HTMLElement && (current.dataset.refLabel || current.dataset.skillMentionId)) return null;
        if (current.nodeType === Node.TEXT_NODE) {
            const textNode = current as Text;
            if (textNode.data.length > 0) return textNode;
            current = current.previousSibling;
            continue;
        }
        if (current instanceof HTMLElement && (current.tagName === "BR" || current.tagName === "DIV" || current.tagName === "P")) {
            return null;
        }
        current = current.lastChild || current.previousSibling;
    }
    if (boundary && container !== boundary && container.parentNode && container.parentNode !== boundary) {
        const parentRange = document.createRange();
        parentRange.setStartBefore(container);
        return findPreviousEditableTextNode(parentRange, boundary);
    }
    return null;
}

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
    return current instanceof HTMLElement && (current.dataset.refLabel || current.dataset.skillMentionId) ? current : null;
}

/**
 * 提取光标之前的可编辑文本用于 `@` 提及判定：
 * 原子芯片（`[data-ref-label]` / `[data-skill-id]`）按词边界空格处理，不展开芯片内部 `@区域1` 文字，
 * 避免光标紧贴芯片后方时误触发菜单，并允许在芯片后直接键入 `@` 触发新提及。
 */
export function textBeforeCaret() {
    const selection = window.getSelection();
    if (!selection?.rangeCount) return "";
    const range = selection.getRangeAt(0).cloneRange();
    const editor = closestPromptEditor(range.startContainer);
    if (!editor) return "";
    range.setStart(editor, 0);
    return extractEditableMentionText(range.cloneContents().childNodes).replace(/\uFEFF/g, "");
}

function extractEditableMentionText(nodes: NodeListOf<ChildNode>): string {
    let result = "";
    nodes.forEach((node) => {
        if (node.nodeType === Node.TEXT_NODE) {
            result += node.textContent || "";
            return;
        }
        if (!(node instanceof HTMLElement)) return;
        if (node.dataset.trailingBr === "true") return;
        if (node.dataset.refLabel || node.dataset.skillMentionId) {
            result += " ";
            return;
        }
        if (node.tagName === "BR") {
            result += "\n";
            return;
        }
        if (node.tagName === "DIV" || node.tagName === "P") {
            if (result && !result.endsWith("\n")) result += "\n";
            result += extractEditableMentionText(node.childNodes);
            return;
        }
        result += extractEditableMentionText(node.childNodes);
    });
    return result;
}

export function getCaretRect(): DOMRect | null {
    const selection = window.getSelection();
    if (!selection?.rangeCount) return null;
    const range = selection.getRangeAt(0).cloneRange();
    range.collapse(true);
    const rect = typeof range.getBoundingClientRect === "function" ? range.getBoundingClientRect() : null;
    if (rect && (rect.width || rect.height || rect.left || rect.top)) return rect;
    const editor = closestPromptEditor(range.startContainer);
    return editor?.getBoundingClientRect() || null;
}

function closestPromptEditor(node: Node) {
    const element = node instanceof Element ? node : node.parentElement;
    return element?.closest("[contenteditable='true']") || null;
}

export function placeCaretAtEnd(element: HTMLElement) {
    const range = document.createRange();
    range.selectNodeContents(element);
    range.collapse(false);
    // 若末尾为撑行哨兵 BR，将光标落在 BR 之前确保新输入位于新行内。
    if (element.lastChild instanceof HTMLBRElement && element.lastChild.dataset.trailingBr === "true") {
        range.setStartBefore(element.lastChild);
        range.collapse(true);
    }
    const selection = window.getSelection();
    selection?.removeAllRanges();
    selection?.addRange(range);
}

function clamp(value: number, min: number, max: number) {
    if (max < min) return min;
    return Math.min(Math.max(value, min), max);
}
