import { useEffect, useRef, type Dispatch, type SetStateAction } from "react";

import { imageLayerCompositeSignature } from "@/features/canvas/lib/canvas-image-layers";
import { composeCanvasImageLayerGroup } from "@/features/canvas/services/canvas-image-layer-compositor";
import { uploadImage } from "@/shared/media/image-storage";
import type { CanvasNodeData } from "@/shared/types/canvas";

export function useCanvasImageLayerGroups({
    enabled,
    projectId,
    nodes,
    nodesRef,
    setNodes,
}: {
    enabled: boolean;
    projectId: string;
    nodes: CanvasNodeData[];
    nodesRef: { current: CanvasNodeData[] };
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
}) {
    const jobs = useRef(new Map<string, string>());
    const failed = useRef(new Map<string, string>());
    const groupEpochs = useRef(new Map<string, number>());
    const projectEpochRef = useRef(0);

    // 切换画布项目或卸载时使所有在途重合成失效，防止跨项目回写。
    useEffect(() => {
        projectEpochRef.current += 1;
        jobs.current.clear();
        failed.current.clear();
        groupEpochs.current.clear();
        return () => {
            projectEpochRef.current += 1;
        };
    }, [projectId]);

    useEffect(() => {
        if (!enabled) return;
        const activeProjectEpoch = projectEpochRef.current;
        for (const root of nodes) {
            const group = root.metadata?.imageLayerGroup;
            if (!group?.layers?.length || root.metadata?.status === "loading") continue;
            const signature = imageLayerCompositeSignature(group, nodes);
            if (group.compositeSignature === signature) {
                if (group.compositeStatus !== "ready") {
                    setNodes((current) =>
                        current.map((node) => {
                            const live = node.metadata?.imageLayerGroup;
                            return node.id === root.id && live
                                ? { ...node, metadata: { ...node.metadata, imageLayerGroup: { ...live, compositeStatus: "ready", compositeError: undefined } } }
                                : node;
                        }),
                    );
                }
                continue;
            }
            if (jobs.current.has(root.id) || (group.compositeStatus === "error" && failed.current.get(root.id) === signature)) continue;
            // 按 root.id 独立维护重合成代次，避免多图层组并发重合成时互相覆盖或误丢弃结果。
            const groupEpoch = (groupEpochs.current.get(root.id) ?? 0) + 1;
            groupEpochs.current.set(root.id, groupEpoch);
            jobs.current.set(root.id, signature);
            setNodes((current) =>
                current.map((node) =>
                    node.id === root.id && node.metadata?.imageLayerGroup
                        ? { ...node, metadata: { ...node.metadata, imageLayerGroup: { ...node.metadata.imageLayerGroup, compositeStatus: "updating", compositeError: undefined } } }
                        : node,
                ),
            );
            void composeCanvasImageLayerGroup(group, nodes)
                .then(async (blob) => {
                    const liveGroup = nodesRef.current.find((node) => node.id === root.id)?.metadata?.imageLayerGroup;
                    if (
                        projectEpochRef.current !== activeProjectEpoch ||
                        groupEpochs.current.get(root.id) !== groupEpoch ||
                        !liveGroup ||
                        imageLayerCompositeSignature(liveGroup, nodesRef.current) !== signature
                    ) return;
                    const uploaded = await uploadImage(blob);
                    const currentRoot = nodesRef.current.find((node) => node.id === root.id);
                    const latestGroup = currentRoot?.metadata?.imageLayerGroup;
                    if (
                        projectEpochRef.current !== activeProjectEpoch ||
                        groupEpochs.current.get(root.id) !== groupEpoch ||
                        !currentRoot ||
                        !latestGroup ||
                        imageLayerCompositeSignature(latestGroup, nodesRef.current) !== signature
                    ) return;
                    const attachedMetadata: CanvasNodeData["metadata"] = {
                        ...currentRoot.metadata,
                        content: uploaded.url,
                        storageKey: uploaded.storageKey,
                        mimeType: uploaded.mimeType,
                        bytes: uploaded.bytes,
                        naturalWidth: uploaded.width,
                        naturalHeight: uploaded.height,
                        imageLayerGroup: { ...latestGroup, width: uploaded.width, height: uploaded.height, compositeSignature: signature, compositeStatus: "ready" as const, compositeError: undefined },
                    };
                    setNodes((current) =>
                        current.map((node) => {
                            const live = node.metadata?.imageLayerGroup;
                            if (node.id !== root.id || !live || imageLayerCompositeSignature(live, current) !== signature) return node;
                            return {
                                ...node,
                                metadata: {
                                    ...node.metadata,
                                    content: attachedMetadata?.content,
                                    storageKey: attachedMetadata?.storageKey,
                                    mimeType: attachedMetadata?.mimeType,
                                    bytes: attachedMetadata?.bytes,
                                    naturalWidth: attachedMetadata?.naturalWidth,
                                    naturalHeight: attachedMetadata?.naturalHeight,
                                    imageLayerGroup: attachedMetadata?.imageLayerGroup,
                                },
                            };
                        }),
                    );
                    failed.current.delete(root.id);
                })
                .catch((error) => {
                    if (projectEpochRef.current !== activeProjectEpoch || groupEpochs.current.get(root.id) !== groupEpoch) return;
                    const message = error instanceof Error ? error.message : "合成失败";
                    const liveGroup = nodesRef.current.find((node) => node.id === root.id)?.metadata?.imageLayerGroup;
                    if (!liveGroup || imageLayerCompositeSignature(liveGroup, nodesRef.current) !== signature) return;
                    failed.current.set(root.id, signature);
                    setNodes((current) =>
                        current.map((node) => {
                            const currentGroup = node.metadata?.imageLayerGroup;
                            if (node.id !== root.id || !currentGroup || imageLayerCompositeSignature(currentGroup, current) !== signature) return node;
                            return { ...node, metadata: { ...node.metadata, imageLayerGroup: { ...currentGroup, compositeStatus: "error", compositeError: message } } };
                        }),
                    );
                })
                .finally(() => {
                    if (jobs.current.get(root.id) === signature) jobs.current.delete(root.id);
                    if (projectEpochRef.current !== activeProjectEpoch) return;
                    // 若 in-flight 期间用户有新编辑，重新触发一次观察，杜绝永久卡死 updating。
                    const liveGroup = nodesRef.current.find((node) => node.id === root.id)?.metadata?.imageLayerGroup;
                    if (liveGroup) {
                        const liveSignature = imageLayerCompositeSignature(liveGroup, nodesRef.current);
                        if (liveSignature !== signature && liveGroup.compositeSignature !== liveSignature) {
                            setNodes((current) => [...current]);
                        }
                    }
                });
        }
    }, [enabled, projectId, nodes, nodesRef, setNodes]);
}
