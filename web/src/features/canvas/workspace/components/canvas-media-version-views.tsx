import { useEffect, useRef, useState, type PointerEvent } from "react";
import { Image } from "antd";
import { ArrowLeftRight, Check, Copy, History, ImageOff, Maximize2, Video } from "lucide-react";

import { ResourceVideo } from "@/shared/components/media/resource-media";
import { useCopyText } from "@/shared/hooks/use-copy-text";
import { formatBytes } from "@/shared/lib/image-utils";
import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type CanvasMediaVersion, type CanvasNodeData } from "@/shared/types/canvas";
import { CanvasAudioPlayer } from "./canvas-audio-player";
import { CanvasVideoPosterThumb } from "../shared/canvas-video-poster-thumb";
import { useCanvasMediaRuntime } from "./canvas-media-runtime";

/** 节点版本历史主预览舞台：大画幅纯净呈现，左上角不叠版本号浮标，仅对比态保留左右极轻版本参照标。 */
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
    return (
        <div
            className="relative flex size-full max-h-[430px] max-w-[680px] min-w-0 items-center justify-center overflow-hidden rounded-xl"
            style={{ background: "transparent" }}
        >
            {comparing && current ? (
                <CompareStage node={node} version={version} current={current} />
            ) : (
                <StageMedia
                    node={node}
                    version={version}
                    onPreview={node.type === CanvasNodeType.Image ? () => onPreview(version) : undefined}
                />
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
                    <div className="h-36 w-full max-w-[540px]">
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
            <ResourceVideo
                ref={videoRef}
                src={url}
                controls
                playsInline
                className="block max-h-full max-w-full rounded-xl object-contain"
                style={{ boxShadow: "var(--a-art-shadow)" }}
                onPlay={() => playback.claimExternal(previewOwner)}
            />
        );
    }
    return (
        <div className="relative flex size-full items-center justify-center" onDoubleClick={onPreview}>
            <div className="relative inline-flex max-h-full max-w-full items-center justify-center">
                <img
                    src={url}
                    alt={`V${version.number}`}
                    draggable={false}
                    className="block max-h-[420px] max-w-full select-none rounded-xl object-contain"
                    style={{ boxShadow: "var(--a-art-shadow)" }}
                />
                {onPreview ? (
                    <button
                        type="button"
                        aria-label={`放大 V${version.number}`}
                        className="atelier-hud absolute bottom-3 right-3 grid size-7 cursor-pointer place-items-center rounded-lg"
                        style={{ color: "var(--a-text)" }}
                        onClick={onPreview}
                    >
                        <Maximize2 className="size-3.5" strokeWidth={1.7} />
                    </button>
                ) : null}
            </div>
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
            className="relative size-full cursor-ew-resize touch-none select-none overflow-hidden rounded-xl"
            style={{ boxShadow: "var(--a-art-shadow)" }}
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
                className="absolute inset-y-0 z-[1] w-px -translate-x-1/2 bg-white/90"
                style={{ left: `${split}%`, boxShadow: "0 0 10px rgba(0,0,0,.45)" }}
            >
                <span className="absolute left-1/2 top-1/2 grid size-7 -translate-x-1/2 -translate-y-1/2 place-items-center rounded-full bg-white text-black shadow-md">
                    <ArrowLeftRight className="size-3.5" strokeWidth={2} />
                </span>
            </div>
            <span className="pointer-events-none absolute bottom-3 left-3 rounded-md bg-black/55 px-2 py-0.5 font-mono text-[11px] text-white backdrop-blur-sm">
                V{version.number}
            </span>
            <span className="pointer-events-none absolute bottom-3 right-3 rounded-md bg-black/55 px-2 py-0.5 font-mono text-[11px] text-white backdrop-blur-sm">
                V{current.number} 当前
            </span>
        </div>
    );
}

/** 右侧杂志排印式版本详情：大号轻体等宽版本号 + 静默元数据列 + 无框留白提示词。 */
export function VersionDetails({ node, version, current }: { node: CanvasNodeData; version: CanvasMediaVersion; current?: CanvasMediaVersion }) {
    const copyText = useCopyText();
    const [expanded, setExpanded] = useState(false);
    const [copied, setCopied] = useState(false);
    const prompt = version.generation?.prompt?.trim() || "";
    const promptDiffers = Boolean(current && version.id !== current.id && prompt && prompt !== (current.generation?.prompt?.trim() || ""));
    const { media, generation } = version;
    const isCurrent = version.id === current?.id;
    const rows: Array<[string, string]> = [];
    if (generation?.model) rows.push(["模型", generation.model]);
    const resolution = media.naturalWidth && media.naturalHeight ? `${media.naturalWidth}×${media.naturalHeight}` : "";
    const ratio = generation?.size && generation.size !== "auto" ? generation.size : "";
    if (ratio || resolution) rows.push(["画幅", [ratio, resolution].filter(Boolean).join(" · ")]);
    if (media.durationMs && node.type !== CanvasNodeType.Image) rows.push(["时长", formatSeconds(media.durationMs)]);
    if (generation?.references?.length) rows.push(["参考", `${generation.references.length} 张`]);
    if (media.bytes) rows.push(["大小", formatBytes(media.bytes)]);
    rows.push(["来源", version.source === "upload" ? "上传" : "AI 生成"]);
    useEffect(() => {
        setExpanded(false);
        setCopied(false);
    }, [version.id]);

    const versionCode = String(version.number).padStart(2, "0");

    return (
        <div className="flex min-w-0 flex-1 flex-col">
            <div className="flex items-baseline justify-between gap-2">
                <div className="flex items-baseline gap-2">
                    <span className="font-mono text-[26px] font-light leading-none tracking-tight tabular-nums" style={{ color: "var(--a-text)" }}>
                        V{versionCode}
                    </span>
                    {isCurrent ? (
                        <span className="text-xs font-medium" style={{ color: "var(--a-reticle)" }}>
                            当前
                        </span>
                    ) : null}
                </div>
                <span className="text-xs" style={{ color: "var(--a-faint)" }} title={formatAbsolute(version.createdAt)}>
                    {formatRelativeTime(version.createdAt)}
                </span>
            </div>

            {rows.length ? (
                <dl className="m-0 mt-5 flex flex-col gap-2.5 text-xs">
                    {rows.map(([label, value]) => (
                        <div key={label} className="flex items-baseline justify-between gap-3">
                            <dt style={{ color: "var(--a-faint)" }}>{label}</dt>
                            <dd className="m-0 min-w-0 truncate text-right font-medium tabular-nums" style={{ color: "var(--a-secondary)" }} title={value}>
                                {value}
                            </dd>
                        </div>
                    ))}
                </dl>
            ) : null}

            <div className="my-5 h-px w-full" style={{ background: "var(--a-hairline)" }} />

            <div className="flex min-h-0 flex-1 flex-col">
                <div className="mb-2 flex items-center justify-between gap-2 text-xs">
                    <span className="flex items-center gap-1.5" style={{ color: "var(--a-faint)" }}>
                        <span>提示词</span>
                        {promptDiffers ? (
                            <span style={{ color: "var(--a-reticle)" }}>· 已变更</span>
                        ) : null}
                    </span>
                    {prompt ? (
                        <button
                            type="button"
                            className="atelier-ghost inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-xs"
                            onClick={() => {
                                copyText(prompt, "已复制提示词");
                                setCopied(true);
                            }}
                        >
                            {copied ? <Check className="size-3" /> : <Copy className="size-3" />}
                            <span>{copied ? "已复制" : "复制"}</span>
                        </button>
                    ) : null}
                </div>
                {prompt ? (
                    <>
                        <p
                            className={`m-0 whitespace-pre-wrap break-words text-[13px] leading-6 ${expanded ? "max-h-48 overflow-y-auto" : "line-clamp-6"}`}
                            style={{ color: "var(--a-secondary)" }}
                        >
                            {prompt}
                        </p>
                        {prompt.length > 90 ? (
                            <button
                                type="button"
                                className="atelier-ghost mt-2 self-start rounded px-1 py-0.5 text-xs"
                                onClick={() => setExpanded((value) => !value)}
                            >
                                {expanded ? "收起" : "展开全部"}
                            </button>
                        ) : null}
                    </>
                ) : (
                    <p className="m-0 text-xs" style={{ color: "var(--a-faint)" }}>
                        {version.source === "upload" ? "上传版本无提示词" : "此版本无提示词"}
                    </p>
                )}
            </div>
        </div>
    );
}

/** 电影级 Filmstrip 胶片缩略帧：选中微微上浮 + 发丝亮框，当前版下缘一颗极细微光点。 */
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
    const isVideo = node.type === CanvasNodeType.Video;
    const url = useResourceAccessUrl(version.media.storageKey, version.media.content, {
        variant: "original",
        enabled: node.type !== CanvasNodeType.Audio && !isVideo,
    });
    return (
        <button
            type="button"
            role="option"
            aria-selected={selected}
            data-version-id={version.id}
            title={current ? `V${version.number} 当前版本` : `双击切换到 V${version.number}`}
            className="atelier-film-thumb flex shrink-0 cursor-pointer flex-col items-center gap-1.5 border-0 bg-transparent p-0 outline-none"
            style={{ opacity: selected ? 1 : 0.56 }}
            onPointerEnter={onHover}
            onFocus={onSelect}
            onClick={onSelect}
            onDoubleClick={onAdopt}
        >
            <span
                className="relative block h-11 w-[72px] overflow-hidden rounded-md"
                style={{
                    background: "var(--a-well)",
                    boxShadow: selected
                        ? "0 0 0 1.5px var(--a-text), 0 8px 18px -6px rgba(0, 0, 0, 0.36)"
                        : "0 0 0 1px var(--a-hairline-strong)",
                }}
            >
                {node.type === CanvasNodeType.Audio ? (
                    <span className="grid size-full place-items-center text-[11px]" style={{ color: "var(--a-muted)" }}>
                        音频
                    </span>
                ) : isVideo ? (
                    <CanvasVideoPosterThumb
                        storageKey={version.media.storageKey}
                        fallbackUrl={version.media.content}
                        previewContent={version.media.previewContent}
                        alt=""
                        className="size-full object-cover"
                        fallbackIcon={
                            <span className="grid size-full place-items-center">
                                <Video className="size-3.5 opacity-55" />
                            </span>
                        }
                    />
                ) : url ? (
                    <img src={url} alt="" className="size-full object-cover" />
                ) : (
                    <span className="grid size-full place-items-center" style={{ color: "var(--a-muted)" }}>
                        <ImageOff className="size-3.5" />
                    </span>
                )}
                <span className="pointer-events-none absolute bottom-1 left-1 rounded bg-black/60 px-1 font-mono text-[10px] leading-4 text-white">
                    V{version.number}
                </span>
            </span>
            <span
                aria-hidden="true"
                className="size-1 rounded-full"
                style={{ background: current ? "var(--a-text)" : "transparent" }}
            />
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
                open: true,
                src: url,
                onOpenChange: (open) => {
                    if (!open) onClose();
                },
            }}
        />
    );
}

function MediaUnavailable() {
    return (
        <span className="flex flex-col items-center justify-center gap-2 text-xs" style={{ color: "var(--a-muted)" }}>
            <History className="size-5 opacity-60" />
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

function formatSeconds(ms: number) {
    const seconds = Math.max(0, Math.round(ms / 1000));
    return seconds < 60 ? `${seconds} 秒` : `${Math.floor(seconds / 60)} 分 ${seconds % 60} 秒`;
}
