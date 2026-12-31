import PQueue from "p-queue";

import { isResourceUrl, resourceIdFromStorageKey, resourceIdFromUrl } from "@/shared/api/resources";
import { getActiveUserScope } from "@/shared/lib/user-scope";
import { assertSafeZipPath, assertZipEntrySize, readZip, readZipEntry } from "@/shared/lib/zip";
import { uploadMediaFile } from "@/shared/media/file-storage";
import { uploadImage } from "@/shared/media/image-storage";
import { isLocalMediaStorageKey, isPermanentUploadError } from "@/shared/media/media-store";
import { normalizeCanvasProject } from "@/features/canvas/lib/canvas-metadata";
import { CanvasNodeType, type CanvasNodeData, type CanvasProject } from "@/shared/types/canvas";
import type { CanvasExportAsset, CanvasExportFile } from "../workspace/export-types";

const CANVAS_PACKAGE_APP = "mfncanvas";
const CANVAS_PACKAGE_VERSION = 3;

/**
 * 画布包合法存储键正则：
 * - 云端资源键：`resource:<id>`（1~64 位安全字符）
 * - 本地离线键：`<prefix>:<scope>:<id>`
 */
export const STORAGE_KEY_PATTERN = /^(?:resource:[a-zA-Z0-9_-]{1,64}|[a-zA-Z0-9_-]+:[^:\s]+:[^:\s]+)$/;

const MEDIA_URL_FIELDS = ["content", "previewContent", "previewUrl", "voiceSampleUrl", "url", "dataUrl", "coverUrl"] as const;

/** 与后端 `document.IsRuntimeTransientNodeMetadataKey` 严格对齐的运行态/瞬态键清单（外加跨账号脏键）。 */
const RUNTIME_TRANSIENT_NODE_METADATA_KEYS = new Set<string>([
    "fileUploadProgress",
    "progress",
    "startedAt",
    "fileUpload",
    "taskId",
    "taskStatus",
    "taskError",
    "taskErrorCode",
    "taskProgress",
    "taskStage",
    "taskMediaStage",
    "taskCanRecoverMedia",
    "taskProvider",
    "taskStartedAt",
    "taskCompletedAt",
    "taskDurationMs",
    "taskOfficialStatus",
    "taskReceiptRecorded",
    "taskCreatedAt",
    "taskUpdatedAt",
    "taskClientOperationId",
    "clientTaskId",
    "deliveryReceipt",
    "retryOf",
    "attemptGroupId",
    "error",
    "errorDetails",
    "generationErrorCode",
    "generationOutputCount",
    "generationFailure",
    "generationEffectKeys",
    "failedPromptFingerprint",
    "resourceReloadAvailable",
    "agentGenerationContinuation",
    "assetId",
    "taskBackend",
    "videoDraft",
    "videoDraftStage",
    "videoDraftSourceTaskId",
    "videoDraftResolution",
    "videoDraftError",
    "videoDraftReferenceOnly",
]);

/** 与后端 `document.ResetClonedNodeRuntimeState` 对齐的可复位节点状态枚举。 */
const RESETTABLE_NODE_STATUSES = new Set<string>([
    "loading",
    "stopping",
    "stopped",
    "error",
    "failed",
    "generating",
    "running",
    "queued",
    "pending",
    "processing",
    "submitting",
    "uploading",
    "cancelling",
    "cancelled",
    "completed",
]);

const FATAL_IMPORT_UPLOAD_PATTERN = /\b(?:401|403|413|429)\b|unauthorized|forbidden|quota|storage.?full|登录|权限|超限|过大|只读|配额|禁止|无权/i;

type RewrittenMediaTarget = {
    storageKey: string;
    url: string;
    resourceId: string;
};

type MediaRewriteMaps = {
    byStorageKey: Map<string, RewrittenMediaTarget>;
    byResourceId: Map<string, RewrittenMediaTarget>;
    urlByNewStorageKey: Map<string, string>;
    currentScope: string;
};

type CanvasZipImportResult = {
    projects: CanvasProject[];
    uploadedFiles: number;
};

/**
 * 画布压缩包强校验：
 * - 仅接受 v3 协议，校验项目结构与安全 ZIP 路径；
 * - 支持 `resource:<id>` 云端资源键与三段式本地键；
 * - `seenStorageKeys` 按项目级去重（允许同一 ZIP 内多个画布共享同一云端资源），`seenPaths` 保持包级唯一。
 */
export function parseCanvasExportFile(data: unknown): CanvasExportFile {
    if (!data || typeof data !== "object" || Array.isArray(data)) throw new Error("画布包格式无效");
    const record = data as Record<string, unknown>;
    if (record.app !== CANVAS_PACKAGE_APP || record.version !== CANVAS_PACKAGE_VERSION) throw new Error("画布包版本不受支持");
    if (!Array.isArray(record.projects)) throw new Error("画布包缺少项目列表");
    const seenProjectIds = new Set<string>();
    const seenPaths = new Set<string>();
    const projects = record.projects.map((raw): CanvasExportFile["projects"][number] => {
        if (!raw || typeof raw !== "object" || Array.isArray(raw)) throw new Error("画布项目记录无效");
        const item = raw as Record<string, unknown>;
        const project = item.project;
        if (!project || typeof project !== "object" || Array.isArray(project)) throw new Error("画布项目数据无效");
        const projectRecord = project as Record<string, unknown>;
        if (typeof projectRecord.id !== "string" || !projectRecord.id.trim()) throw new Error("画布项目 ID 无效");
        if (seenProjectIds.has(projectRecord.id)) throw new Error("画布包包含重复项目");
        seenProjectIds.add(projectRecord.id);
        if (typeof projectRecord.title !== "string" || !Array.isArray(projectRecord.nodes) || !Array.isArray(projectRecord.connections) || !Array.isArray(projectRecord.chatSessions)) {
            throw new Error("画布项目结构无效");
        }
        if (!Array.isArray(item.files)) throw new Error("画布项目资源清单无效");
        const prefix = `projects/${projectRecord.id}/files/`;
        const seenStorageKeys = new Set<string>();
        const files = item.files.map((rawFile): CanvasExportAsset => {
            if (!rawFile || typeof rawFile !== "object" || Array.isArray(rawFile)) throw new Error("画布资源记录无效");
            const file = rawFile as Record<string, unknown>;
            if (typeof file.storageKey !== "string" || !STORAGE_KEY_PATTERN.test(file.storageKey)) throw new Error("画布资源存储键无效");
            if (typeof file.path !== "string" || !file.path.startsWith(prefix)) throw new Error("画布资源路径无效");
            assertSafeZipPath(file.path);
            if (typeof file.mimeType !== "string" || !/^[a-z0-9.+-]+\/[a-z0-9.+-]+$/i.test(file.mimeType)) throw new Error("画布资源类型无效");
            if (typeof file.bytes !== "number" || !Number.isFinite(file.bytes) || file.bytes < 0) throw new Error("画布资源体积无效");
            if (seenStorageKeys.has(file.storageKey) || seenPaths.has(file.path)) throw new Error("画布包包含重复资源");
            seenStorageKeys.add(file.storageKey);
            seenPaths.add(file.path);
            return { storageKey: file.storageKey, path: file.path, mimeType: file.mimeType, bytes: file.bytes };
        });
        return { project: project as CanvasProject, files };
    });
    return {
        app: CANVAS_PACKAGE_APP,
        version: CANVAS_PACKAGE_VERSION,
        exportedAt: typeof record.exportedAt === "string" ? record.exportedAt : "",
        projects,
    };
}

function isFatalImportUploadError(error: unknown): boolean {
    if (!error) return false;
    if (typeof error === "object" && "status" in error) {
        const status = Number((error as { status?: unknown }).status);
        if (status === 401 || status === 403 || status === 413 || status === 429) return true;
    }
    if (isPermanentUploadError(error)) return true;
    const message = error instanceof Error ? error.message : String(error);
    return FATAL_IMPORT_UPLOAD_PATTERN.test(message);
}

function inferMediaUploadPrefix(mimeType: string, storageKey: string): string {
    const normalized = mimeType.toLowerCase();
    if (storageKey.startsWith("anchor-audio:")) return "anchor-audio";
    if (normalized.startsWith("video/") || storageKey.startsWith("video:")) return "video";
    if (normalized.startsWith("audio/") || storageKey.startsWith("audio:")) return "audio";
    return "file";
}

function buildUploadBlob(blob: Blob, item: CanvasExportAsset): Blob {
    const typedBlob = blob.type === item.mimeType ? blob : blob.slice(0, blob.size, item.mimeType);
    const basename = item.path.split("/").pop() || "media";
    if (typeof File === "function") {
        try {
            return new File([typedBlob], basename, { type: item.mimeType });
        } catch {
            return typedBlob;
        }
    }
    return typedBlob;
}

function isImageAsset(item: CanvasExportAsset): boolean {
    return item.mimeType.toLowerCase().startsWith("image/") || item.storageKey.startsWith("image:");
}

function lookupMediaTarget(storageKey: string, maps: MediaRewriteMaps): RewrittenMediaTarget | undefined {
    const direct = maps.byStorageKey.get(storageKey);
    if (direct) return direct;
    const oldId = resourceIdFromStorageKey(storageKey);
    return oldId ? maps.byResourceId.get(oldId) : undefined;
}

function isLocalKeyForScope(storageKey: string, scope: string): boolean {
    if (!isLocalMediaStorageKey(storageKey)) return false;
    const firstSep = storageKey.indexOf(":");
    const secondSep = storageKey.indexOf(":", firstSep + 1);
    if (firstSep <= 0 || secondSep <= firstSep + 1) return false;
    return storageKey.slice(firstSep + 1, secondSep) === scope;
}

function rewriteResourceUrlWithVariant(originalUrl: string, targetUrl: string): string {
    if (!targetUrl.startsWith("/api/resources/") || !/[?&]variant=playback\b/.test(originalUrl) || /[?&]variant=/.test(targetUrl)) {
        return targetUrl;
    }
    return `${targetUrl}${targetUrl.includes("?") ? "&" : "?"}variant=playback`;
}

function isPlainRecord(value: unknown): value is Record<string, unknown> {
    return Boolean(value) && typeof value === "object" && !Array.isArray(value);
}

/**
 * 重写裸字符串媒体存储键（用于 `metadata.mask`、`metadata.references` 及版本生成快照）：
 * - 命中 ZIP 内重传映射表时返回新账号 `storageKey`；
 * - 未命中的旧账号 `resource:<id>`、`/api/resources/<id>/file`、`blob:` 或无法还原的旧本地键彻底剥离（返回 `undefined`）；
 * - 外部公开 http(s) URL 原样保留。
 */
function rewriteBareMediaRef(raw: string, maps: MediaRewriteMaps): string | undefined {
    const trimmed = raw.trim();
    if (!trimmed || trimmed.startsWith("blob:")) return undefined;

    const directTarget = lookupMediaTarget(trimmed, maps);
    if (directTarget) return directTarget.storageKey;

    if (isResourceUrl(trimmed)) {
        const urlResourceId = resourceIdFromUrl(trimmed);
        const target = urlResourceId ? maps.byResourceId.get(urlResourceId) : undefined;
        return target ? target.storageKey : undefined;
    }

    if (resourceIdFromStorageKey(trimmed) || isLocalMediaStorageKey(trimmed)) {
        return undefined;
    }

    return trimmed;
}

/**
 * 递归重写画布对象内全部媒体引用，并剥离旧账号 `assetId` 与未随包打入的孤立旧云端/跨账号资源断链。
 */
function rewriteMediaTree(value: unknown, maps: MediaRewriteMaps): void {
    if (Array.isArray(value)) {
        for (const item of value) rewriteMediaTree(item, maps);
        return;
    }
    if (!isPlainRecord(value)) return;

    // 跨账号导入必须清除旧账号素材 ID，由当前账号本地/云端同步重新绑定，彻底避免 409。
    if ("assetId" in value) delete value.assetId;

    let matchedTarget: RewrittenMediaTarget | undefined;
    let oldStorageKey = "";
    let oldResourceId = "";
    let strippedOrphanStorageKey = false;

    if (typeof value.storageKey === "string") {
        oldStorageKey = value.storageKey.trim();
        oldResourceId = resourceIdFromStorageKey(oldStorageKey);
        if (oldStorageKey) {
            const target = lookupMediaTarget(oldStorageKey, maps);
            if (target) {
                matchedTarget = target;
                value.storageKey = target.storageKey;
            } else if (oldResourceId || (isLocalMediaStorageKey(oldStorageKey) && !isLocalKeyForScope(oldStorageKey, maps.currentScope))) {
                // 未打入 ZIP 的孤立旧云端 resource: 或跨账号本地键必须剥离，防止提交后触发后端 409 校验拒绝。
                delete value.storageKey;
                strippedOrphanStorageKey = true;
            }
        }
    }

    if (typeof value.resourceKey === "string") {
        const trimmedKey = value.resourceKey.trim();
        const target = lookupMediaTarget(trimmedKey, maps);
        if (target) {
            value.resourceKey = target.storageKey;
        } else if (resourceIdFromStorageKey(trimmedKey)) {
            delete value.resourceKey;
        }
    }

    for (const extraKeyField of ["voiceSampleResourceKey", "drawingStorageKey"] as const) {
        if (typeof value[extraKeyField] !== "string") continue;
        const trimmedKey = value[extraKeyField].trim();
        if (!trimmedKey) {
            delete value[extraKeyField];
            continue;
        }
        const target = lookupMediaTarget(trimmedKey, maps);
        if (target) {
            value[extraKeyField] = target.storageKey;
            if (extraKeyField === "voiceSampleResourceKey" && target.url) {
                value.voiceSampleUrl = target.url;
            }
        } else if (
            resourceIdFromStorageKey(trimmedKey) ||
            (isLocalMediaStorageKey(trimmedKey) && !isLocalKeyForScope(trimmedKey, maps.currentScope))
        ) {
            delete value[extraKeyField];
        }
    }

    if (typeof value.resourceId === "string") {
        const trimmedId = value.resourceId.trim();
        const target = maps.byResourceId.get(trimmedId);
        if (target?.resourceId) {
            value.resourceId = target.resourceId;
        } else if (trimmedId) {
            delete value.resourceId;
        }
    }

    if (typeof value.mask === "string") {
        const rewrittenMask = rewriteBareMediaRef(value.mask, maps);
        if (rewrittenMask) value.mask = rewrittenMask;
        else delete value.mask;
    }

    let strippedReferences = false;
    if (Array.isArray(value.references) && value.references.length > 0) {
        const nextRefs: unknown[] = [];
        for (const entry of value.references) {
            if (typeof entry === "string") {
                const rewrittenRef = rewriteBareMediaRef(entry, maps);
                if (rewrittenRef) nextRefs.push(rewrittenRef);
                else strippedReferences = true;
            } else if (entry !== null && entry !== undefined) {
                nextRefs.push(entry);
            } else {
                strippedReferences = true;
            }
        }
        if (nextRefs.length > 0) {
            value.references = nextRefs;
        } else {
            delete value.references;
        }
    }
    if (strippedReferences && value.generationType === "edit" && !(Array.isArray(value.references) && value.references.length > 0)) {
        delete value.generationType;
    }

    for (const field of MEDIA_URL_FIELDS) {
        if (!(field in value)) continue;
        const raw = value[field];
        if (typeof raw !== "string") continue;
        const trimmed = raw.trim();

        if (!trimmed) {
            if (matchedTarget) value[field] = matchedTarget.url;
            continue;
        }

        if (trimmed.startsWith("blob:")) {
            if (matchedTarget) value[field] = matchedTarget.url;
            else delete value[field];
            continue;
        }

        const bareResourceId = resourceIdFromStorageKey(trimmed);
        if (bareResourceId && trimmed.startsWith("resource:")) {
            const target = maps.byStorageKey.get(trimmed) ?? maps.byResourceId.get(bareResourceId);
            if (target) {
                value[field] = target.url;
            } else {
                delete value[field];
            }
            continue;
        }

        if (isResourceUrl(trimmed)) {
            const urlResourceId = resourceIdFromUrl(trimmed);
            const target = (urlResourceId ? maps.byResourceId.get(urlResourceId) : undefined)
                ?? (matchedTarget && (!oldResourceId || urlResourceId === oldResourceId) ? matchedTarget : undefined);
            if (target) {
                value[field] = rewriteResourceUrlWithVariant(trimmed, target.url);
            } else {
                // 未随 ZIP 打入的孤立旧 `/api/resources/<oldId>/file` 断链必须剥离。
                delete value[field];
            }
            continue;
        }

        if (matchedTarget && oldStorageKey && trimmed === oldStorageKey) {
            value[field] = matchedTarget.url;
            continue;
        }

        if (strippedOrphanStorageKey && oldStorageKey && trimmed === oldStorageKey) {
            delete value[field];
        }
    }

    for (const child of Object.values(value)) {
        if (child && typeof child === "object") rewriteMediaTree(child, maps);
    }
}

function hasMaterializedNodeMedia(metadata: Record<string, unknown>): boolean {
    for (const field of ["storageKey", "content"] as const) {
        const value = metadata[field];
        if (typeof value === "string" && value.trim()) return true;
    }
    return false;
}

function sanitizeImportedNode(node: CanvasNodeData, maps: MediaRewriteMaps): CanvasNodeData {
    if (!node || typeof node !== "object" || !isPlainRecord(node.metadata)) return node;
    const metadata = node.metadata as Record<string, unknown>;

    for (const key of Object.keys(metadata)) {
        if (RUNTIME_TRANSIENT_NODE_METADATA_KEYS.has(key)) {
            delete metadata[key];
        }
    }

    // 媒体节点仅含 storageKey、原 content 缺失时补齐可展示 url（绝不覆写文本节点正文）。
    if (node.type !== CanvasNodeType.Text && typeof metadata.storageKey === "string") {
        const newUrl = maps.urlByNewStorageKey.get(metadata.storageKey);
        const currentContent = typeof metadata.content === "string" ? metadata.content.trim() : "";
        if (newUrl && !currentContent) {
            metadata.content = newUrl;
        }
    }

    if (typeof metadata.status === "string") {
        const normalizedStatus = metadata.status.trim().toLowerCase();
        if (RESETTABLE_NODE_STATUSES.has(normalizedStatus)) {
            metadata.status = hasMaterializedNodeMedia(metadata) ? "success" : "idle";
        }
    }

    // 复位未完成的本地图像预处理运行态（如导出时处于 processing/error），避免导入后节点永久卡在转圈态。
    if (isPlainRecord(metadata.mediaConversion)) {
        const conv = metadata.mediaConversion;
        const convStatus = typeof conv.status === "string" ? conv.status.trim().toLowerCase() : "";
        if (convStatus === "processing" || convStatus === "error") {
            conv.status = hasMaterializedNodeMedia(metadata) ? "completed" : "idle";
            delete conv.errorMessage;
        }
    }
    return node;
}

function sanitizeImportedProject(rawProject: CanvasProject, maps: MediaRewriteMaps): CanvasProject {
    const project = structuredClone(rawProject);
    delete project.revision;
    delete project.remoteContentHash;
    delete project.pendingAgentRequest;
    if ((project as { connectionStyle?: unknown }).connectionStyle == null) {
        delete project.connectionStyle;
    }

    rewriteMediaTree(project, maps);

    project.nodes = (project.nodes || []).map((node) => sanitizeImportedNode(node, maps));
    project.chatSessions = (project.chatSessions || []).map((session) => ({ ...session }));

    return normalizeCanvasProject(project);
}

/**
 * 安全导入画布 ZIP 压缩包：
 * 1. 全量预检 `projects.json` 与所有 ZIP 媒体条目完整性；
 * 2. 通过 `PQueue({ concurrency: 4 })` 将每个媒体文件按当前账号重新上传（离线/未开云存储自动落入当前账号 scope 本地键）；
 *    遇 401/403/配额满等致命上传错误立刻中止导入并抛出，绝不落半残画布；
 * 3. 构建 `oldStorageKey` 与 `oldResourceId` 双映射表递归重写全部媒体引用；
 * 4. 彻底清洗旧账号 `assetId`、运行态/任务态脏字段与未打包的孤立旧 `resource:` 断链，并将进行中状态复位为 `success`/`idle`。
 */
export async function importCanvasZipFile(file: Blob): Promise<CanvasZipImportResult> {
    const zip = await readZip(file);
    const projectFile = zip.get("projects.json");
    if (!projectFile) throw new Error("画布包缺少 projects.json");
    let parsedJson: unknown;
    try {
        parsedJson = JSON.parse(await projectFile.text());
    } catch {
        throw new Error("画布包 projects.json 格式无效");
    }
    const data = parseCanvasExportFile(parsedJson);

    // 先做全量条目读取与体积校验，并按 storageKey 去重收集待重传媒体，避免缺文件时白白上传部分资源。
    const uniqueAssets = new Map<string, { item: CanvasExportAsset; blob: Blob }>();
    for (const entry of data.projects) {
        for (const item of entry.files) {
            const blob = readZipEntry(zip, item.path);
            assertZipEntrySize(item.path, item.bytes, blob);
            if (!uniqueAssets.has(item.storageKey)) {
                uniqueAssets.set(item.storageKey, { item, blob });
            }
        }
    }

    const byStorageKey = new Map<string, RewrittenMediaTarget>();
    const byResourceId = new Map<string, RewrittenMediaTarget>();
    const urlByNewStorageKey = new Map<string, string>();
    const queue = new PQueue({ concurrency: 4 });
    let aborted = false;

    await Promise.all(
        [...uniqueAssets.values()].map(({ item, blob }) =>
            queue.add(async () => {
                if (aborted) return;
                const payload = buildUploadBlob(blob, item);
                try {
                    const uploaded = isImageAsset(item)
                        ? await uploadImage(payload)
                        : await uploadMediaFile(payload, inferMediaUploadPrefix(item.mimeType, item.storageKey));

                    if (uploaded.remoteUploadError || uploaded.remoteUploadStatus !== undefined) {
                        const uploadFailure =
                            uploaded.remoteUploadStatus !== undefined
                                ? Object.assign(new Error(uploaded.remoteUploadError || `HTTP ${uploaded.remoteUploadStatus}`), {
                                      status: uploaded.remoteUploadStatus,
                                  })
                                : uploaded.remoteUploadError;
                        if (isFatalImportUploadError(uploadFailure)) {
                            const detail = uploaded.remoteUploadError || `媒体上传失败（HTTP ${uploaded.remoteUploadStatus}）`;
                            const withStatus =
                                uploaded.remoteUploadStatus !== undefined && !detail.includes(String(uploaded.remoteUploadStatus))
                                    ? `${detail} (HTTP ${uploaded.remoteUploadStatus})`
                                    : detail;
                            throw new Error(withStatus);
                        }
                    }
                    const newStorageKey = uploaded.storageKey?.trim();
                    if (!newStorageKey) {
                        throw new Error(`资源上传未返回有效存储键：${item.path}`);
                    }
                    const target: RewrittenMediaTarget = {
                        storageKey: newStorageKey,
                        url: uploaded.url || "",
                        resourceId: resourceIdFromStorageKey(newStorageKey),
                    };
                    byStorageKey.set(item.storageKey, target);
                    const oldResourceId = resourceIdFromStorageKey(item.storageKey);
                    if (oldResourceId) byResourceId.set(oldResourceId, target);
                    if (target.url) urlByNewStorageKey.set(target.storageKey, target.url);
                } catch (error) {
                    aborted = true;
                    queue.clear();
                    throw error;
                }
            }),
        ),
    );

    const maps: MediaRewriteMaps = {
        byStorageKey,
        byResourceId,
        urlByNewStorageKey,
        currentScope: getActiveUserScope(),
    };

    const projects = data.projects.map((entry) => sanitizeImportedProject(entry.project, maps));
    return {
        projects,
        uploadedFiles: uniqueAssets.size,
    };
}
