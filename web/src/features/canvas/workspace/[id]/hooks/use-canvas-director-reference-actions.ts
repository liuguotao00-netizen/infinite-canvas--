import { useCallback } from "react";
import { nanoid } from "nanoid";

import { uploadImage } from "@/shared/media/image-storage";
import { uploadMediaFile } from "@/shared/media/file-storage";
import { CanvasNodeType, type CanvasDirectorCapture, type CanvasDirectorPanorama, type CanvasDirectorVideo, type CanvasNodeData } from "@/shared/types/canvas";
import { audioMetadata, buildImportedVideoNode, getNextDirectorOutputY, imageMetadata, isAudioFile } from "../../utils/canvas-node-helpers";
import { NODE_DEFAULT_SIZE } from "@/features/canvas/editor/node-registry";
import { fitNodeSize } from "../../utils/canvas-node-size";
import { getContextResourceNodes, isCanvasReferenceNode, setNodeReferenceOrder } from "../../utils/canvas-resource-references";
import { connectionPolicy } from "../../../connection/policy";
import { VIDEO_NODE_MAX_HEIGHT, VIDEO_NODE_MAX_WIDTH } from "../canvas-page-shared";
import type { CanvasPageState } from "./use-canvas-page-state";
import type { useCanvasRenderData } from "./use-canvas-render-data";

type CanvasDirectorReferenceDeps = Pick<CanvasPageState,
    | "message"
    | "effectiveConfig"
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
> & Partial<Pick<CanvasPageState, "assetInsertPositionRef" | "assetLinkTargetNodeIdRef" | "setAssetPickerOpen">>;
type CanvasRenderData = ReturnType<typeof useCanvasRenderData>;
type CanvasDirectorReferenceExtras = Pick<CanvasRenderData, "mediaReferencePanel" | "referenceConnectedNodeIds">;

/** 导演节点输出/连边与节点引用菜单（含引用选择模式）动作。 */
export function useCanvasDirectorReferenceActions(page: CanvasDirectorReferenceDeps, renderData: CanvasDirectorReferenceExtras) {
    const { message, effectiveConfig, nodesRef, setNodes, setConnections, commitProjectPatch, setSelectedNodeIds, setSelectedConnectionId, setContextMenu, setToolbarNodeId, dialogNodeId, setDialogNodeId, openDirectorNodeId, referencePickerNodeId, setReferencePickerNodeId, assetInsertPositionRef, assetLinkTargetNodeIdRef, setAssetPickerOpen, connectionsRef, projectId } = page;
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

    const replaceNodeReferenceWithNode = useCallback(
        (targetNodeId: string, oldSourceId: string, newSourceId: string) => {
            if (!targetNodeId || !oldSourceId || !newSourceId || oldSourceId === newSourceId || newSourceId === targetNodeId) return;
            const currentNodes = nodesRef.current;
            const currentConnections = connectionsRef.current;
            const targetConnection = currentConnections.find(
                (item) => item.fromNodeId === oldSourceId && item.toNodeId === targetNodeId,
            );
            if (!targetConnection) return;
            const sourceNode = currentNodes.find((node) => node.id === newSourceId);
            if (!sourceNode || !isCanvasReferenceNode(sourceNode)) {
                message.warning("该节点无法作为参考内容");
                return;
            }
            if (currentConnections.some((item) => item.fromNodeId === newSourceId && item.toNodeId === targetNodeId)) {
                message.warning("该节点已在当前参考列表中");
                return;
            }
            const withoutOld = currentConnections.filter((item) => item.id !== targetConnection.id);
            const validation = connectionPolicy(
                { nodes: currentNodes, connections: withoutOld },
                { nodeId: newSourceId, handleType: "source" },
                targetNodeId,
                effectiveConfig,
            );
            if (typeof validation === "string") {
                message.warning(validation);
                return;
            }
            setConnections((prev) =>
                prev.map((item) =>
                    item.id === targetConnection.id
                        ? { ...item, fromNodeId: newSourceId }
                        : item,
                ),
            );
            message.success("已替换参考内容");
        },
        [connectionsRef, effectiveConfig, message, nodesRef, setConnections],
    );

    const replaceNodeReferenceWithFile = useCallback(
        async (targetNodeId: string, oldSourceId: string, file: File) => {
            if (!targetNodeId || !oldSourceId) return;
            const targetNode = nodesRef.current.find((node) => node.id === targetNodeId);
            if (!targetNode) return;
            const targetConnection = connectionsRef.current.find(
                (item) => item.fromNodeId === oldSourceId && item.toNodeId === targetNodeId,
            );
            if (!targetConnection) return;

            const hide = message.loading("正在上传并替换参考图片...", 0);
            try {
                const uploaded = await uploadImage(file);
                const size = fitNodeSize(uploaded.width, uploaded.height);
                const oldSource = nodesRef.current.find((node) => node.id === oldSourceId);
                const position = oldSource
                    ? { x: oldSource.position.x + 36, y: oldSource.position.y + 36 }
                    : { x: targetNode.position.x - size.width - 96, y: targetNode.position.y };
                const newNode: CanvasNodeData = {
                    id: nanoid(),
                    type: CanvasNodeType.Image,
                    title: file.name || "参考图片",
                    position,
                    width: size.width,
                    height: size.height,
                    metadata: { ...imageMetadata(uploaded), originalFileName: file.name },
                };
                commitProjectPatch({
                    nodes: [...nodesRef.current, newNode],
                    connections: connectionsRef.current.map((item) =>
                        item.id === targetConnection.id
                            ? { ...item, fromNodeId: newNode.id }
                            : item,
                    ),
                });
                message.success("已上传并替换参考图片");
            } catch (error) {
                console.error("Replace reference with file failed:", error);
                message.error("上传并替换参考图片失败");
            } finally {
                hide();
            }
        },
        [commitProjectPatch, connectionsRef, message, nodesRef],
    );

    /** 上传本地文件并在目标节点左侧新建媒体节点、自动连入目标节点作为上游参考。 */
    const addNodeReferenceWithFiles = useCallback(
        async (targetNodeId: string, files: File[]) => {
            if (!targetNodeId || !files.length) return;
            const targetNode = nodesRef.current.find((node) => node.id === targetNodeId);
            if (!targetNode) return;

            const hide = message.loading(files.length > 1 ? `正在上传 ${files.length} 个参考文件...` : "正在上传参考文件...", 0);
            try {
                const existingInboundCount = connectionsRef.current.filter((item) => item.toNodeId === targetNodeId).length;
                const addedNodes: CanvasNodeData[] = [];
                const addedConnections: Array<{ id: string; fromNodeId: string; toNodeId: string }> = [];
                let cursorY = targetNode.position.y + existingInboundCount * 220;

                for (const file of files) {
                    const mime = (file.type || "").toLowerCase();
                    const isVideo = mime.startsWith("video/") || /\.(mp4|mov|webm|m4v|mkv)$/i.test(file.name);
                    const isAudio = isAudioFile(file);
                    let newNode: CanvasNodeData;

                    if (isVideo) {
                        const uploaded = await uploadMediaFile(file, "video");
                        const built = buildImportedVideoNode(uploaded, file.name || "参考视频", {
                            x: targetNode.position.x - 260,
                            y: cursorY + 120,
                        });
                        newNode = {
                            ...built,
                            position: { x: targetNode.position.x - built.width - 96, y: cursorY },
                        };
                    } else if (isAudio) {
                        const uploaded = await uploadMediaFile(file, "audio");
                        const size = NODE_DEFAULT_SIZE[CanvasNodeType.Audio];
                        newNode = {
                            id: nanoid(),
                            type: CanvasNodeType.Audio,
                            title: file.name || "参考音频",
                            position: { x: targetNode.position.x - size.width - 96, y: cursorY },
                            width: size.width,
                            height: size.height,
                            metadata: { ...audioMetadata(uploaded), originalFileName: file.name },
                        };
                    } else {
                        const uploaded = await uploadImage(file);
                        const size = fitNodeSize(uploaded.width, uploaded.height);
                        newNode = {
                            id: nanoid(),
                            type: CanvasNodeType.Image,
                            title: file.name || "参考图片",
                            position: { x: targetNode.position.x - size.width - 96, y: cursorY },
                            width: size.width,
                            height: size.height,
                            metadata: { ...imageMetadata(uploaded), originalFileName: file.name },
                        };
                    }

                    const simulatedNodes = [...nodesRef.current, ...addedNodes, newNode];
                    const simulatedConnections = [...connectionsRef.current, ...addedConnections];
                    const validation = connectionPolicy(
                        { nodes: simulatedNodes, connections: simulatedConnections },
                        { nodeId: newNode.id, handleType: "source" },
                        targetNodeId,
                        effectiveConfig,
                    );
                    if (typeof validation === "string") {
                        message.warning(validation);
                        continue;
                    }
                    addedNodes.push(newNode);
                    addedConnections.push({ id: nanoid(), fromNodeId: newNode.id, toNodeId: targetNodeId });
                    cursorY += newNode.height + 32;
                }

                if (addedNodes.length > 0) {
                    commitProjectPatch({
                        nodes: [...nodesRef.current, ...addedNodes],
                        connections: [...connectionsRef.current, ...addedConnections],
                    });
                    setSelectedNodeIds(new Set([targetNodeId]));
                    setDialogNodeId(targetNodeId);
                    message.success(addedNodes.length > 1 ? `已添加 ${addedNodes.length} 个参考节点` : "已添加参考节点");
                }
            } catch (error) {
                console.error("Add reference with files failed:", error);
                message.error("上传参考文件失败");
            } finally {
                hide();
            }
        },
        [commitProjectPatch, connectionsRef, effectiveConfig, message, nodesRef, setDialogNodeId, setSelectedNodeIds],
    );

    /** 打开素材库弹窗并在用户选择后将素材节点自动摆放到目标节点左侧并连入。 */
    const openReferenceAssetPicker = useCallback(
        (targetNodeId: string) => {
            if (!assetInsertPositionRef || !assetLinkTargetNodeIdRef || !setAssetPickerOpen) return;
            const targetNode = nodesRef.current.find((node) => node.id === targetNodeId);
            if (!targetNode) return;
            const inboundCount = connectionsRef.current.filter((item) => item.toNodeId === targetNodeId).length;
            assetInsertPositionRef.current = {
                x: targetNode.position.x - 240,
                y: targetNode.position.y + targetNode.height / 2 + inboundCount * 200,
            };
            assetLinkTargetNodeIdRef.current = targetNodeId;
            setAssetPickerOpen(true);
        },
        [assetInsertPositionRef, assetLinkTargetNodeIdRef, connectionsRef, nodesRef, setAssetPickerOpen],
    );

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

    return {
        handleDirectorProjectChange,
        handleDirectorPanoramaRemoved,
        handleDirectorCapturesSent,
        handleDirectorVideoSent,
        disconnectNodeReference,
        moveNodeReference,
        replaceNodeReferenceWithNode,
        replaceNodeReferenceWithFile,
        addNodeReferenceWithFiles,
        openReferenceAssetPicker,
        startNodeReferenceSelection,
        exitNodeReferenceSelection,
        selectNodeReference,
    };
}

export type CanvasDirectorReferenceModel = ReturnType<typeof useCanvasDirectorReferenceActions>;
