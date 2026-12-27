import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { collectPendingMediaVersions } from "@/features/canvas/lib/canvas-media-versions";
import {
    deleteCanvasMediaVersion,
    listCanvasMediaVersions,
    registerCanvasMediaVersion,
    type CanvasMediaVersionApiRecord,
} from "@/features/canvas/services/api/canvas-media-versions";
import { flushCanvasStorePersistence } from "@/features/canvas";
import { hasRemoteUserDataSyncSession, saveRemoteCanvasIfDirty } from "@/shared/runtime-bridge";
import type { CanvasMediaVersion, CanvasNodeData } from "@/shared/types/canvas";

function mapRemoteMediaVersion(record: CanvasMediaVersionApiRecord): CanvasMediaVersion {
    return {
        id: record.id,
        number: record.number,
        createdAt: record.createdAt,
        source: record.source,
        media: record.media,
        ...(record.candidates ? { candidates: record.candidates } : {}),
        ...(record.generation ? { generation: record.generation } : {}),
        ...(record.parentVersionId ? { parentVersionId: record.parentVersionId } : {}),
    };
}

/**
 * 按父→子拓扑顺序排列待登记版本（Kahn 算法）：
 * 确保任意指向集合内父版本的子版本都在父版本之后提交，避免后端 409 父版本缺失拒写。
 */
export function sortMediaVersionsTopologically(versions: readonly CanvasMediaVersion[]): CanvasMediaVersion[] {
    if (versions.length <= 1) return [...versions];
    const byId = new Map<string, CanvasMediaVersion>();
    const originalOrder = new Map<string, number>();
    versions.forEach((version, index) => {
        if (!byId.has(version.id)) {
            byId.set(version.id, version);
            originalOrder.set(version.id, index);
        }
    });
    const inDegree = new Map<string, number>();
    const children = new Map<string, string[]>();
    for (const version of byId.values()) {
        const parentId = version.parentVersionId;
        if (parentId && parentId !== version.id && byId.has(parentId)) {
            inDegree.set(version.id, 1);
            const list = children.get(parentId) || [];
            list.push(version.id);
            children.set(parentId, list);
        } else {
            inDegree.set(version.id, 0);
        }
    }
    const compare = (leftId: string, rightId: string) => {
        const left = byId.get(leftId)!;
        const right = byId.get(rightId)!;
        if (left.number !== right.number) return left.number - right.number;
        const leftTime = Date.parse(left.createdAt || "");
        const rightTime = Date.parse(right.createdAt || "");
        if (Number.isFinite(leftTime) && Number.isFinite(rightTime) && leftTime !== rightTime) return leftTime - rightTime;
        return (originalOrder.get(leftId) ?? 0) - (originalOrder.get(rightId) ?? 0);
    };
    const ready = [...byId.keys()].filter((id) => (inDegree.get(id) ?? 0) === 0).sort(compare);
    const ordered: CanvasMediaVersion[] = [];
    const visited = new Set<string>();
    while (ready.length) {
        const currentId = ready.shift()!;
        if (visited.has(currentId)) continue;
        visited.add(currentId);
        ordered.push(byId.get(currentId)!);
        for (const childId of children.get(currentId) || []) {
            const nextDegree = (inDegree.get(childId) ?? 1) - 1;
            inDegree.set(childId, nextDegree);
            if (nextDegree <= 0) {
                ready.push(childId);
                ready.sort(compare);
            }
        }
    }
    if (ordered.length < byId.size) {
        for (const version of byId.values()) {
            if (!visited.has(version.id)) ordered.push(version);
        }
    }
    return ordered;
}

/**
 * 画布媒体版本远端同步 Hook：
 * - 纯派生未登记 ID 差集（按父→子拓扑序），零 render 期 ref 变异；
 * - 无远端同步会话（!hasRemoteUserDataSyncSession()）时明确阻断 POST 登记；
 * - 删除操作透传 AbortSignal 并在卸载时中止，防卸后 setState。
 */
export function useMediaVersionRemoteSync({
    node,
    projectId,
    onVersionsSynced,
}: {
    node: CanvasNodeData;
    projectId?: string;
    onVersionsSynced?: (nodeId: string, records: CanvasMediaVersion[]) => void;
}) {
    const pendingVersions = useMemo(() => collectPendingMediaVersions(node), [node]);
    const [syncedVersions, setSyncedVersions] = useState<ReadonlyMap<string, CanvasMediaVersion>>(() => new Map());
    const [failedVersionIds, setFailedVersionIds] = useState<ReadonlySet<string>>(() => new Set());
    const [retryAttempt, setRetryAttempt] = useState(0);
    const [remoteVersions, setRemoteVersions] = useState<CanvasMediaVersion[]>([]);
    const [remoteTotal, setRemoteTotal] = useState(0);
    const [remoteHasMore, setRemoteHasMore] = useState(false);
    const [remotePage, setRemotePage] = useState(1);
    const [remoteLoading, setRemoteLoading] = useState(false);
    const [remoteError, setRemoteError] = useState("");
    const [registrationError, setRegistrationError] = useState("");
    const [failedRegistrationCount, setFailedRegistrationCount] = useState(0);

    const remoteListLoadedRef = useRef(false);
    const loadMoreAbortRef = useRef<AbortController | null>(null);
    const deleteAbortRef = useRef<AbortController | null>(null);
    const onVersionsSyncedRef = useRef(onVersionsSynced);
    useEffect(() => {
        onVersionsSyncedRef.current = onVersionsSynced;
    }, [onVersionsSynced]);

    // 纯派生未登记且未处于失败等待人工重试的差集（按父→子拓扑序），杜绝部分成功触发失败项死循环重试。
    const unregisteredVersions = useMemo(
        () =>
            sortMediaVersionsTopologically(
                pendingVersions.filter((version) => !syncedVersions.has(version.id) && !failedVersionIds.has(version.id)),
            ),
        [failedVersionIds, pendingVersions, syncedVersions],
    );
    const unregisteredIdsKey = useMemo(() => unregisteredVersions.map((version) => version.id).join("\0"), [unregisteredVersions]);

    useEffect(() => () => {
        loadMoreAbortRef.current?.abort();
        loadMoreAbortRef.current = null;
        deleteAbortRef.current?.abort();
        deleteAbortRef.current = null;
    }, []);

    useEffect(() => {
        if (!projectId) return;
        const shouldRegister = unregisteredVersions.length > 0 && hasRemoteUserDataSyncSession();
        const shouldFetchList = !remoteListLoadedRef.current || retryAttempt > 0;
        if (!shouldRegister && !shouldFetchList) return;

        const controller = new AbortController();
        let active = true;
        setRemoteLoading(true);
        setRemoteError("");
        if (shouldRegister) {
            setRegistrationError("");
            setFailedRegistrationCount(0);
        }

        void (async () => {
            if (shouldRegister) {
                const newlySynced: CanvasMediaVersion[] = [];
                const newlyFailedIds: string[] = [];
                const failedMessages: string[] = [];
                let parentCanvasReady = true;
                try {
                    await flushCanvasStorePersistence();
                    await saveRemoteCanvasIfDirty(projectId);
                } catch (error) {
                    if (!active || controller.signal.aborted) return;
                    parentCanvasReady = false;
                    const message = error instanceof Error ? error.message : "父画布同步失败";
                    failedMessages.push(`父画布尚未同步到云端：${message}`);
                    for (const version of unregisteredVersions) newlyFailedIds.push(version.id);
                }

                if (parentCanvasReady) {
                    for (const version of unregisteredVersions) {
                        if (!active || controller.signal.aborted) return;
                        try {
                            const record = await registerCanvasMediaVersion(
                                projectId,
                                {
                                    id: version.id,
                                    nodeId: node.id,
                                    ...(version.parentVersionId ? { parentVersionId: version.parentVersionId } : {}),
                                    source: version.source,
                                    media: version.media,
                                    ...(version.candidates?.length ? { candidates: version.candidates } : {}),
                                    ...(version.generation ? { generation: version.generation } : {}),
                                    dedupKey: `id:${version.id}`,
                                },
                                controller.signal,
                            );
                            newlySynced.push(mapRemoteMediaVersion(record));
                        } catch (error) {
                            if (!active || controller.signal.aborted) return;
                            newlyFailedIds.push(version.id);
                            failedMessages.push(error instanceof Error ? error.message : "登记版本失败");
                        }
                    }
                }

                if (!active || controller.signal.aborted) return;
                if (newlySynced.length) {
                    const mergedMap = new Map(syncedVersions);
                    for (const item of newlySynced) mergedMap.set(item.id, item);
                    setSyncedVersions(mergedMap);
                    onVersionsSyncedRef.current?.(node.id, Array.from(mergedMap.values()));
                }
                if (newlyFailedIds.length) {
                    setFailedVersionIds((prev) => {
                        const next = new Set(prev);
                        for (const id of newlyFailedIds) next.add(id);
                        return next;
                    });
                }
                if (failedMessages.length) {
                    const unresolvedCount = parentCanvasReady ? failedMessages.length : unregisteredVersions.length;
                    setFailedRegistrationCount(unresolvedCount);
                    setRegistrationError(`有 ${unresolvedCount} 个本地版本尚未登记：失败原因：${failedMessages[0] || "请稍后重试"}`);
                } else {
                    setFailedRegistrationCount(0);
                    setRegistrationError("");
                }
            }

            if (shouldFetchList) {
                try {
                    const page = await listCanvasMediaVersions(projectId, node.id, 1, 20, controller.signal);
                    if (!active || controller.signal.aborted) return;
                    setRemoteVersions(page.items.map(mapRemoteMediaVersion));
                    setRemoteTotal(page.total);
                    setRemoteHasMore(page.hasMore);
                    setRemotePage(page.page);
                    remoteListLoadedRef.current = true;
                } catch (error) {
                    if (active && !controller.signal.aborted) {
                        setRemoteError(error instanceof Error ? error.message : "读取服务端版本历史失败");
                    }
                }
            }
            if (active) setRemoteLoading(false);
        })();

        return () => {
            active = false;
            controller.abort();
        };
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [projectId, node.id, unregisteredIdsKey, retryAttempt]);

    const loadMoreVersions = useCallback(async () => {
        if (!projectId || !remoteHasMore || remoteLoading) return;
        loadMoreAbortRef.current?.abort();
        const controller = new AbortController();
        loadMoreAbortRef.current = controller;
        setRemoteLoading(true);
        setRemoteError("");
        try {
            const page = await listCanvasMediaVersions(projectId, node.id, remotePage + 1, 20, controller.signal);
            if (controller.signal.aborted) return;
            setRemoteVersions((prev) => [...prev, ...page.items.map(mapRemoteMediaVersion)]);
            setRemoteTotal(page.total);
            setRemoteHasMore(page.hasMore);
            setRemotePage(page.page);
        } catch (error) {
            if (!controller.signal.aborted) setRemoteError(error instanceof Error ? error.message : "加载更多版本失败");
        } finally {
            if (loadMoreAbortRef.current === controller) {
                loadMoreAbortRef.current = null;
                setRemoteLoading(false);
            }
        }
    }, [node.id, projectId, remoteHasMore, remoteLoading, remotePage]);

    const deleteRemoteVersion = useCallback(
        async (versionId: string): Promise<"deleted" | "aborted" | "failed"> => {
            if (!projectId) return "deleted";
            deleteAbortRef.current?.abort();
            const controller = new AbortController();
            deleteAbortRef.current = controller;
            try {
                await deleteCanvasMediaVersion(projectId, versionId, controller.signal);
                if (controller.signal.aborted) return "aborted";
                return "deleted";
            } catch (error) {
                if (controller.signal.aborted) return "aborted";
                const status = (error as { status?: number }).status;
                if (status === 404) return "deleted";
                setRemoteError(error instanceof Error ? error.message : "删除版本失败");
                return "failed";
            } finally {
                if (deleteAbortRef.current === controller) deleteAbortRef.current = null;
            }
        },
        [projectId],
    );

    const removeRemoteVersionLocally = useCallback((versionId: string) => {
        setRemoteVersions((prev) => {
            const next = prev.filter((item) => item.id !== versionId);
            if (next.length !== prev.length) setRemoteTotal((total) => Math.max(0, total - 1));
            return next;
        });
    }, []);

    const retryRegistration = useCallback(() => {
        setFailedVersionIds(new Set());
        setRetryAttempt((value) => value + 1);
    }, []);

    return {
        remoteVersions,
        remoteTotal,
        remoteHasMore,
        remoteLoading,
        remoteError,
        setRemoteError,
        registrationError,
        failedRegistrationCount,
        loadMoreVersions,
        deleteRemoteVersion,
        removeRemoteVersionLocally,
        retryRegistration,
    };
}
