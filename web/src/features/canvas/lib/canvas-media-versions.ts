import { nanoid } from "nanoid";

import { CanvasNodeType, type CanvasMediaVersion, type CanvasMediaVersionCandidate, type CanvasMediaVersionGeneration, type CanvasMediaVersionMedia, type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";

/** 每个节点保留最近的版本数；超出时丢弃最早的非当前版本。 */
export const MEDIA_VERSION_LIMIT = 30;

const MEDIA_KEYS = [
    "content",
    "storageKey",
    "previewContent",
    "mimeType",
    "bytes",
    "durationMs",
    "hasAudio",
    "waveform",
    "waveformVersion",
    "naturalWidth",
    "naturalHeight",
    "imageRotation",
    "assetId",
] as const satisfies readonly (keyof CanvasMediaVersionMedia)[];

const GENERATION_KEYS = [
    "prompt",
    "model",
    "channelId",
    "logicalModelId",
    "size",
    "quality",
    "imageResolution",
    "imageParameters",
    "transparentBackground",
    "count",
    "seconds",
    "vquality",
    "mode",
    "negativePrompt",
    "references",
    "taskId",
    "generationSpec",
    "firstFrameNodeId",
    "lastFrameNodeId",
    "videoReferenceMode",
    "videoEditOperation",
    "generateAudio",
    "watermark",
    "audioVoice",
    "audioFormat",
    "audioSpeed",
    "audioInstructions",
    "audioMode",
] as const satisfies readonly (keyof CanvasMediaVersionGeneration)[];

/** 恢复生成参数时只覆盖这些字段，媒体原件、任务状态与节点位置保持不变。 */
const RESTORE_CONFIG_KEYS = [
    "model",
    "channelId",
    "logicalModelId",
    "size",
    "quality",
    "imageResolution",
    "imageParameters",
    "transparentBackground",
    "count",
    "seconds",
    "vquality",
    "mode",
    "negativePrompt",
    "generationSpec",
    "firstFrameNodeId",
    "lastFrameNodeId",
    "videoReferenceMode",
    "videoEditOperation",
    "generateAudio",
    "watermark",
    "audioVoice",
    "audioFormat",
    "audioSpeed",
    "audioInstructions",
    "audioMode",
] as const satisfies readonly (keyof CanvasNodeMetadata)[];

const INLINE_DATA_URL_LIMIT = 2048;

type MediaVersionSource = CanvasMediaVersion["source"];

function isMediaVersionNode(node: CanvasNodeData | null | undefined): node is CanvasNodeData {
    if (!node) return false;
    if (node.type !== CanvasNodeType.Image && node.type !== CanvasNodeType.Video && node.type !== CanvasNodeType.Audio) return false;
    const metadata = node.metadata;
    return !metadata?.isBatchRoot && !metadata?.batchRootId && !metadata?.imageLayerGroup && !metadata?.imageLayer && !metadata?.layerExtraction;
}

function hasMedia(media: Pick<CanvasNodeMetadata, "content" | "storageKey"> | undefined) {
    return Boolean(media?.storageKey || media?.content);
}

function mediaIdentity(media: Pick<CanvasNodeMetadata, "content" | "storageKey"> | undefined) {
    return media?.storageKey || media?.content || "";
}

function snapshotMedia(metadata: CanvasNodeMetadata | undefined): CanvasMediaVersionMedia {
    const media: CanvasMediaVersionMedia = {};
    for (const key of MEDIA_KEYS) {
        const value = metadata?.[key];
        if (value !== undefined && value !== null && value !== "") Object.assign(media, { [key]: value });
    }
    if (media.storageKey && media.content?.startsWith("data:") && media.content.length > INLINE_DATA_URL_LIMIT) delete media.content;
    if (media.storageKey && media.previewContent?.startsWith("data:") && media.previewContent.length > INLINE_DATA_URL_LIMIT) delete media.previewContent;
    return media;
}

function cloneSnapshotValue<T>(value: T): T {
    if (value === null || typeof value !== "object") return value;
    return JSON.parse(JSON.stringify(value)) as T;
}

function snapshotGeneration(metadata: CanvasNodeMetadata | undefined): CanvasMediaVersionGeneration | undefined {
    const generation: CanvasMediaVersionGeneration = {};
    for (const key of GENERATION_KEYS) {
        const value = metadata?.[key];
        if (value !== undefined && value !== null && value !== "") Object.assign(generation, { [key]: cloneSnapshotValue(value) });
    }
    return Object.keys(generation).length ? generation : undefined;
}

function inferSource(metadata: CanvasNodeMetadata | undefined): MediaVersionSource {
    return metadata?.taskId || metadata?.generationType ? "generate" : "upload";
}

export function resetGenerationTaskMetadata(metadata: CanvasNodeMetadata | undefined, status: CanvasNodeMetadata["status"] = "idle"): CanvasNodeMetadata {
    return {
        ...(metadata || {}),
        status,
        errorDetails: undefined,
        generationFailure: undefined,
        clientTaskId: undefined,
        taskId: undefined,
        videoDraftSourceTaskId: undefined,
        taskBackend: undefined,
    };
}

export function listMediaVersions(node: CanvasNodeData | null | undefined): CanvasMediaVersion[] {
    return [...(node?.metadata?.mediaVersions || [])].sort((left, right) => left.number - right.number);
}

/** 合并节点展示投影与服务端分页历史：按版本内容身份/ID 去重并保持版本号升序。 */
export function mergeMediaVersions(local: readonly CanvasMediaVersion[], remote: readonly CanvasMediaVersion[]): CanvasMediaVersion[] {
    const byId = new Map<string, CanvasMediaVersion>();
    for (const version of local) {
        if (!version?.id) continue;
        byId.set(version.id, version);
    }
    // 服务端记录带权威版本号/创建时间，同 ID 时覆盖本地投影，避免跨端版本号不一致。
    for (const version of remote) {
        if (!version?.id) continue;
        byId.set(version.id, version);
    }
    return [...byId.values()].sort((left, right) => left.number - right.number);
}

/** 合并/排序本地待登记版本：裁剪暂存区在前、本地最近版本在后，按版本号升序去重。 */
export function collectPendingMediaVersions(node: CanvasNodeData | null | undefined): CanvasMediaVersion[] {
    const byId = new Map<string, CanvasMediaVersion>();
    for (const version of [...(node?.metadata?.mediaVersionArchive || []), ...(node?.metadata?.mediaVersions || [])]) {
        if (!version?.id || byId.has(version.id)) continue;
        byId.set(version.id, version);
    }
    return [...byId.values()].sort((left, right) => left.number - right.number || left.createdAt.localeCompare(right.createdAt) || left.id.localeCompare(right.id));
}

function findMediaVersion(node: CanvasNodeData | null | undefined, versionId: string, extraVersions?: readonly CanvasMediaVersion[]) {
    return node?.metadata?.mediaVersions?.find((item) => item.id === versionId) || extraVersions?.find((item) => item.id === versionId);
}

/** 当前显示的媒体对应的版本；节点媒体被其他路径改写后不再认定旧指针。 */
export function currentMediaVersion(node: CanvasNodeData | null | undefined): CanvasMediaVersion | undefined {
    const identity = mediaIdentity(node?.metadata);
    if (!identity) return undefined;
    const versions = node?.metadata?.mediaVersions || [];
    const pointed = versions.find((version) => version.id === node?.metadata?.currentMediaVersionId);
    if (pointed && (versionMatchesIdentity(pointed, identity, node?.metadata?.currentMediaCandidateIndex))) return pointed;
    return versions.find((version) => versionMatchesIdentity(version, identity));
}

function versionMatchesIdentity(version: CanvasMediaVersion, identity: string, candidateIndex?: number) {
    if (mediaIdentity(version.media) === identity) return true;
    const candidates = version.candidates || [];
    if (typeof candidateIndex === "number" && candidates[candidateIndex] && mediaIdentity(candidates[candidateIndex].media) === identity) return true;
    return candidates.some((candidate) => mediaIdentity(candidate.media) === identity);
}

/** 版本候选列表；无持久候选数组时把当前媒体视为唯一候选。 */
export function mediaVersionCandidates(version: CanvasMediaVersion | undefined): CanvasMediaVersionCandidate[] {
    if (!version) return [];
    const persisted = (version.candidates || []).filter((candidate) => candidate?.media && hasMedia(candidate.media));
    if (persisted.length) return persisted;
    return hasMedia(version.media) ? [{ outputIndex: 0, label: "当前", media: version.media }] : [];
}

/** 把版本与其选中候选合成展示投影，不修改持久版本。 */
export function mediaVersionWithCandidate(version: CanvasMediaVersion, candidateIndex: number): CanvasMediaVersion {
    const candidate = mediaVersionCandidates(version)[candidateIndex];
    return candidate ? { ...version, media: candidate.media } : version;
}

/** 存在可回看的版本（不只是当前显示的那一个）时才提供版本入口。 */
export function hasMediaVersionHistory(node: CanvasNodeData | null | undefined) {
    if (!isMediaVersionNode(node)) return false;
    const current = currentMediaVersion(node);
    return (node.metadata?.mediaVersions || []).some((version) => version.id !== current?.id);
}

function trimVersionsWithOverflow(versions: CanvasMediaVersion[], keepId: string): { kept: CanvasMediaVersion[]; dropped: CanvasMediaVersion[] } {
    if (versions.length <= MEDIA_VERSION_LIMIT) return { kept: versions, dropped: [] };
    const sorted = [...versions].sort((left, right) => left.number - right.number);
    const dropped = sorted.filter((version) => version.id !== keepId).slice(0, versions.length - MEDIA_VERSION_LIMIT);
    const removed = new Set(dropped.map((version) => version.id));
    return { kept: versions.filter((version) => !removed.has(version.id)), dropped };
}

function mergeMediaVersionArchive(archive: readonly CanvasMediaVersion[] | undefined, dropped: readonly CanvasMediaVersion[]): CanvasMediaVersion[] | undefined {
    if (!dropped.length) return archive ? [...archive] : undefined;
    const byId = new Map<string, CanvasMediaVersion>();
    for (const version of [...(archive || []), ...dropped]) {
        if (!version?.id || byId.has(version.id)) continue;
        byId.set(version.id, version);
    }
    return [...byId.values()].sort((left, right) => left.number - right.number || left.createdAt.localeCompare(right.createdAt) || left.id.localeCompare(right.id));
}

/** 登记成功后用服务端记录回写本地版本号/快照，并移除已登记的裁剪暂存项。 */
export function applyRegisteredMediaVersions(node: CanvasNodeData, records: readonly CanvasMediaVersion[], syncedIds: readonly string[]): CanvasNodeData {
    if (!node.metadata || (!syncedIds.length && !records.length)) return node;
    const synced = new Set(syncedIds);
    const recordById = new Map(records.map((record) => [record.id, record]));
    let changed = false;
    const mediaVersions = node.metadata.mediaVersions?.map((version) => {
        if (!synced.has(version.id)) return version;
        const record = recordById.get(version.id);
        if (!record) return version;
        const nextVersion: CanvasMediaVersion = {
            ...version,
            number: record.number,
            createdAt: record.createdAt,
            source: record.source,
            media: record.media,
            ...(record.candidates ? { candidates: record.candidates } : {}),
            ...(record.generation ? { generation: record.generation } : {}),
            ...(record.parentVersionId ? { parentVersionId: record.parentVersionId } : {}),
        };
        if (JSON.stringify(nextVersion) === JSON.stringify(version)) return version;
        changed = true;
        return nextVersion;
    });
    const archiveBefore = node.metadata.mediaVersionArchive || [];
    const archiveAfter = archiveBefore.filter((version) => !synced.has(version.id));
    if (archiveAfter.length !== archiveBefore.length) changed = true;
    if (!changed) return node;
    const metadata: CanvasNodeMetadata = { ...node.metadata, ...(mediaVersions ? { mediaVersions } : {}) };
    if (archiveAfter.length) metadata.mediaVersionArchive = archiveAfter;
    else delete metadata.mediaVersionArchive;
    return { ...node, metadata };
}

/** 把节点当前媒体登记为版本并设为当前；同一资源只登记一次。 */
export function ensureCurrentMediaVersion(node: CanvasNodeData, options: { source?: MediaVersionSource; now?: string } = {}): CanvasNodeData {
    if (!isMediaVersionNode(node) || !hasMedia(node.metadata)) return node;
    const existing = currentMediaVersion(node);
    if (existing) {
        return existing.id === node.metadata?.currentMediaVersionId ? node : { ...node, metadata: { ...node.metadata, currentMediaVersionId: existing.id } };
    }
    const versions = node.metadata?.mediaVersions || [];
    const previous = versions.find((item) => item.id === node.metadata?.currentMediaVersionId) || [...versions].sort((left, right) => right.number - left.number)[0];
    const version: CanvasMediaVersion = {
        id: nanoid(),
        number: versions.reduce((max, item) => Math.max(max, item.number), 0) + 1,
        createdAt: options.now || new Date().toISOString(),
        source: options.source || inferSource(node.metadata),
        media: snapshotMedia(node.metadata),
        generation: snapshotGeneration(node.metadata),
        ...(previous ? { parentVersionId: previous.id } : {}),
    };
    const trimmed = trimVersionsWithOverflow([...versions, version], version.id);
    const archived = mergeMediaVersionArchive(node.metadata?.mediaVersionArchive, trimmed.dropped);
    return {
        ...node,
        metadata: {
            ...node.metadata,
            mediaVersions: trimmed.kept,
            ...(archived?.length ? { mediaVersionArchive: archived } : {}),
            currentMediaVersionId: version.id,
        },
    };
}

/** 原位替换媒体前调用：保证旧媒体已经进入历史，返回需要带入新状态的版本字段。 */
export function mediaVersionFieldsBeforeReplace(node: CanvasNodeData | null | undefined): Pick<CanvasNodeMetadata, "mediaVersions" | "currentMediaVersionId" | "currentMediaCandidateIndex"> {
    if (!node || !isMediaVersionNode(node)) return {};
    const recorded = ensureCurrentMediaVersion(node);
    return { mediaVersions: recorded.metadata?.mediaVersions, currentMediaVersionId: recorded.metadata?.currentMediaVersionId, currentMediaCandidateIndex: undefined };
}

/** 提交前被清空媒体的运行时快照；只保存在执行器/任务运行内存中，不改变文档 schema。 */
export type CanvasReplacedMediaSnapshot = Partial<CanvasMediaVersionMedia>;

/** 清空节点当前媒体前保存可恢复快照（保留完整 content/storageKey 与媒体元数据）。 */
export function snapshotReplacedMedia(node: CanvasNodeData | null | undefined): CanvasReplacedMediaSnapshot | undefined {
    const metadata = node?.metadata;
    if (!metadata) return undefined;
    const snapshot: Record<string, unknown> = {};
    for (const key of MEDIA_KEYS) {
        const value = metadata[key];
        if (value !== undefined && value !== null && value !== "") snapshot[key] = cloneSnapshotValue(value);
    }
    return Object.keys(snapshot).length ? (snapshot as CanvasReplacedMediaSnapshot) : undefined;
}

/** 提交失败/取消/停止后，仅在节点没有新结果时恢复旧媒体字段；状态与失败信息保持不变。 */
export function restoreReplacedMedia(metadata: CanvasNodeMetadata | undefined, snapshot: CanvasReplacedMediaSnapshot | undefined): CanvasNodeMetadata | undefined {
    if (!metadata || !snapshot || hasMedia(metadata)) return metadata;
    const restored: Record<string, unknown> = { ...metadata };
    for (const key of MEDIA_KEYS) {
        const value = snapshot[key];
        if (value !== undefined && value !== null && value !== "") restored[key] = cloneSnapshotValue(value);
    }
    return restored as CanvasNodeMetadata;
}

/** 当前无媒体时从 currentMediaVersionId 指向的旧版本恢复媒体，保留节点状态与任务信息。 */
export function restoreMediaFromCurrentVersion(metadata: CanvasNodeMetadata | undefined): CanvasNodeMetadata | undefined {
    if (!metadata || hasMedia(metadata)) return metadata;
    const version = metadata.mediaVersions?.find((item) => item.id === metadata.currentMediaVersionId);
    if (!version || !hasMedia(version.media)) return metadata;
    const restored: Record<string, unknown> = { ...metadata };
    for (const key of MEDIA_KEYS) {
        const value = version.media[key];
        if (value !== undefined && value !== null && value !== "") restored[key] = cloneSnapshotValue(value);
    }
    return restored as CanvasNodeMetadata;
}

/** 生成结果原位提交后登记为当前版本；失败、生成中和批次节点不登记。 */
export function recordCommittedMediaVersion(node: CanvasNodeData): CanvasNodeData {
    const status = node.metadata?.status;
    if (status === "loading" || status === "error") return node;
    return ensureCurrentMediaVersion(node, { source: "generate" });
}

/** 上传替换：旧媒体先入历史，新媒体作为当前版本；媒体类型变化时历史不再有意义。 */
export function recordReplacedMediaVersion(previous: CanvasNodeData | undefined, next: CanvasNodeData, source: MediaVersionSource): CanvasNodeData {
    if (!previous || previous.type !== next.type) {
        const cleared = { ...next, metadata: { ...next.metadata, mediaVersions: undefined, currentMediaVersionId: undefined, currentMediaCandidateIndex: undefined } };
        return ensureCurrentMediaVersion(cleared, { source });
    }
    const carried = { ...next, metadata: { ...next.metadata, ...mediaVersionFieldsBeforeReplace(previous) } };
    return ensureCurrentMediaVersion(carried, { source });
}

type MediaVersionAdoptBlock = "loading" | "missing";

export function mediaVersionAdoptBlock(node: CanvasNodeData | null | undefined): MediaVersionAdoptBlock | null {
    if (!node) return "missing";
    if (node.metadata?.status === "loading" || node.metadata?.fileUpload === "uploading") return "loading";
    return null;
}

function adoptedGeometry(node: CanvasNodeData, media: CanvasMediaVersionMedia) {
    const keepSize = node.type === CanvasNodeType.Audio || node.metadata?.freeResize;
    const width = media.naturalWidth;
    const height = media.naturalHeight;
    if (keepSize || !width || !height) return { width: node.width, height: node.height };
    const longest = Math.max(node.width, node.height);
    return width >= height ? { width: longest, height: Math.round((longest * height) / width) } : { width: Math.round((longest * width) / height), height: longest };
}

/** 切换到指定版本：只替换媒体与来源信息，提示词和下一次生成参数保持不变。 */
export function adoptMediaVersion(node: CanvasNodeData, versionId: string, extraVersions?: readonly CanvasMediaVersion[]): CanvasNodeData | null {
    const version = findMediaVersion(node, versionId, extraVersions);
    if (!version || !hasMedia(version.media)) return null;
    const base = ensureCurrentMediaVersion(node);
    const mergedVersions = extraVersions?.length ? mergeMediaVersions(base.metadata?.mediaVersions || [], extraVersions) : base.metadata?.mediaVersions || [];
    const trimmed = trimVersionsWithOverflow(mergedVersions, version.id);
    const archived = mergeMediaVersionArchive(base.metadata?.mediaVersionArchive, trimmed.dropped);
    const metadata: CanvasNodeMetadata = resetGenerationTaskMetadata({
        ...base.metadata,
        mediaVersions: trimmed.kept,
        ...(archived?.length ? { mediaVersionArchive: archived } : {}),
        currentMediaVersionId: version.id,
        currentMediaCandidateIndex: undefined,
    }, "success");
    for (const key of MEDIA_KEYS) Object.assign(metadata, { [key]: version.media[key] });
    metadata.currentMediaVersionId = version.id;
    metadata.currentMediaCandidateIndex = undefined;
    return { ...node, ...adoptedGeometry(node, version.media), metadata };
}

/** 指定版本内某个候选为当前（保留版本与候选数组，不新建版本）；无候选时等同切换版本。 */
export function adoptMediaVersionCandidate(node: CanvasNodeData, versionId: string, candidateIndex: number, extraVersions?: readonly CanvasMediaVersion[]): CanvasNodeData | null {
    const version = findMediaVersion(node, versionId, extraVersions);
    const candidates = mediaVersionCandidates(version);
    const candidate = candidates[candidateIndex];
    if (!version || !candidate || !hasMedia(candidate.media)) return null;
    const base = ensureCurrentMediaVersion(node);
    const mergedVersions = extraVersions?.length ? mergeMediaVersions(base.metadata?.mediaVersions || [], extraVersions) : base.metadata?.mediaVersions || [];
    const trimmed = trimVersionsWithOverflow(mergedVersions, version.id);
    const archived = mergeMediaVersionArchive(base.metadata?.mediaVersionArchive, trimmed.dropped);
    const metadata: CanvasNodeMetadata = resetGenerationTaskMetadata({
        ...base.metadata,
        mediaVersions: trimmed.kept,
        ...(archived?.length ? { mediaVersionArchive: archived } : {}),
        currentMediaVersionId: version.id,
        currentMediaCandidateIndex: (version.candidates?.length || 0) > 1 ? candidateIndex : undefined,
    }, "success");
    for (const key of MEDIA_KEYS) Object.assign(metadata, { [key]: candidate.media[key] });
    metadata.currentMediaVersionId = version.id;
    if (!(version.candidates?.length || 0)) metadata.currentMediaCandidateIndex = undefined;
    return { ...node, ...adoptedGeometry(node, candidate.media), metadata };
}

/** 从版本的指定候选创建独立分支节点，不继承版本历史与任务绑定。 */
export function createNodeFromMediaVersionCandidate(node: CanvasNodeData, versionId: string, candidateIndex: number, id = nanoid(), extraVersions?: readonly CanvasMediaVersion[]): CanvasNodeData | null {
    const version = findMediaVersion(node, versionId, extraVersions);
    const candidates = mediaVersionCandidates(version);
    const candidate = candidates[candidateIndex];
    if (!version || !candidate || !hasMedia(candidate.media)) return null;
    const metadata: CanvasNodeMetadata = resetGenerationTaskMetadata(node.metadata, "success");
    for (const key of MEDIA_KEYS) Object.assign(metadata, { [key]: candidate.media[key] });
    delete metadata.mediaVersions;
    delete metadata.mediaVersionArchive;
    delete metadata.currentMediaVersionId;
    delete metadata.currentMediaCandidateIndex;
    delete metadata.versionOfNodeId;
    delete metadata.versionLabel;
    delete metadata.versionPrimary;
    delete metadata.assetId;
    metadata.prompt = version.generation?.prompt ?? metadata.prompt;
    metadata.composerContent = version.generation?.prompt ?? metadata.composerContent;
    metadata.copiedFromNodeId = node.id;
    metadata.generationResultPlacement = "replace-node";
    const geometry = adoptedGeometry({ ...node, metadata: { ...node.metadata, freeResize: false } }, candidate.media);
    const suffix = candidates.length > 1 ? ` · 候选${candidateIndex + 1}` : "";
    return {
        ...node,
        id,
        title: `${node.title.replace(/ · V\d+$/, "")} · V${version.number}${suffix}`,
        position: { x: node.position.x + node.width + 48, y: node.position.y },
        ...geometry,
        metadata,
    };
}

/** 删除非当前版本；当前版本不能删除。 */
export function removeMediaVersion(node: CanvasNodeData, versionId: string): CanvasNodeData | null {
    const versions = node.metadata?.mediaVersions || [];
    if (!versions.some((version) => version.id === versionId) || currentMediaVersion(node)?.id === versionId) return null;
    return { ...node, metadata: { ...node.metadata, mediaVersions: versions.filter((version) => version.id !== versionId) } };
}

/** 版本预览用的临时节点：复用现有媒体组件，不写回画布。 */


/** 把某个版本取出为独立节点，放在原节点右侧，不携带版本历史和任务绑定。 */
export function createNodeFromMediaVersion(node: CanvasNodeData, versionId: string, id = nanoid(), extraVersions?: readonly CanvasMediaVersion[]): CanvasNodeData | null {
    const version = findMediaVersion(node, versionId, extraVersions);
    if (!version || !hasMedia(version.media)) return null;
    const metadata: CanvasNodeMetadata = resetGenerationTaskMetadata(node.metadata, "success");
    for (const key of MEDIA_KEYS) Object.assign(metadata, { [key]: version.media[key] });
    delete metadata.mediaVersions;
    delete metadata.mediaVersionArchive;
    delete metadata.currentMediaVersionId;
    delete metadata.currentMediaCandidateIndex;
    delete metadata.versionOfNodeId;
    delete metadata.versionLabel;
    delete metadata.versionPrimary;
    delete metadata.assetId;
    metadata.prompt = version.generation?.prompt ?? metadata.prompt;
    metadata.composerContent = version.generation?.prompt ?? metadata.composerContent;
    metadata.copiedFromNodeId = node.id;
    metadata.generationResultPlacement = "replace-node";
    const geometry = adoptedGeometry({ ...node, metadata: { ...node.metadata, freeResize: false } }, version.media);
    return {
        ...node,
        id,
        title: `${node.title.replace(/ · V\d+$/, "")} · V${version.number}`,
        position: { x: node.position.x + node.width + 48, y: node.position.y },
        ...geometry,
        metadata,
    };
}

/** 版本快照有可恢复的生成配置时，才提供参数恢复入口。 */
export function mediaVersionHasGenerationConfig(version: CanvasMediaVersion | undefined) {
    const generation = version?.generation;
    return Boolean(generation && (generation.generationSpec || generation.model || generation.prompt));
}

type RestoreGenerationConfigResult = {
    node: CanvasNodeData;
    restoredKeys: string[];
    blockedReasons: string[];
};
/**
 * 从历史版本恢复生成参数：只覆盖提示词与生成配置，不切换当前媒体、不改变任务状态与布局。
 * 已保存的参考绑定如指向已不存在的画布节点，整次恢复拒绝并列出缺失对象，避免留下半套引用。
 */
export function restoreGenerationConfigFromVersion(node: CanvasNodeData, versionId: string, availableNodeIds?: ReadonlySet<string>, extraVersions?: readonly CanvasMediaVersion[]): RestoreGenerationConfigResult {
    const version = findMediaVersion(node, versionId, extraVersions);
    if (!version) return { node, restoredKeys: [], blockedReasons: ["找不到要恢复的历史版本"] };
    const generation = version.generation;
    if (!mediaVersionHasGenerationConfig(version) || !generation) return { node, restoredKeys: [], blockedReasons: ["该版本没有保存可恢复的生成参数"] };
    const blockedReasons: string[] = [];
    const rawSpec = generation.generationSpec;
    const bindings = rawSpec && typeof rawSpec === "object" && Array.isArray((rawSpec as Record<string, unknown>).referenceBindings)
        ? ((rawSpec as Record<string, unknown>).referenceBindings as Array<Record<string, unknown>>)
        : [];
    if (availableNodeIds) {
        const missing = bindings
            .map((binding) => (typeof binding.nodeId === "string" ? binding.nodeId : ""))
            .filter((nodeId) => nodeId && !availableNodeIds.has(nodeId));
        if (missing.length) blockedReasons.push(`该版本引用的资源已不存在：${[...new Set(missing)].join("、")}`);
    }
    if (blockedReasons.length) return { node, restoredKeys: [], blockedReasons };

    const metadata: CanvasNodeMetadata = { ...node.metadata };
    const restoredKeys: string[] = [];
    const generationRecord = generation as Record<string, unknown>;
    for (const key of RESTORE_CONFIG_KEYS) {
        if (Object.prototype.hasOwnProperty.call(generationRecord, key) && generationRecord[key] !== undefined) {
            (metadata as Record<string, unknown>)[key] = cloneSnapshotValue(generationRecord[key]);
            restoredKeys.push(key);
        } else {
            delete (metadata as Record<string, unknown>)[key];
        }
    }
    if (typeof generation.prompt === "string") {
        metadata.prompt = generation.prompt;
        metadata.composerContent = generation.prompt;
        restoredKeys.push("prompt");
    }
    return { node: { ...node, metadata }, restoredKeys, blockedReasons: [] };
}
