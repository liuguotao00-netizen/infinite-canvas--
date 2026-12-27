import { useCallback, useEffect } from "react";
import { nanoid } from "nanoid";

import { uploadImage } from "@/shared/media/image-storage";
import { uploadMediaFile } from "@/shared/media/file-storage";
import { CanvasNodeType, type CanvasDirectorCapture, type CanvasDirectorPanorama, type CanvasDirectorVideo, type CanvasNodeData } from "@/shared/types/canvas";
import { buildImportedVideoNode, getNextDirectorOutputY, imageMetadata } from "../../utils/canvas-node-helpers";
import { fitNodeSize } from "../../utils/canvas-node-size";
import { getContextResourceNodes, isCanvasReferenceNode, setNodeReferenceOrder } from "../../utils/canvas-resource-references";
import { VIDEO_NODE_MAX_HEIGHT, VIDEO_NODE_MAX_WIDTH } from "../canvas-page-shared";
import type { CanvasPageState } from "./use-canvas-page-state";
import type { useCanvasRenderData } from "./use-canvas-render-data";

type CanvasDirectorReferenceDeps = Pick<CanvasPageState,
    | "message"
    | "nodesRef"
    | "setNodes"
    | "setConnections"
    | "commitProjectPatch"
    | "size"
    | "setSelectedNodeIds"
    | "setSelectedConnectionId"
    | "setContextMenu"
    | "setToolbarNodeId"
    | "dialogNodeId"
    | "setDialogNodeId"
    | "openDirectorNodeId"
    | "referencePickerNodeId"
    | "setReferencePickerNodeId"
    | "connectionsRef"
    | "projectId"
>;
type CanvasRenderData = ReturnType<typeof useCanvasRenderData>;
type CanvasDirectorReferenceExtras = Pick<CanvasRenderData, "mediaReferencePanel" | "referenceConnectedNodeIds">;

/** 导演节点输出/连边与节点引用菜单（含引用选择模式）动作。 */
export function useCanvasDirectorReferenceActions(page: CanvasDirectorReferenceDeps, renderData: CanvasDirectorReferenceExtras) {
    const { message, nodesRef, setNodes, setConnections, commitProjectPatch, setSelectedNodeIds, setSelectedConnectionId, setContextMenu, setToolbarNodeId, dialogNodeId, setDialogNodeId, openDirectorNodeId, referencePickerNodeId, setReferencePickerNodeId, connectionsRef, projectId } = page;
    const { mediaReferencePanel, referenceConnectedNodeIds } = renderData;

    const handleDirectorProjectChange = useCallback(
        (project: unknown) => {
            if (!openDirectorNodeId) return;
            setNodes((prev) =>
                prev.map((node) =>
                    node.id === openDirectorNodeId && node.type === CanvasNodeType.Director
                        ? { ...node, metadata: { ...node.metadata, directorProject: project } }
                        : node,
                ),
            );
        },
        [openDirectorNodeId],
    );

    const handleDirectorPanoramaRemoved = useCallback(
        ({ edgeId, sourceNodeId }: Pick<CanvasDirectorPanorama, "edgeId" | "sourceNodeId">) => {
            if (!openDirectorNodeId) return;
            const connection = connectionsRef.current.find(
                (item) => item.id === edgeId && item.fromNodeId === sourceNodeId && item.toNodeId === openDirectorNodeId,
            );
            if (!connection) return;
            setConnections((prev) => prev.filter((item) => item.id !== connection.id));
        },
        [openDirectorNodeId],
    );

    const handleDirectorCapturesSent = useCallback(
        async (directorNodeId: string, captures: CanvasDirectorCapture[]) => {
            const director = nodesRef.current.find((node) => node.id === directorNodeId && node.type === CanvasNodeType.Director);
            if (!director || captures.length === 0) return;

            const hideLoading = message.loading(captures.length > 1 ? "正在发送 " + captures.length + " 张截图到画布..." : "正在发送截图到画布...", 0);
            try {
                const images = await Promise.all(
                    captures.map(async (capture) => {
                        const image = await uploadImage(capture.dataUrl, { localOnly: true });
                        return {
                            id: nanoid(),
                            title: capture.fileName,
                            size: fitNodeSize(image.width, image.height),
                            metadata: imageMetadata(image),
                        };
                    }),
                );
                let y = getNextDirectorOutputY(director, nodesRef.current, connectionsRef.current);
                const imageNodes = images.map((image) => {
                    const node: CanvasNodeData = {
                        id: image.id,
                        type: CanvasNodeType.Image,
                        title: image.title,
                        position: { x: director.position.x + director.width + 96, y },
                        width: image.size.width,
                        height: image.size.height,
                        metadata: image.metadata,
                    };
                    y += node.height + 36;
                    return node;
                });
                commitProjectPatch({
                    nodes: [...nodesRef.current, ...imageNodes],
                    connections: [...connectionsRef.current, ...imageNodes.map((node) => ({ id: nanoid(), fromNodeId: director.id, toNodeId: node.id }))],
                });
                setSelectedNodeIds(new Set(imageNodes.map((node) => node.id)));
                setSelectedConnectionId(null);
                message.success(captures.length > 1 ? "已发送 " + captures.length + " 张截图到画布" : "截图已发送到画布");
            } catch (error) {
                console.error("Send director captures to canvas failed:", error);
                message.error("截图发送到画布失败");
            } finally {
                hideLoading();
            }
        },
        [message, projectId],
    );

    const handleDirectorVideoSent = useCallback(
        async (directorNodeId: string, output: CanvasDirectorVideo) => {
            const director = nodesRef.current.find((node) => node.id === directorNodeId && node.type === CanvasNodeType.Director);
            if (!director) return;

            const hideLoading = message.loading("正在发送视频到画布...", 0);
            try {
                const uploaded = await uploadMediaFile(output.blob, "video");
                const video = {
                    ...uploaded,
                    width: uploaded.width || output.width,
                    height: uploaded.height || output.height,
                    durationMs: uploaded.durationMs || Math.round(output.durationSeconds * 1000),
                };
                const y = getNextDirectorOutputY(director, nodesRef.current, connectionsRef.current);
                const size = fitNodeSize(video.width, video.height, VIDEO_NODE_MAX_WIDTH, VIDEO_NODE_MAX_HEIGHT);
                const node = buildImportedVideoNode(video, output.fileName, {
                    x: director.position.x + director.width + 96 + size.width / 2,
                    y: y + size.height / 2,
                });
                commitProjectPatch({
                    nodes: [...nodesRef.current, node],
                    connections: [...connectionsRef.current, { id: nanoid(), fromNodeId: director.id, toNodeId: node.id }],
                });
                setSelectedNodeIds(new Set([node.id]));
                setSelectedConnectionId(null);
                setDialogNodeId(node.id);
                message.success("视频已发送到画布");
            } catch (error) {
                console.error("Send director video to canvas failed:", error);
                message.error("视频发送到画布失败");
            } finally {
                hideLoading();
            }
        },
        [message, projectId],
    );

    const disconnectNodeReference = useCallback((fromNodeId: string, toNodeId: string) => {
        setConnections((prev) => prev.filter((connection) => connection.fromNodeId !== fromNodeId || connection.toNodeId !== toNodeId));
    }, []);

    const moveNodeReference = useCallback((nodeId: string, movedId: string, targetId: string) => {
        const movableIds = mediaReferencePanel?.movableIds;
        if (nodeId !== dialogNodeId || movedId === targetId || !movableIds?.has(movedId) || !movableIds.has(targetId)) return;
        setConnections((prev) => {
            const ids = getContextResourceNodes(nodeId, nodesRef.current, prev).map((item) => item.id);
            const from = ids.indexOf(movedId);
            const to = ids.indexOf(targetId);
            if (from < 0 || to < 0) return prev;
            const [moved] = ids.splice(from, 1);
            ids.splice(to, 0, moved);
            return setNodeReferenceOrder(prev, nodeId, ids);
        });
    }, [dialogNodeId, mediaReferencePanel]);

    const startNodeReferenceSelection = useCallback((nodeId: string) => {
        setReferencePickerNodeId(nodeId);
        setSelectedNodeIds(new Set([nodeId]));
        setSelectedConnectionId(null);
        setContextMenu(null);
        setToolbarNodeId(null);
        setDialogNodeId(null);
    }, []);

    const exitNodeReferenceSelection = useCallback(() => {
        if (!referencePickerNodeId) return;
        setSelectedNodeIds(new Set([referencePickerNodeId]));
        setDialogNodeId(referencePickerNodeId);
        setReferencePickerNodeId(null);
    }, [referencePickerNodeId]);

    const selectNodeReference = useCallback((fromNodeId: string) => {
        if (!referencePickerNodeId || referenceConnectedNodeIds.has(fromNodeId)) return;
        const source = nodesRef.current.find((node) => node.id === fromNodeId);
        if (!source || !isCanvasReferenceNode(source)) return;
        setConnections((prev) => [...prev, { id: nanoid(), fromNodeId, toNodeId: referencePickerNodeId }]);
    }, [referenceConnectedNodeIds, referencePickerNodeId]);

    useEffect(() => {
        if (!referencePickerNodeId) return;
        const exit = (event: KeyboardEvent) => {
            if (event.key !== "Escape") return;
            event.preventDefault();
            event.stopImmediatePropagation();
            exitNodeReferenceSelection();
        };
        window.addEventListener("keydown", exit, true);
        return () => window.removeEventListener("keydown", exit, true);
    }, [exitNodeReferenceSelection, referencePickerNodeId]);

    return {
        handleDirectorProjectChange,
        handleDirectorPanoramaRemoved,
        handleDirectorCapturesSent,
        handleDirectorVideoSent,
        disconnectNodeReference,
        moveNodeReference,
        startNodeReferenceSelection,
        exitNodeReferenceSelection,
        selectNodeReference,
    };
}

export type CanvasDirectorReferenceModel = ReturnType<typeof useCanvasDirectorReferenceActions>;
