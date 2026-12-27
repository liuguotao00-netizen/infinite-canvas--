import { useEffect, useRef, useState, type PointerEvent } from "react";
import { Image } from "antd";
import { ArrowLeftRight, Check, Copy, History, ImageOff, Maximize2 } from "lucide-react";

import { useCopyText } from "@/shared/hooks/use-copy-text";
import { formatBytes } from "@/shared/lib/image-utils";
import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type CanvasMediaVersion, type CanvasNodeData } from "@/shared/types/canvas";
import { CanvasAudioPlayer } from "./canvas-audio-player";
import { useCanvasMediaRuntime } from "./canvas-media-runtime";

export function VersionStage({
    node,
    version,
    current,
    comparing,
    onPreview,
}: {
    node: CanvasNodeData;
    version: CanvasMediaVersion;
    current?: CanvasMediaVersion;
    comparing: boolean;
    onPreview: (version: CanvasMediaVersion) => void;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const isCurrent = version.id === current?.id;
    return (
        <div className="relative h-[clamp(240px,46vh,400px)] min-w-0 overflow-hidden rounded-2xl" style={{ background: theme.node.fill }}>
            {comparing && current ? (
                <CompareStage node={node} version={version} current={current} />
            ) : (
                <>
                    <StageMedia
                        node={node}
                        version={version}
                        onPreview={node.type === CanvasNodeType.Image ? () => onPreview(version) : undefined}
                    />
                    <span className="pointer-events-none absolute left-3 top-3 inline-flex h-6 items-center gap-1 rounded-md bg-black/55 px-2 text-xs font-medium text-white">
                        {isCurrent ? <Check className="size-3" /> : null}V{version.number}
                        {isCurrent ? " · 当前" : " · 预览"}
                    </span>
                </>
            )}
        </div>
    );
}

function StageMedia({ node, version, onPreview }: { node: CanvasNodeData; version: CanvasMediaVersion; onPreview?: () => void }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const { playback } = useCanvasMediaRuntime();
    const videoRef = useRef<HTMLVideoElement>(null);
    const previewOwner = `version-preview:${node.id}:${version.id}`;
    useEffect(() => {
        if (node.type !== CanvasNodeType.Video) return;
        return playback.registerExternal(previewOwner, () => videoRef.current?.pause());
    }, [node.type, playback, previewOwner]);
    const url = useResourceAccessUrl(version.media.storageKey, version.media.content, {
        variant: node.type === CanvasNodeType.Video ? "playback" : "original",
    });
    if (node.type === CanvasNodeType.Audio) {
        const previewNode: CanvasNodeData = {
            ...node,
            id: previewOwner,
            title: `${node.title || "音频"} · V${version.number}`,
            metadata: { ...version.media },
        };
        return (
            <div className="flex size-full items-center justify-center px-4">
                {url ? (
                    <div className="h-36 w-full max-w-[560px]">
                        <CanvasAudioPlayer node={previewNode} theme={theme} />
                    </div>
                ) : (
                    <MediaUnavailable />
                )}
            </div>
        );
    }
    if (!url) return <MediaUnavailable />;
    if (node.type === CanvasNodeType.Video) {
        return (
            <video
                ref={videoRef}
                src={url}
                controls
                playsInline
                className="block size-full object-contain"
                onPlay={() => playback.claimExternal(previewOwner)}
            />
        );
    }
    return (
        <div className="relative size-full" onDoubleClick={onPreview}>
            <img src={url} alt={`V${version.number}`} draggable={false} className="block size-full select-none object-contain" />
            {onPreview ? (
                <button
                    type="button"
                    aria-label={`放大 V${version.number}`}
                    className="absolute bottom-3 right-3 grid size-8 place-items-center rounded-md bg-black/55 text-white"
                    onClick={onPreview}
                >
                    <Maximize2 className="size-4" />
                </button>
            ) : null}
        </div>
    );
}

function CompareStage({ node, version, current }: { node: CanvasNodeData; version: CanvasMediaVersion; current: CanvasMediaVersion }) {
    const [split, setSplit] = useState(50);
    const host = useRef<HTMLDivElement>(null);
    const move = (event: PointerEvent<HTMLDivElement>) => {
        const rect = host.current?.getBoundingClientRect();
        if (rect?.width) setSplit(Math.min(100, Math.max(0, ((event.clientX - rect.left) / rect.width) * 100)));
    };
    return (
        <div
            ref={host}
            className="relative size-full cursor-ew-resize touch-none select-none overflow-hidden"
            onPointerDown={(event) => {
                if (event.button !== 0) return;
                event.currentTarget.setPointerCapture(event.pointerId);
                move(event);
            }}
            onPointerMove={(event) => {
                if (event.currentTarget.hasPointerCapture(event.pointerId)) move(event);
            }}
        >
            <StageMedia node={node} version={current} />
            <div className="absolute inset-0" style={{ clipPath: `inset(0 ${100 - split}% 0 0)` }}>
                <StageMedia node={node} version={version} />
            </div>
            <div
                role="slider"
                tabIndex={0}
                aria-label="图片对比分隔线"
                aria-valuemin={0}
                aria-valuemax={100}
                aria-valuenow={Math.round(split)}
                className="absolute inset-y-0 z-[1] w-0.5 -translate-x-1/2 bg-white"
                style={{ left: `${split}%` }}
            >
                <span className="absolute left-1/2 top-1/2 grid size-8 -translate-x-1/2 -translate-y-1/2 place-items-center rounded-full bg-white text-black">
                    <ArrowLeftRight className="size-4" />
                </span>
            </div>
            <span className="pointer-events-none absolute bottom-3 left-3 rounded-md bg-black/55 px-2 py-1 text-xs text-white">
                V{version.number} 预览
            </span>
            <span className="pointer-events-none absolute bottom-3 right-3 rounded-md bg-black/55 px-2 py-1 text-xs text-white">
                V{current.number} 当前
            </span>
        </div>
    );
}

export function VersionDetails({ node, version, current }: { node: CanvasNodeData; version: CanvasMediaVersion; current?: CanvasMediaVersion }) {
    const copyText = useCopyText();
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const [expanded, setExpanded] = useState(false);
    const [copied, setCopied] = useState(false);
    const prompt = version.generation?.prompt?.trim() || "";
    const promptDiffers = Boolean(current && version.id !== current.id && prompt && prompt !== (current.generation?.prompt?.trim() || ""));
    const { media, generation } = version;
    const rows: Array<[string, string]> = [];
    if (generation?.model) rows.push(["模型", generation.model]);
    const resolution = media.naturalWidth && media.naturalHeight ? `${media.naturalWidth}×${media.naturalHeight}` : "";
    const ratio = generation?.size && generation.size !== "auto" ? generation.size : "";
    if (ratio || resolution) rows.push(["比例", [ratio, resolution].filter(Boolean).join(" · ")]);
    if (media.durationMs && node.type !== CanvasNodeType.Image) rows.push(["时长", formatSeconds(media.durationMs)]);
    if (generation?.references?.length) rows.push(["参考", `${generation.references.length} 张`]);
    if (media.bytes) rows.push(["大小", formatBytes(media.bytes)]);
    useEffect(() => {
        setExpanded(false);
        setCopied(false);
    }, [version.id]);
    return (
        <aside className="flex min-w-0 flex-col">
            <div className="flex items-baseline justify-between gap-2">
                <span className="text-lg font-semibold" style={{ color: theme.node.text }}>
                    V{version.number}
                </span>
                <span className="text-xs" style={{ color: theme.node.muted }}>
                    {formatRelativeTime(version.createdAt)}
                </span>
            </div>
            <span className="mt-2 text-xs" style={{ color: theme.node.muted }}>
                {formatAbsolute(version.createdAt)} · {version.source === "upload" ? "上传" : "生成"}
                {version.id === current?.id ? " · 当前" : ""}
            </span>
            {rows.length ? (
                <dl className="m-0 mt-4 flex flex-col gap-2 border-t pt-4 text-sm" style={{ borderColor: theme.toolbar.border }}>
                    {rows.map(([label, value]) => (
                        <div key={label} className="flex items-baseline justify-between gap-3">
                            <dt style={{ color: theme.node.muted }}>{label}</dt>
                            <dd className="m-0 min-w-0 truncate text-right" style={{ color: theme.node.text }} title={value}>
                                {value}
                            </dd>
                        </div>
                    ))}
                </dl>
            ) : null}
            <div className="mt-4 border-t pt-4" style={{ borderColor: theme.toolbar.border }}>
                <div className="mb-2 flex items-center gap-2 text-sm">
                    <span style={{ color: theme.node.muted }}>提示词</span>
                    {promptDiffers ? (
                        <span className="rounded px-2 py-0.5 text-[11px]" style={{ background: theme.toolbar.activeBg, color: theme.node.text }}>
                            与当前不同
                        </span>
                    ) : null}
                </div>
                {prompt ? (
                    <>
                        <p
                            className={`m-0 whitespace-pre-wrap break-words text-sm leading-relaxed ${expanded ? "max-h-48 overflow-y-auto" : "line-clamp-5"}`}
                            style={{ color: theme.node.text }}
                        >
                            {prompt}
                        </p>
                        <div className="mt-2 flex items-center gap-3 text-xs">
                            <button
                                type="button"
                                className="inline-flex items-center gap-1"
                                style={{ color: theme.node.muted }}
                                onClick={() => {
                                    copyText(prompt, "已复制提示词");
                                    setCopied(true);
                                }}
                            >
                                {copied ? <Check className="size-3" /> : <Copy className="size-3" />}
                                {copied ? "已复制" : "复制提示词"}
                            </button>
                            {prompt.length > 90 ? (
                                <button type="button" style={{ color: theme.node.muted }} onClick={() => setExpanded((value) => !value)}>
                                    {expanded ? "收起" : "展开全部"}
                                </button>
                            ) : null}
                        </div>
                    </>
                ) : (
                    <p className="m-0 text-sm" style={{ color: theme.node.muted }}>
                        {version.source === "upload" ? "上传版本没有提示词" : "这一版没有提示词"}
                    </p>
                )}
            </div>
        </aside>
    );
}

export function VersionThumb({
    node,
    version,
    selected,
    current,
    onHover,
    onSelect,
    onAdopt,
}: {
    node: CanvasNodeData;
    version: CanvasMediaVersion;
    selected: boolean;
    current: boolean;
    onHover: () => void;
    onSelect: () => void;
    onAdopt: () => void;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const url = useResourceAccessUrl(version.media.storageKey, version.media.content, { variant: "original" });
    return (
        <button
            type="button"
            role="option"
            aria-selected={selected}
            data-version-id={version.id}
            title={current ? `V${version.number} 当前版本` : `双击切换到 V${version.number}`}
            className="flex w-32 shrink-0 flex-col gap-2 text-left outline-none"
            onPointerEnter={onHover}
            onFocus={onSelect}
            onClick={onSelect}
            onDoubleClick={onAdopt}
        >
            <span
                className="relative block h-[72px] w-full overflow-hidden rounded-lg"
                style={{
                    background: theme.node.fill,
                    boxShadow: selected ? `0 0 0 2px ${theme.node.text}` : `inset 0 0 0 1px ${theme.toolbar.border}`,
                }}
            >
                {node.type === CanvasNodeType.Audio ? (
                    <span className="grid size-full place-items-center text-xs" style={{ color: theme.node.muted }}>
                        音频
                    </span>
                ) : url ? (
                    <img src={url} alt="" className="size-full object-contain" />
                ) : (
                    <span className="grid size-full place-items-center">
                        <ImageOff className="size-4" />
                    </span>
                )}
                {current ? (
                    <span className="absolute left-1.5 top-1.5 inline-flex h-5 items-center gap-0.5 rounded bg-black/60 px-1.5 text-[10px] text-white">
                        <Check className="size-2.5" />
                        当前
                    </span>
                ) : null}
            </span>
            <span className="flex items-baseline justify-between px-0.5 text-xs">
                <span className="font-semibold" style={{ color: theme.node.text }}>
                    V{version.number}
                </span>
                <span className="truncate" style={{ color: theme.node.muted }}>
                    {formatThumbTime(version.createdAt)}
                </span>
            </span>
        </button>
    );
}

export function VersionLightbox({ version, nodeType, onClose }: { version: CanvasMediaVersion; nodeType?: CanvasNodeData["type"]; onClose: () => void }) {
    const url = useResourceAccessUrl(version.media.storageKey, version.media.content, {
        variant: nodeType === CanvasNodeType.Video ? "playback" : "original",
    });
    if (!url) return null;
    return (
        <Image
            src={url}
            alt={`V${version.number}`}
            style={{ display: "none" }}
            preview={{
                visible: true,
                src: url,
                onVisibleChange: (visible) => {
                    if (!visible) onClose();
                },
            }}
        />
    );
}

function MediaUnavailable() {
    return (
        <span className="absolute inset-0 flex flex-col items-center justify-center gap-2 text-xs text-white/70">
            <History className="size-5" />
            媒体不可用
        </span>
    );
}

function formatRelativeTime(value: string) {
    const delta = Date.now() - new Date(value).getTime();
    const minutes = Math.round(delta / 60000);
    if (!Number.isFinite(minutes) || minutes < 1) return "刚刚";
    if (minutes < 60) return `${minutes} 分钟前`;
    const hours = Math.round(minutes / 60);
    if (hours < 24) return `${hours} 小时前`;
    const days = Math.round(hours / 24);
    if (days < 30) return `${days} 天前`;
    return new Date(value).toLocaleDateString();
}

function formatAbsolute(value: string) {
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

function formatThumbTime(value: string) {
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return "";
    return `${date.getMonth() + 1}/${date.getDate()} ${String(date.getHours()).padStart(2, "0")}:${String(date.getMinutes()).padStart(2, "0")}`;
}

function formatSeconds(ms: number) {
    const seconds = Math.max(0, Math.round(ms / 1000));
    return seconds < 60 ? `${seconds} 秒` : `${Math.floor(seconds / 60)} 分 ${seconds % 60} 秒`;
}
