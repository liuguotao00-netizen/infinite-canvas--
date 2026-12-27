import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { Button, Modal, Popconfirm, Segmented } from "antd";
import { SquareArrowOutUpRight, Trash2, X } from "lucide-react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import {
    adoptMediaVersion,
    adoptMediaVersionCandidate,
    createNodeFromMediaVersion,
    createNodeFromMediaVersionCandidate,
    currentMediaVersion,
    listMediaVersions,
    MEDIA_VERSION_LIMIT,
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
                width={940}
                destroyOnHidden
                onCancel={preview ? undefined : onClose}
                styles={{ body: { padding: 0 } }}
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
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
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
            const candidates = mediaVersionCandidates(version);
            const stored = candidateByVersion[version.id];
            if (stored !== undefined && candidates[stored]) return stored;
            const currentIndex = node.metadata?.currentMediaCandidateIndex;
            if (version.id === current?.id && typeof currentIndex === "number" && candidates[currentIndex]) return currentIndex;
            return 0;
        },
        [candidateByVersion, current?.id, node.metadata?.currentMediaCandidateIndex],
    );
    const selectedCandidates = useMemo(() => mediaVersionCandidates(selected), [selected]);
    const selectedCandidateIndex = candidateIndexFor(selected);
    const currentCandidateIndex = useMemo(() => {
        const candidates = mediaVersionCandidates(current);
        const index = node.metadata?.currentMediaCandidateIndex;
        return typeof index === "number" && candidates[index] ? index : 0;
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
                <VersionStage node={node} version={previewedVersion || previewed} current={currentVersionView} comparing={comparing} onPreview={onPreview} />
                <VersionDetails node={node} version={previewedVersion || previewed} current={currentVersionView} />
            </div>

            {selectedCandidates.length > 1 ? (
                <section className="px-6 pt-3" aria-label="版本候选">
                    <div className="flex flex-wrap items-center gap-2 text-xs">
                        <span className="font-medium" style={{ color: theme.node.text }}>版本候选</span>
                        {selectedCandidates.map((candidate, index) => (
                            <button
                                key={`${selected.id}:${candidate.outputIndex}:${index}`}
                                type="button"
                                data-version-candidate-index={index}
                                aria-pressed={index === selectedCandidateIndex}
                                className={`rounded-md border px-2.5 py-1 text-xs transition ${index === selectedCandidateIndex ? "font-medium" : "opacity-70"}`}
                                style={{ borderColor: theme.toolbar.border, color: theme.node.text, background: index === selectedCandidateIndex ? theme.toolbar.activeBg : "transparent" }}
                                onClick={() => setCandidateByVersion((currentMap) => ({ ...currentMap, [selected.id]: index }))}
                            >
                                候选 {index + 1}{candidate.label ? ` · ${candidate.label}` : ""}
                            </button>
                        ))}
                    </div>
                </section>
            ) : null}

            <section className="px-6 pt-5" aria-label="全部版本">
                <div className="mb-2 flex items-center justify-between gap-3 text-sm">
                    <span className="font-medium" style={{ color: theme.node.text }}>
                        全部版本 <span style={{ color: theme.node.muted }}>{Math.max(versions.length, sync.remoteTotal)}</span>
                    </span>
                    <span className="flex items-center gap-2 text-xs" style={{ color: theme.node.muted }}>
                        悬停预览 · ← → 浏览 · Enter 切换
                        {projectId && sync.remoteHasMore ? (
                            <Button size="small" type="link" loading={sync.remoteLoading} onClick={() => void sync.loadMoreVersions()}>加载更多历史</Button>
                        ) : sync.remoteLoading ? <span>正在加载历史…</span> : null}
                    </span>
                </div>
                <div ref={stripRef} role="listbox" aria-label="版本列表" className="-mx-1 flex gap-3 overflow-x-auto px-1 pb-2 pt-1" onPointerLeave={() => setHoverId(null)}>
                    {versions.map((version) => (
                        <VersionThumb
                            key={version.id}
                            node={node}
                            version={version}
                            selected={version.id === selected.id}
                            current={version.id === current?.id}
                            onHover={() => setHoverId(version.id)}
                            onSelect={() => { setHoverId(null); setSelectedId(version.id); }}
                            onAdopt={() => { if (version.id !== current?.id && !adoptBlock && onAdopt(node.id, version.id, versions)) onClose(); }}
                        />
                    ))}
                </div>
            </section>

            {sync.registrationError ? (
                <div role="alert" data-failed-count={sync.failedRegistrationCount} className="flex items-center justify-between gap-2 px-6 pb-1 text-xs text-red-500">
                    <span>{sync.registrationError}</span>
                    <Button size="small" type="link" loading={sync.remoteLoading} onClick={sync.retryRegistration}>重试登记</Button>
                </div>
            ) : null}
            {sync.remoteError ? <div role="alert" className="px-6 pb-1 text-xs text-red-500">{sync.remoteError}</div> : null}

            <footer className="mt-3 flex flex-wrap items-center gap-3 border-t px-6 py-4" style={{ borderColor: theme.toolbar.border }}>
                <div className="flex items-center gap-1">
                    <Button size="small" disabled={!mediaVersionHasGenerationConfig(selected) || adoptBlock === "loading"} onClick={() => onRestore?.(node.id, selected.id, versions)}>恢复此版参数</Button>
                    <Button type="text" size="small" icon={<SquareArrowOutUpRight className="size-3.5" />} title="以该版本或候选创建独立分支节点" onClick={() => { if (selectedCandidates.length > 1 && onExtractCandidate) onExtractCandidate(node.id, selected.id, selectedCandidateIndex, versions); else onExtract(node.id, selected.id, versions); }}>取出为节点</Button>
                    <Popconfirm title={`删除 V${selected.number}？`} description="删除后不能从这张图恢复。" okText="删除" okButtonProps={{ danger: true }} cancelText="取消" disabled={selectedIsCurrent || Boolean(adoptBlock)} onConfirm={() => void deleteSelected()}>
                        <Button type="text" size="small" danger icon={<Trash2 className="size-3.5" />} disabled={selectedIsCurrent || Boolean(adoptBlock)}>删除此版本</Button>
                    </Popconfirm>
                </div>
                <span className="min-w-0 flex-1 truncate text-center text-xs" style={{ color: theme.node.muted }}>{adoptBlock === "loading" ? "生成中不能切换版本" : `节点保留最近 ${MEDIA_VERSION_LIMIT} 个版本，更早历史从画布版本库分页读取`}</span>
                <div className="flex items-center gap-2">
                    <Button onClick={onClose}>取消</Button>
                    <Button
                        type="primary"
                        title={selectedCandidateIsCurrent ? "已是当前版本/候选" : selectedCandidates.length > 1 ? `将 V${selected.number} 候选 ${selectedCandidateIndex + 1} 指定为当前` : `将 V${selected.number} 指定为当前版本`}
                        disabled={selectedCandidateIsCurrent || Boolean(adoptBlock)}
                        onClick={adopt}
                    >
                        {selectedCandidateIsCurrent ? (selectedCandidates.length > 1 ? "已是当前候选" : "已是当前版本") : selectedCandidates.length > 1 ? "设为当前候选" : `切换到 V${selected.number}`}
                    </Button>
                </div>
            </footer>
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
