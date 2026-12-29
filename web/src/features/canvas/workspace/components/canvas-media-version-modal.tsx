import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { Modal, Popconfirm, Tooltip } from "antd";
import { PenLine, SquareArrowOutUpRight, Trash2, X } from "lucide-react";

import {
    adoptMediaVersion,
    adoptMediaVersionCandidate,
    createNodeFromMediaVersion,
    createNodeFromMediaVersionCandidate,
    currentMediaVersion,
    listMediaVersions,
    mediaVersionAdoptBlock,
    mediaVersionCandidates,
    mediaVersionHasGenerationConfig,
    mediaVersionWithCandidate,
    mergeMediaVersions,
    removeMediaVersion,
    restoreGenerationConfigFromVersion,
} from "@/features/canvas/lib/canvas-media-versions";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type CanvasMediaVersion, type CanvasNodeData } from "@/shared/types/canvas";
import { sortMediaVersionsTopologically, useMediaVersionRemoteSync } from "./canvas-media-version-sync";
import { VersionDetails, VersionLightbox, VersionStage, VersionThumb } from "./canvas-media-version-views";
import "./canvas-studio-modal.css";

export { sortMediaVersionsTopologically };

type ViewMode = "single" | "compare";

type MediaVersionActionsProps = {
    node: CanvasNodeData;
    projectId?: string;
    onClose: () => void;
    onAdopt: (nodeId: string, versionId: string, extraVersions?: CanvasMediaVersion[]) => boolean;
    onDelete: (nodeId: string, versionId: string, extraVersions?: CanvasMediaVersion[]) => boolean;
    onExtract: (nodeId: string, versionId: string, extraVersions?: CanvasMediaVersion[]) => void;
    onRestore?: (nodeId: string, versionId: string, extraVersions?: CanvasMediaVersion[]) => boolean;
    onAdoptCandidate?: (nodeId: string, versionId: string, candidateIndex: number, extraVersions?: CanvasMediaVersion[]) => boolean;
    onExtractCandidate?: (nodeId: string, versionId: string, candidateIndex: number, extraVersions?: CanvasMediaVersion[]) => void;
    onVersionsSynced?: (nodeId: string, records: CanvasMediaVersion[]) => void;
};

/** 节点媒体版本历史暗房选片台弹窗：左大画幅预览与胶片缩略轨，右排印式元数据与克制操作栏。 */
export function CanvasMediaVersionModal({
    node,
    projectId,
    onClose,
    onAdopt,
    onDelete,
    onExtract,
    onRestore,
    onAdoptCandidate,
    onExtractCandidate,
    onVersionsSynced,
}: Omit<MediaVersionActionsProps, "node"> & { node: CanvasNodeData | null }) {
    const [enlarged, setEnlarged] = useState<{ nodeId: string; version: CanvasMediaVersion } | null>(null);
    const preview = node && enlarged?.nodeId === node.id ? enlarged.version : null;
    useEffect(() => setEnlarged(null), [node?.id]);
    return (
        <>
            <Modal
                open={Boolean(node)}
                centered
                keyboard={!preview}
                footer={null}
                closable={false}
                width="min(1040px, calc(100vw - 48px))"
                className="atelier-modal"
                destroyOnHidden
                onCancel={preview ? undefined : onClose}
                modalRender={(content) => (
                    <div
                        data-canvas-no-zoom
                        onPointerDown={(event) => event.stopPropagation()}
                        onWheel={(event) => event.stopPropagation()}
                    >
                        {content}
                    </div>
                )}
            >
                {node ? (
                    <MediaVersionPanel
                        key={`${projectId || ""}:${node.id}`}
                        node={node}
                        projectId={projectId}
                        onClose={onClose}
                        onAdopt={onAdopt}
                        onDelete={onDelete}
                        onExtract={onExtract}
                        onRestore={onRestore}
                        onAdoptCandidate={onAdoptCandidate}
                        onExtractCandidate={onExtractCandidate}
                        onVersionsSynced={onVersionsSynced}
                        onPreview={(version) => setEnlarged({ nodeId: node.id, version })}
                    />
                ) : null}
            </Modal>
            {preview ? <VersionLightbox version={preview} nodeType={node?.type} onClose={() => setEnlarged(null)} /> : null}
        </>
    );
}

function MediaVersionPanel({
    node,
    projectId,
    onClose,
    onAdopt,
    onDelete,
    onExtract,
    onRestore,
    onAdoptCandidate,
    onExtractCandidate,
    onVersionsSynced,
    onPreview,
}: MediaVersionActionsProps & { onPreview: (version: CanvasMediaVersion) => void }) {
    const colorTheme = useThemeStore((state) => state.theme);
    const localVersions = useMemo(() => listMediaVersions(node), [node]);
    const sync = useMediaVersionRemoteSync({ node, projectId, onVersionsSynced });

    const versions = useMemo(() => mergeMediaVersions(localVersions, sync.remoteVersions), [localVersions, sync.remoteVersions]);
    const current = useMemo(() => currentMediaVersion(node), [node]);
    const [selectedId, setSelectedId] = useState(() => current?.id || localVersions[localVersions.length - 1]?.id || "");
    const [hoverId, setHoverId] = useState<string | null>(null);
    const [candidateByVersion, setCandidateByVersion] = useState<Record<string, number>>({});
    const [viewMode, setViewMode] = useState<ViewMode>("single");
    const rootRef = useRef<HTMLDivElement>(null);
    const stripRef = useRef<HTMLDivElement>(null);

    const selected = versions.find((version) => version.id === selectedId) || current || versions[versions.length - 1];
    const previewed = versions.find((version) => version.id === hoverId) || selected;

    const candidateIndexFor = useCallback(
        (version: CanvasMediaVersion | undefined) => {
            if (!version) return 0;
            const list = mediaVersionCandidates(version);
            if (!list.length) return 0;
            const explicit = candidateByVersion[version.id];
            if (explicit !== undefined) return Math.min(list.length - 1, Math.max(0, explicit));
            if (version.id === current?.id && typeof node.metadata?.currentMediaCandidateIndex === "number") {
                return Math.min(list.length - 1, Math.max(0, node.metadata.currentMediaCandidateIndex));
            }
            return 0;
        },
        [candidateByVersion, current?.id, node.metadata?.currentMediaCandidateIndex],
    );

    const selectedCandidates = useMemo(() => (selected ? mediaVersionCandidates(selected) : []), [selected]);
    const selectedCandidateIndex = candidateIndexFor(selected);
    const currentCandidateIndex = useMemo(() => {
        if (!current) return 0;
        const list = mediaVersionCandidates(current);
        if (!list.length) return 0;
        if (typeof node.metadata?.currentMediaCandidateIndex === "number") {
            return Math.min(list.length - 1, Math.max(0, node.metadata.currentMediaCandidateIndex));
        }
        return 0;
    }, [current, node.metadata?.currentMediaCandidateIndex]);
    const previewedVersion = useMemo(
        () => (previewed ? mediaVersionWithCandidate(previewed, candidateIndexFor(previewed)) : undefined),
        [candidateIndexFor, previewed],
    );
    const currentVersionView = useMemo(
        () => (current ? mediaVersionWithCandidate(current, currentCandidateIndex) : undefined),
        [current, currentCandidateIndex],
    );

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

    const deleteSelected = useCallback(async () => {
        if (!selected || selectedIsCurrent || adoptBlock) return;
        const target = selected;
        const remoteResult = await sync.deleteRemoteVersion(target.id);
        if (remoteResult !== "deleted") return;
        const localVersion = node.metadata?.mediaVersions?.some((version) => version.id === target.id);
        if (localVersion && !onDelete(node.id, target.id, versions)) {
            sync.setRemoteError("删除本地版本失败，请稍后重试");
            return;
        }
        sync.removeRemoteVersionLocally(target.id);
        sync.setRemoteError("");
        setSelectedId(current?.id || versions.find((version) => version.id !== target.id)?.id || "");
    }, [adoptBlock, current?.id, node.id, node.metadata?.mediaVersions, onDelete, selected, selectedIsCurrent, sync, versions]);

    const selectedCandidateIsCurrent = selectedIsCurrent && selectedCandidateIndex === currentCandidateIndex;
    const adopt = useCallback(() => {
        if (!selected || selectedCandidateIsCurrent || adoptBlock) return;
        if (selectedCandidates.length > 1 && onAdoptCandidate) {
            if (onAdoptCandidate(node.id, selected.id, selectedCandidateIndex, versions)) onClose();
            return;
        }
        if (selectedIsCurrent) return;
        if (onAdopt(node.id, selected.id, versions)) onClose();
    }, [adoptBlock, node.id, onAdopt, onAdoptCandidate, onClose, selected, selectedCandidateIndex, selectedCandidates.length, selectedCandidateIsCurrent, selectedIsCurrent, versions]);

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
        return (
            <div className="atelier-shell rounded-2xl px-6 py-16 text-center text-sm" data-atelier-theme={colorTheme}>
                <span style={{ color: "var(--a-muted)" }}>暂无版本</span>
            </div>
        );
    }

    const canRestoreParams = mediaVersionHasGenerationConfig(selected) && adoptBlock !== "loading";
    const canDelete = !selectedIsCurrent && !adoptBlock;

    return (
        <div
            ref={rootRef}
            tabIndex={-1}
            data-atelier-theme={colorTheme}
            className="atelier-shell grid h-[min(620px,calc(100dvh-48px))] grid-cols-1 overflow-hidden rounded-2xl outline-none md:grid-cols-[minmax(0,1fr)_272px]"
            onKeyDown={handleKeyDown}
        >
            {/* 左：沉浸式暗房选片舞台 + 电影级 Filmstrip 胶片轨 */}
            <section className="atelier-stage relative flex min-h-0 flex-col">
                {isImage ? (
                    <div className="pointer-events-none absolute right-4 top-4 z-20 flex items-center">
                        <div className="pointer-events-auto atelier-hud inline-flex h-7 items-center rounded-full p-0.5 text-xs">
                            <button
                                type="button"
                                className="cursor-pointer rounded-full px-2.5 py-0.5 font-medium transition-colors"
                                style={
                                    !comparing
                                        ? { background: "var(--a-primary-bg)", color: "var(--a-primary-fg)" }
                                        : { color: "var(--a-muted)" }
                                }
                                onClick={() => setViewMode("single")}
                            >
                                单张
                            </button>
                            <button
                                type="button"
                                disabled={!canCompare}
                                className="cursor-pointer rounded-full px-2.5 py-0.5 font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-30"
                                style={
                                    comparing
                                        ? { background: "var(--a-primary-bg)", color: "var(--a-primary-fg)" }
                                        : { color: "var(--a-muted)" }
                                }
                                onClick={() => setViewMode("compare")}
                            >
                                对比
                            </button>
                        </div>
                    </div>
                ) : null}

                {/* 作品绝对主角展示区 */}
                <div className="flex min-h-0 flex-1 items-center justify-center px-7 pb-3 pt-12">
                    <VersionStage
                        node={node}
                        version={previewedVersion || previewed}
                        current={currentVersionView}
                        comparing={comparing}
                        onPreview={onPreview}
                    />
                </div>

                {/* 多候选切换（仅多候选版本时轻浮呈现） */}
                {selectedCandidates.length > 1 ? (
                    <div className="flex flex-wrap items-center justify-center gap-1.5 px-6 pb-2 text-xs" aria-label="版本候选">
                        {selectedCandidates.map((candidate, index) => {
                            const activeCandidate = index === selectedCandidateIndex;
                            return (
                                <button
                                    key={`${selected.id}:${candidate.outputIndex}:${index}`}
                                    type="button"
                                    data-version-candidate-index={index}
                                    aria-pressed={activeCandidate}
                                    className="cursor-pointer rounded-full px-2.5 py-0.5 text-xs font-medium transition-colors"
                                    style={
                                        activeCandidate
                                            ? { background: "var(--a-primary-bg)", color: "var(--a-primary-fg)" }
                                            : { background: "var(--a-well)", color: "var(--a-muted)" }
                                    }
                                    onClick={() => setCandidateByVersion((currentMap) => ({ ...currentMap, [selected.id]: index }))}
                                >
                                    候选 {index + 1}{candidate.label ? ` · ${candidate.label}` : ""}
                                </button>
                            );
                        })}
                    </div>
                ) : null}

                {/* 底部电影级 Filmstrip 胶片缩略轨 */}
                <section className="shrink-0 px-6 pb-5 pt-2" aria-label="全部版本">
                    <div
                        ref={stripRef}
                        role="listbox"
                        aria-label="版本列表"
                        className="flex items-center justify-center gap-2.5 overflow-x-auto px-1 py-1"
                        onPointerLeave={() => setHoverId(null)}
                    >
                        {versions.map((version) => (
                            <VersionThumb
                                key={version.id}
                                node={node}
                                version={version}
                                selected={version.id === selected.id}
                                current={version.id === current?.id}
                                onHover={() => setHoverId(version.id)}
                                onSelect={() => {
                                    setHoverId(null);
                                    setSelectedId(version.id);
                                }}
                                onAdopt={() => {
                                    if (version.id !== current?.id && !adoptBlock && onAdopt(node.id, version.id, versions)) onClose();
                                }}
                            />
                        ))}
                        {projectId && sync.remoteHasMore ? (
                            <button
                                type="button"
                                disabled={sync.remoteLoading}
                                className="atelier-well mb-2.5 flex h-11 shrink-0 cursor-pointer items-center rounded-md px-3 text-xs font-medium"
                                style={{ color: "var(--a-muted)" }}
                                onClick={() => void sync.loadMoreVersions()}
                            >
                                {sync.remoteLoading ? "加载中…" : "更多历史"}
                            </button>
                        ) : null}
                    </div>
                </section>
            </section>

            {/* 右：杂志排印式元数据与克制操作栏 */}
            <aside className="atelier-panel flex min-h-0 flex-col px-5 pb-5 pt-4">
                <div className="flex items-center justify-between gap-2">
                    <span className="truncate text-xs font-medium" style={{ color: "var(--a-muted)" }} title={node.title || "版本历史"}>
                        {node.title || "版本历史"}
                    </span>
                    <button
                        type="button"
                        aria-label="关闭"
                        className="atelier-ghost grid size-7 shrink-0 place-items-center rounded-lg"
                        onClick={onClose}
                    >
                        <X className="size-3.5" strokeWidth={1.75} />
                    </button>
                </div>

                <div className="mt-4 flex min-h-0 flex-1 flex-col overflow-y-auto">
                    <VersionDetails node={node} version={previewedVersion || previewed} current={currentVersionView} />
                </div>

                {sync.registrationError ? (
                    <div
                        role="alert"
                        data-failed-count={sync.failedRegistrationCount}
                        className="mt-2 flex items-center justify-between gap-2 text-xs"
                        style={{ color: "var(--a-danger)" }}
                    >
                        <span className="min-w-0 truncate">{sync.registrationError}</span>
                        <button
                            type="button"
                            disabled={sync.remoteLoading}
                            className="shrink-0 cursor-pointer underline underline-offset-2"
                            style={{ color: "var(--a-danger)" }}
                            onClick={sync.retryRegistration}
                        >
                            重试登记
                        </button>
                    </div>
                ) : null}
                {sync.remoteError ? (
                    <div role="alert" className="mt-2 text-xs" style={{ color: "var(--a-danger)" }}>
                        {sync.remoteError}
                    </div>
                ) : null}
                {adoptBlock === "loading" ? (
                    <div className="mt-2 text-xs" style={{ color: "var(--a-faint)" }}>
                        生成中暂不可切换版本
                    </div>
                ) : null}

                {/* 底部极简操作：轻图标行 + 单一通栏主按钮 */}
                <footer className="mt-4 space-y-2.5 pt-4" style={{ borderTop: "1px solid var(--a-hairline)" }}>
                    <div className="flex items-center justify-between gap-1">
                        <div className="flex items-center gap-1">
                            <Tooltip title="恢复此版参数">
                                <button
                                    type="button"
                                    aria-label="恢复此版参数"
                                    disabled={!canRestoreParams}
                                    className="atelier-ghost inline-flex h-7 items-center gap-1.5 rounded-lg px-2 text-xs"
                                    onClick={() => onRestore?.(node.id, selected.id, versions)}
                                >
                                    <PenLine className="size-3.5" strokeWidth={1.65} aria-hidden="true" />
                                    <span>恢复参数</span>
                                </button>
                            </Tooltip>
                            <Tooltip title="取出为节点">
                                <button
                                    type="button"
                                    aria-label="取出为节点"
                                    className="atelier-ghost grid size-7 place-items-center rounded-lg"
                                    onClick={() => {
                                        if (selectedCandidates.length > 1 && onExtractCandidate) {
                                            onExtractCandidate(node.id, selected.id, selectedCandidateIndex, versions);
                                        } else {
                                            onExtract(node.id, selected.id, versions);
                                        }
                                    }}
                                >
                                    <SquareArrowOutUpRight className="size-3.5" strokeWidth={1.65} aria-hidden="true" />
                                </button>
                            </Tooltip>
                        </div>
                        <Popconfirm
                            title={`删除 V${selected.number}？`}
                            description="删除后无法从此节点恢复。"
                            okText="删除"
                            okButtonProps={{ danger: true }}
                            cancelText="取消"
                            disabled={!canDelete}
                            onConfirm={() => void deleteSelected()}
                        >
                            <Tooltip title="删除此版本">
                                <button
                                    type="button"
                                    aria-label="删除此版本"
                                    disabled={!canDelete}
                                    className="atelier-ghost grid size-7 place-items-center rounded-lg hover:!text-red-500"
                                >
                                    <Trash2 className="size-3.5" strokeWidth={1.65} aria-hidden="true" />
                                </button>
                            </Tooltip>
                        </Popconfirm>
                    </div>

                    <button
                        type="button"
                        title={
                            selectedCandidateIsCurrent
                                ? "已是当前版本/候选"
                                : selectedCandidates.length > 1
                                  ? `将 V${selected.number} 候选 ${selectedCandidateIndex + 1} 指定为当前`
                                  : `将 V${selected.number} 指定为当前版本`
                        }
                        disabled={selectedCandidateIsCurrent || Boolean(adoptBlock)}
                        className="atelier-cta flex h-9 w-full items-center justify-center rounded-xl text-xs font-medium"
                        onClick={adopt}
                    >
                        {selectedCandidateIsCurrent
                            ? selectedCandidates.length > 1
                                ? "已是当前候选"
                                : "当前正在使用"
                            : selectedCandidates.length > 1
                              ? "设为当前候选"
                              : `切换到 V${selected.number}`}
                    </button>
                </footer>
            </aside>
        </div>
    );
}

export function applyAdoptedMediaVersion(nodes: CanvasNodeData[], nodeId: string, versionId: string, extraVersions?: CanvasMediaVersion[]) {
    return nodes.map((node) => (node.id === nodeId ? adoptMediaVersion(node, versionId, extraVersions) || node : node));
}

export function applyAdoptedMediaVersionCandidate(nodes: CanvasNodeData[], nodeId: string, versionId: string, candidateIndex: number, extraVersions?: CanvasMediaVersion[]) {
    return nodes.map((node) => (node.id === nodeId ? adoptMediaVersionCandidate(node, versionId, candidateIndex, extraVersions) || node : node));
}

export function extractedMediaVersionCandidateNode(nodes: CanvasNodeData[], nodeId: string, versionId: string, candidateIndex: number, extraVersions?: CanvasMediaVersion[]) {
    const node = nodes.find((item) => item.id === nodeId);
    return node ? createNodeFromMediaVersionCandidate(node, versionId, candidateIndex, undefined, extraVersions) : null;
}

export function applyRemovedMediaVersion(nodes: CanvasNodeData[], nodeId: string, versionId: string) {
    return nodes.map((node) => (node.id === nodeId ? removeMediaVersion(node, versionId) || node : node));
}

export function extractedMediaVersionNode(nodes: CanvasNodeData[], nodeId: string, versionId: string, extraVersions?: CanvasMediaVersion[]) {
    const node = nodes.find((item) => item.id === nodeId);
    return node ? createNodeFromMediaVersion(node, versionId, undefined, extraVersions) : null;
}

/** 从选定版本恢复生成参数：只更新目标节点的配置，不改变媒体、布局和其他节点。 */
export function applyRestoredMediaVersionConfig(nodes: CanvasNodeData[], nodeId: string, versionId: string, extraVersions?: CanvasMediaVersion[]) {
    const current = nodes.find((node) => node.id === nodeId);
    if (!current) return { nodes, changed: false, blockedReasons: ["找不到要恢复配置的节点"] };
    const result = restoreGenerationConfigFromVersion(current, versionId, new Set(nodes.map((node) => node.id)), extraVersions);
    if (result.blockedReasons.length || result.node === current) return { nodes, changed: false, blockedReasons: result.blockedReasons };
    return { nodes: nodes.map((node) => (node.id === nodeId ? result.node : node)), changed: true, blockedReasons: [] };
}
