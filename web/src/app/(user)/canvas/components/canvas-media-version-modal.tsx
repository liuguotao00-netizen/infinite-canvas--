"use client";

import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent, type PointerEvent } from "react";
import { Button, Image, Modal, Popconfirm, Segmented } from "antd";
import { ArrowLeftRight, Check, Copy, History, ImageOff, Maximize2, SquareArrowOutUpRight, Trash2, X } from "lucide-react";
import copyToClipboard from "copy-to-clipboard";

import { useResourceAccessUrl } from "@/hooks/use-resource-access-url";
import { canvasThemes } from "@/lib/canvas-theme";
import { adoptMediaVersion, createNodeFromMediaVersion, currentMediaVersion, listMediaVersions, MEDIA_VERSION_LIMIT, mediaVersionAdoptBlock, removeMediaVersion } from "@/lib/canvas/canvas-media-versions";
import { useThemeStore } from "@/stores/use-theme-store";
import { CanvasNodeType, type CanvasMediaVersion, type CanvasNodeData } from "@/types/canvas";

type ViewMode = "single" | "compare";

export function CanvasMediaVersionModal({
    node,
    onClose,
    onAdopt,
    onDelete,
    onExtract,
}: {
    node: CanvasNodeData | null;
    onClose: () => void;
    onAdopt: (nodeId: string, versionId: string) => boolean;
    onDelete: (nodeId: string, versionId: string) => boolean;
    onExtract: (nodeId: string, versionId: string) => void;
}) {
    const [enlarged, setEnlarged] = useState<{ nodeId: string; version: CanvasMediaVersion } | null>(null);
    const preview = node && enlarged?.nodeId === node.id ? enlarged.version : null;
    useEffect(() => setEnlarged(null), [node?.id]);
    return (
        <>
            <Modal open={Boolean(node)} centered keyboard={!preview} footer={null} closable={false} width={940} destroyOnHidden onCancel={preview ? undefined : onClose} styles={{ body: { padding: 0 } }}>
                {node ? <MediaVersionPanel key={node.id} node={node} onClose={onClose} onAdopt={onAdopt} onDelete={onDelete} onExtract={onExtract} onPreview={(version) => setEnlarged({ nodeId: node.id, version })} /> : null}
            </Modal>
            {preview ? <VersionLightbox version={preview} nodeType={node?.type} onClose={() => setEnlarged(null)} /> : null}
        </>
    );
}

function MediaVersionPanel({ node, onClose, onAdopt, onDelete, onExtract, onPreview }: {
    node: CanvasNodeData;
    onClose: () => void;
    onAdopt: (nodeId: string, versionId: string) => boolean;
    onDelete: (nodeId: string, versionId: string) => boolean;
    onExtract: (nodeId: string, versionId: string) => void;
    onPreview: (version: CanvasMediaVersion) => void;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const versions = useMemo(() => listMediaVersions(node), [node]);
    const current = useMemo(() => currentMediaVersion(node), [node]);
    const [selectedId, setSelectedId] = useState(() => current?.id || versions[versions.length - 1]?.id || "");
    const [hoverId, setHoverId] = useState<string | null>(null);
    const [viewMode, setViewMode] = useState<ViewMode>("single");
    const rootRef = useRef<HTMLDivElement>(null);
    const stripRef = useRef<HTMLDivElement>(null);
    const selected = versions.find((version) => version.id === selectedId) || current || versions[versions.length - 1];
    const previewed = versions.find((version) => version.id === hoverId) || selected;
    const isImage = node.type === CanvasNodeType.Image;
    const adoptBlock = mediaVersionAdoptBlock(node);
    const selectedIsCurrent = Boolean(selected && selected.id === current?.id);
    const canCompare = isImage && Boolean(current) && !selectedIsCurrent;
    const comparing = viewMode === "compare" && canCompare && Boolean(previewed && current && previewed.id !== current.id);

    useEffect(() => {
        const frame = requestAnimationFrame(() => rootRef.current?.focus({ preventScroll: true }));
        return () => cancelAnimationFrame(frame);
    }, []);

    useEffect(() => {
        if (!selectedId) return;
        stripRef.current?.querySelector<HTMLElement>(`[data-version-id="${selectedId}"]`)?.scrollIntoView({ block: "nearest", inline: "nearest" });
    }, [selectedId]);

    const adopt = useCallback(() => {
        if (!selected || selectedIsCurrent || adoptBlock) return;
        if (onAdopt(node.id, selected.id)) onClose();
    }, [adoptBlock, node.id, onAdopt, onClose, selected, selectedIsCurrent]);

    const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
        if ((event.target as HTMLElement).closest("input, textarea, [role='slider']")) return;
        if (event.key === "ArrowLeft" || event.key === "ArrowRight") {
            event.preventDefault();
            event.stopPropagation();
            const index = versions.findIndex((version) => version.id === selected?.id);
            const next = versions[Math.min(versions.length - 1, Math.max(0, index + (event.key === "ArrowRight" ? 1 : -1)))];
            if (next) {
                setHoverId(null);
                setSelectedId(next.id);
            }
            return;
        }
        if (event.key === "Enter" && !(event.target as HTMLElement).closest("button:not([role='option'])")) {
            event.preventDefault();
            adopt();
        }
    };

    if (!selected || !previewed) {
        return <div className="px-6 py-16 text-center text-sm" style={{ color: theme.node.muted }}>暂无版本</div>;
    }

    return (
        <div ref={rootRef} tabIndex={-1} className="flex max-h-[calc(100vh-48px)] flex-col outline-none" onKeyDown={handleKeyDown}>
            <header className="flex items-center gap-3 px-6 pb-4 pt-5">
                <div className="flex min-w-0 flex-1 items-baseline gap-2">
                    <h2 className="m-0 shrink-0 text-base font-semibold" style={{ color: theme.node.text }}>版本历史</h2>
                    <span className="truncate text-sm" style={{ color: theme.node.muted }} title={node.title}>{node.title}</span>
                </div>
                {isImage ? (
                    <Segmented<ViewMode>
                        size="small"
                        value={canCompare ? viewMode : "single"}
                        disabled={!canCompare}
                        onChange={setViewMode}
                        options={[{ value: "single", label: "单张" }, { value: "compare", label: "对比当前" }]}
                    />
                ) : null}
                <button type="button" aria-label="关闭" className="grid size-8 shrink-0 place-items-center rounded-md" style={{ color: theme.node.muted }} onClick={onClose}>
                    <X className="size-4" />
                </button>
            </header>

            <div className="grid min-h-0 grid-cols-1 gap-5 overflow-y-auto px-6 md:grid-cols-[minmax(0,1fr)_256px]">
                <VersionStage node={node} version={previewed} current={current} comparing={comparing} onPreview={onPreview} />
                <VersionDetails node={node} version={previewed} current={current} />
            </div>

            <section className="px-6 pt-5" aria-label="全部版本">
                <div className="mb-2 flex items-center justify-between gap-3 text-sm">
                    <span className="font-medium" style={{ color: theme.node.text }}>全部版本 <span style={{ color: theme.node.muted }}>{versions.length}</span></span>
                    <span className="text-xs" style={{ color: theme.node.muted }}>悬停预览 · ← → 浏览 · Enter 切换</span>
                </div>
                <div ref={stripRef} role="listbox" aria-label="版本列表" className="thin-scrollbar -mx-1 flex gap-3 overflow-x-auto px-1 pb-2 pt-1" onPointerLeave={() => setHoverId(null)}>
                    {versions.map((version) => (
                        <VersionThumb
                            key={version.id}
                            node={node}
                            version={version}
                            selected={version.id === selected.id}
                            current={version.id === current?.id}
                            onHover={() => setHoverId(version.id)}
                            onSelect={() => { setHoverId(null); setSelectedId(version.id); }}
                            onAdopt={() => { if (version.id !== current?.id && !adoptBlock && onAdopt(node.id, version.id)) onClose(); }}
                        />
                    ))}
                </div>
            </section>

            <footer className="mt-3 flex flex-wrap items-center gap-3 border-t px-6 py-4" style={{ borderColor: theme.toolbar.border }}>
                <div className="flex items-center gap-1">
                    <Button type="text" size="small" icon={<SquareArrowOutUpRight className="size-3.5" />} onClick={() => onExtract(node.id, selected.id)}>取出为节点</Button>
                    <Popconfirm title={`删除 V${selected.number}？`} description="删除后不能从这张图恢复。" okText="删除" okButtonProps={{ danger: true }} cancelText="取消" disabled={selectedIsCurrent || Boolean(adoptBlock)} onConfirm={() => { if (onDelete(node.id, selected.id)) setSelectedId(current?.id || ""); }}>
                        <Button type="text" size="small" danger icon={<Trash2 className="size-3.5" />} disabled={selectedIsCurrent || Boolean(adoptBlock)}>删除此版本</Button>
                    </Popconfirm>
                </div>
                <span className="min-w-0 flex-1 truncate text-center text-xs" style={{ color: theme.node.muted }}>{adoptBlock === "loading" ? "生成中不能切换版本" : `每个节点保留最近 ${MEDIA_VERSION_LIMIT} 个版本`}</span>
                <div className="flex items-center gap-2">
                    <Button onClick={onClose}>取消</Button>
                    <Button type="primary" disabled={selectedIsCurrent || Boolean(adoptBlock)} onClick={adopt}>{selectedIsCurrent ? "已是当前版本" : `切换到 V${selected.number}`}</Button>
                </div>
            </footer>
        </div>
    );
}

function VersionStage({ node, version, current, comparing, onPreview }: { node: CanvasNodeData; version: CanvasMediaVersion; current?: CanvasMediaVersion; comparing: boolean; onPreview: (version: CanvasMediaVersion) => void }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const isCurrent = version.id === current?.id;
    return (
        <div className="relative h-[clamp(240px,46vh,400px)] min-w-0 overflow-hidden rounded-2xl" style={{ background: theme.node.fill }}>
            {comparing && current ? <CompareStage node={node} version={version} current={current} /> : (
                <>
                    <StageMedia node={node} version={version} onPreview={node.type === CanvasNodeType.Image ? () => onPreview(version) : undefined} />
                    <span className="pointer-events-none absolute left-3 top-3 inline-flex h-6 items-center gap-1 rounded-md bg-black/55 px-2 text-xs font-medium text-white">
                        {isCurrent ? <Check className="size-3" /> : null}V{version.number}{isCurrent ? " · 当前" : " · 预览"}
                    </span>
                </>
            )}
        </div>
    );
}

function StageMedia({ node, version, onPreview }: { node: CanvasNodeData; version: CanvasMediaVersion; onPreview?: () => void }) {
    const url = useResourceAccessUrl(version.media.storageKey, version.media.content || version.media.previewContent, { variant: node.type === CanvasNodeType.Video ? "playback" : "original" });
    if (node.type === CanvasNodeType.Audio) {
        return <div className="flex size-full items-center px-8">{url ? <audio src={url} controls className="w-full" /> : <MediaUnavailable />}</div>;
    }
    if (!url) return <MediaUnavailable />;
    if (node.type === CanvasNodeType.Video) return <video src={url} controls playsInline className="block size-full object-contain" />;
    return (
        <div className="relative size-full" onDoubleClick={onPreview}>
            <img src={url} alt={`V${version.number}`} draggable={false} className="block size-full select-none object-contain" />
            {onPreview ? <button type="button" aria-label={`放大 V${version.number}`} className="absolute bottom-3 right-3 grid size-8 place-items-center rounded-md bg-black/55 text-white" onClick={onPreview}><Maximize2 className="size-4" /></button> : null}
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
        <div ref={host} className="relative size-full cursor-ew-resize touch-none select-none overflow-hidden" onPointerDown={(event) => { if (event.button !== 0) return; event.currentTarget.setPointerCapture(event.pointerId); move(event); }} onPointerMove={(event) => { if (event.currentTarget.hasPointerCapture(event.pointerId)) move(event); }}>
            <StageMedia node={node} version={current} />
            <div className="absolute inset-0" style={{ clipPath: `inset(0 ${100 - split}% 0 0)` }}><StageMedia node={node} version={version} /></div>
            <div role="slider" tabIndex={0} aria-label="图片对比分隔线" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(split)} className="absolute inset-y-0 z-[1] w-0.5 -translate-x-1/2 bg-white" style={{ left: `${split}%` }}>
                <span className="absolute left-1/2 top-1/2 grid size-8 -translate-x-1/2 -translate-y-1/2 place-items-center rounded-full bg-white text-black"><ArrowLeftRight className="size-4" /></span>
            </div>
            <span className="pointer-events-none absolute bottom-3 left-3 rounded-md bg-black/55 px-2 py-1 text-xs text-white">V{version.number} 预览</span>
            <span className="pointer-events-none absolute bottom-3 right-3 rounded-md bg-black/55 px-2 py-1 text-xs text-white">V{current.number} 当前</span>
        </div>
    );
}

function VersionDetails({ node, version, current }: { node: CanvasNodeData; version: CanvasMediaVersion; current?: CanvasMediaVersion }) {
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
    useEffect(() => { setExpanded(false); setCopied(false); }, [version.id]);
    return (
        <aside className="flex min-w-0 flex-col">
            <div className="flex items-baseline justify-between gap-2">
                <span className="text-lg font-semibold" style={{ color: theme.node.text }}>V{version.number}</span>
                <span className="text-xs" style={{ color: theme.node.muted }}>{formatRelativeTime(version.createdAt)}</span>
            </div>
            <span className="mt-2 text-xs" style={{ color: theme.node.muted }}>{formatAbsolute(version.createdAt)} · {version.source === "upload" ? "上传" : "生成"}{version.id === current?.id ? " · 当前" : ""}</span>
            {rows.length ? (
                <dl className="m-0 mt-4 flex flex-col gap-2 border-t pt-4 text-sm" style={{ borderColor: theme.toolbar.border }}>
                    {rows.map(([label, value]) => (
                        <div key={label} className="flex items-baseline justify-between gap-3">
                            <dt style={{ color: theme.node.muted }}>{label}</dt>
                            <dd className="m-0 min-w-0 truncate text-right" style={{ color: theme.node.text }} title={value}>{value}</dd>
                        </div>
                    ))}
                </dl>
            ) : null}
            <div className="mt-4 border-t pt-4" style={{ borderColor: theme.toolbar.border }}>
                <div className="mb-2 flex items-center gap-2 text-sm">
                    <span style={{ color: theme.node.muted }}>提示词</span>
                    {promptDiffers ? <span className="rounded px-2 py-0.5 text-[11px]" style={{ background: theme.toolbar.activeBg, color: theme.node.text }}>与当前不同</span> : null}
                </div>
                {prompt ? (
                    <>
                        <p className={`m-0 whitespace-pre-wrap break-words text-sm leading-relaxed ${expanded ? "max-h-48 overflow-y-auto" : "line-clamp-5"}`} style={{ color: theme.node.text }}>{prompt}</p>
                        <div className="mt-2 flex items-center gap-3 text-xs">
                            <button type="button" className="inline-flex items-center gap-1" style={{ color: theme.node.muted }} onClick={() => { copyToClipboard(prompt); setCopied(true); }}>{copied ? <Check className="size-3" /> : <Copy className="size-3" />}{copied ? "已复制" : "复制提示词"}</button>
                            {prompt.length > 90 ? <button type="button" style={{ color: theme.node.muted }} onClick={() => setExpanded((value) => !value)}>{expanded ? "收起" : "展开全部"}</button> : null}
                        </div>
                    </>
                ) : <p className="m-0 text-sm" style={{ color: theme.node.muted }}>{version.source === "upload" ? "上传版本没有提示词" : "这一版没有提示词"}</p>}
            </div>
        </aside>
    );
}

function VersionThumb({ node, version, selected, current, onHover, onSelect, onAdopt }: { node: CanvasNodeData; version: CanvasMediaVersion; selected: boolean; current: boolean; onHover: () => void; onSelect: () => void; onAdopt: () => void }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const url = useResourceAccessUrl(version.media.storageKey, version.media.previewContent || version.media.content, { variant: "original" });
    return (
        <button type="button" role="option" aria-selected={selected} data-version-id={version.id} title={current ? `V${version.number} 当前版本` : `双击切换到 V${version.number}`} className="flex w-32 shrink-0 flex-col gap-2 text-left outline-none" onPointerEnter={onHover} onFocus={onSelect} onClick={onSelect} onDoubleClick={onAdopt}>
            <span className="relative block h-[72px] w-full overflow-hidden rounded-lg" style={{ background: theme.node.fill, boxShadow: selected ? `0 0 0 2px ${theme.node.text}` : `inset 0 0 0 1px ${theme.toolbar.border}` }}>
                {node.type === CanvasNodeType.Audio ? <span className="grid size-full place-items-center text-xs" style={{ color: theme.node.muted }}>音频</span> : url ? <img src={url} alt="" className="size-full object-contain" /> : <span className="grid size-full place-items-center"><ImageOff className="size-4" /></span>}
                {current ? <span className="absolute left-1.5 top-1.5 inline-flex h-5 items-center gap-0.5 rounded bg-black/60 px-1.5 text-[10px] text-white"><Check className="size-2.5" />当前</span> : null}
            </span>
            <span className="flex items-baseline justify-between px-0.5 text-xs">
                <span className="font-semibold" style={{ color: theme.node.text }}>V{version.number}</span>
                <span className="truncate" style={{ color: theme.node.muted }}>{formatThumbTime(version.createdAt)}</span>
            </span>
        </button>
    );
}

function VersionLightbox({ version, nodeType, onClose }: { version: CanvasMediaVersion; nodeType?: CanvasNodeData["type"]; onClose: () => void }) {
    const url = useResourceAccessUrl(version.media.storageKey, version.media.content || version.media.previewContent, { variant: nodeType === CanvasNodeType.Video ? "playback" : "original" });
    if (!url) return null;
    return <Image src={url} alt={`V${version.number}`} style={{ display: "none" }} preview={{ visible: true, src: url, onVisibleChange: (visible) => { if (!visible) onClose(); } }} />;
}

function MediaUnavailable() {
    return <span className="absolute inset-0 flex flex-col items-center justify-center gap-2 text-xs text-white/70"><History className="size-5" />媒体不可用</span>;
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

function formatBytes(bytes: number) {
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
}

export function applyAdoptedMediaVersion(nodes: CanvasNodeData[], nodeId: string, versionId: string) {
    return nodes.map((node) => (node.id === nodeId ? adoptMediaVersion(node, versionId) || node : node));
}

export function applyRemovedMediaVersion(nodes: CanvasNodeData[], nodeId: string, versionId: string) {
    return nodes.map((node) => (node.id === nodeId ? removeMediaVersion(node, versionId) || node : node));
}

export function extractedMediaVersionNode(nodes: CanvasNodeData[], nodeId: string, versionId: string) {
    const node = nodes.find((item) => item.id === nodeId);
    return node ? createNodeFromMediaVersion(node, versionId) : null;
}
