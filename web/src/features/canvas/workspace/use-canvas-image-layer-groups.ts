import { useEffect, useRef, type Dispatch, type SetStateAction } from "react";

import { imageLayerCompositeSignature } from "@/features/canvas/lib/canvas-image-layers";
import { composeCanvasImageLayerGroup } from "@/features/canvas/services/canvas-image-layer-compositor";
import { uploadImage } from "@/shared/media/image-storage";
import type { CanvasNodeData } from "@/shared/types/canvas";

export function useCanvasImageLayerGroups({
    enabled,
    nodes,
    nodesRef,
    setNodes,
}: {
    enabled: boolean;
    nodes: CanvasNodeData[];
    nodesRef: { current: CanvasNodeData[] };
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
}) {
    const jobs = useRef(new Map<string, string>());
    const failed = useRef(new Map<string, string>());
    const scope = useRef(0);

    useEffect(() => {
        if (!enabled) return;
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
            const epoch = ++scope.current;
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
                    if (scope.current !== epoch || !liveGroup || imageLayerCompositeSignature(liveGroup, nodesRef.current) !== signature) return;
                    const uploaded = await uploadImage(blob);
                    setNodes((current) =>
                        current.map((node) => {
                            const live = node.metadata?.imageLayerGroup;
                            if (node.id !== root.id || !live || imageLayerCompositeSignature(live, current) !== signature) return node;
                            return {
                                ...node,
                                metadata: {
                                    ...node.metadata,
                                    content: uploaded.url,
                                    storageKey: uploaded.storageKey,
                                    mimeType: uploaded.mimeType,
                                    bytes: uploaded.bytes,
                                    naturalWidth: uploaded.width,
                                    naturalHeight: uploaded.height,
                                    imageLayerGroup: { ...live, width: uploaded.width, height: uploaded.height, compositeSignature: signature, compositeStatus: "ready", compositeError: undefined },
                                },
                            };
                        }),
                    );
                    failed.current.delete(root.id);
                })
                .catch((error) => {
                    const message = error instanceof Error ? error.message : "合成失败";
                    failed.current.set(root.id, signature);
                    setNodes((current) =>
                        current.map((node) =>
                            node.id === root.id && node.metadata?.imageLayerGroup
                                ? { ...node, metadata: { ...node.metadata, imageLayerGroup: { ...node.metadata.imageLayerGroup, compositeStatus: "error", compositeError: message } } }
                                : node,
                        ),
                    );
                })
                .finally(() => {
                    if (jobs.current.get(root.id) === signature) jobs.current.delete(root.id);
                });
        }
    }, [enabled, nodes, nodesRef, setNodes]);
}
