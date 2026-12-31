import { useCallback, useEffect, useRef } from "react";
import { nanoid } from "nanoid";

import type { CanvasEditor } from "@/features/canvas/editor/canvas-editor";
import { cloneCanvasDrawing } from "@/features/canvas/lib/canvas-drawing-storage";
import { isolateCopiedNodeMetadata, nextCopiedNodeTitle } from "@/features/canvas/lib/canvas-node-copy";
import { canvasEditLeases } from "@/features/canvas/services/canvas-edit-leases";
import { runWithCanvasChangeOrigin } from "@/features/canvas/services/canvas-change-context";
import { nodeMediaTools } from "@/features/canvas/editor/media-tools";
import { nodeSupportsBottomPanel, nodeSupportsVariant } from "@/features/canvas/editor/node-registry";
import { buildAnchorCardSummary, createDefaultCharacterCardData, createDefaultProductCardData } from "@/features/canvas/lib/canvas-anchor-cards";
import { convertNoteToTextNode } from "@/features/canvas/lib/canvas-note";
import { CanvasNodeType, type CanvasGroupAccentColor, type CanvasGroupFolderStyle, type CanvasNodeData, type CanvasNodeMetadata, type Position } from "@/shared/types/canvas";
import { getGenerationCount } from "../../canvas-generation-task-sync";
import { CONFIG_REFERENCE_PATTERN } from "@/features/canvas/lib/canvas-prompt-tokens";
import { useCanvasUiStore } from "../../stores/use-canvas-ui-store";
import { applyBatchPrimary, applyNodeConfigPatch, createCanvasNode } from "../../utils/canvas-node-helpers";
import { GROUP_PADDING, changeGroupFolderStyleNodes, getCanvasHiddenNodeIds, getNodeBounds, toggleGroupCollapsedNodes } from "../../utils/canvas-group";
import { getContextResourceNodes, setNodeReferenceOrder } from "../../utils/canvas-resource-references";
import { NODE_STATUS_SUCCESS } from "../canvas-page-shared";
import type { CanvasPageState } from "./use-canvas-page-state";

type CanvasNodeActionsDeps = Pick<CanvasPageState,
    | "message"
    | "readCurrentProject"
    | "effectiveConfig"
    | "nodesRef"
    | "setNodes"
    | "setConnections"
    | "commitProjectPatch"
    | "setSelectedNodeIds"
    | "setSelectedConnectionId"
    | "setHoveredNodeId"
    | "setSelectionBox"
    | "setContextMenu"
    | "setRunningNodeId"
    | "setClearConfirmOpen"
    | "setToolbarNodeId"
    | "setDialogNodeId"
    | "setTextEditorNodeId"
    | "setInfoNodeId"
    | "setCropNodeId"
    | "setAudioTrimNodeId"
    | "setAudioStemNodeId"
    | "setAngleNodeId"
    | "setLightingNodeId"
    | "setLayerDecomposeNodeId"
    | "setTextEditNodeId"
    | "setPreviewNodeId"
    | "setOpenDirectorNodeId"
    | "setSplitNodeId"
    | "setUpscaleNodeId"
    | "setRegionEditNodeId"
    | "setAnnotationDialog"
    | "setMediaVersionNodeId"
    | "setVideoFrameNodeId"
    | "setVideoSegmentDialog"
    | "setVideoEnhanceNodeId"
    | "setVideoDepthNodeId"
    | "setCollapsingBatchIds"
    | "setOpeningBatchIds"
    | "setReferencePickerNodeId"
    | "connectionsRef"
    | "selectedNodeIdsRef"
    | "projectId"
> & {
    setAnchorCardEditorNodeId?: CanvasPageState["setAnchorCardEditorNodeId"];
};

type CanvasNodeActionExtras = {
    editor: CanvasEditor;
    cleanupCanvasFiles: (extra?: unknown, storageKeys?: ReadonlyMap<string, string>) => void;
    getCanvasCenter: () => Position;
};

function nodePromptValue(node: CanvasNodeData): string {
    return node.metadata?.composerContent ?? node.metadata?.prompt ?? node.metadata?.generationSpec?.prompt ?? "";
}

/** 节点增删改、复制/分组、批量展开及配置变更动作。 */
export function useCanvasNodeActions(page: CanvasNodeActionsDeps, extras: CanvasNodeActionExtras) {
    const { message, readCurrentProject, effectiveConfig, nodesRef, setNodes, setConnections, commitProjectPatch, setSelectedNodeIds, setSelectedConnectionId, setHoveredNodeId, setSelectionBox, setContextMenu, setRunningNodeId, setClearConfirmOpen, setToolbarNodeId, setDialogNodeId, setTextEditorNodeId, setAnchorCardEditorNodeId, setInfoNodeId, setCropNodeId, setAudioTrimNodeId, setAudioStemNodeId, setAngleNodeId, setLightingNodeId, setLayerDecomposeNodeId, setTextEditNodeId, setPreviewNodeId, setOpenDirectorNodeId, setSplitNodeId, setUpscaleNodeId, setRegionEditNodeId, setAnnotationDialog, setMediaVersionNodeId, setVideoFrameNodeId, setVideoSegmentDialog, setVideoEnhanceNodeId, setVideoDepthNodeId, setCollapsingBatchIds, setOpeningBatchIds, setReferencePickerNodeId, connectionsRef, selectedNodeIdsRef, projectId } = page;
    const { editor, cleanupCanvasFiles, getCanvasCenter } = extras;
    const batchAnimTimersRef = useRef<Map<string, number>>(new Map());

    useEffect(() => () => {
        for (const timer of batchAnimTimersRef.current.values()) window.clearTimeout(timer);
        batchAnimTimersRef.current.clear();
    }, []);

    const createNode = useCallback(
        (type: CanvasNodeType, position?: Position, textContent?: string, nodeId?: string) => {
            const targetPosition = position || getCanvasCenter();
            let initialMetadata: Partial<CanvasNodeMetadata> | undefined;
            if (type === CanvasNodeType.Text && textContent !== undefined) {
                initialMetadata = { content: textContent, status: NODE_STATUS_SUCCESS };
            } else if (type === CanvasNodeType.Config) {
                initialMetadata = {
                    model: effectiveConfig.imageModel || effectiveConfig.model,
                    size: effectiveConfig.size,
                    count: getGenerationCount(effectiveConfig.canvasImageCount || effectiveConfig.count),
                };
            } else if (type === CanvasNodeType.Character) {
                const characterCard = createDefaultCharacterCardData();
                initialMetadata = { characterCard, content: buildAnchorCardSummary(characterCard), cardSyncPolicy: "pinned" };
            } else if (type === CanvasNodeType.Product) {
                const productCard = createDefaultProductCardData();
                initialMetadata = { productCard, content: buildAnchorCardSummary(productCard), cardSyncPolicy: "pinned" };
            }
            const newNode = createCanvasNode(type, targetPosition, initialMetadata, nodeId);
            if (type === CanvasNodeType.Text && textContent !== undefined) newNode.title = textContent.slice(0, 32) || "Assistant Text";
            setNodes((prev) => [...prev, newNode]);
            setSelectedNodeIds(new Set([newNode.id]));
            setSelectedConnectionId(null);
            if (type === CanvasNodeType.Character || type === CanvasNodeType.Product) {
                setDialogNodeId(null);
                setAnchorCardEditorNodeId?.(newNode.id);
            } else if (nodeSupportsBottomPanel(type) && type !== CanvasNodeType.Text && type !== CanvasNodeType.Audio) {
                setDialogNodeId(newNode.id);
            } else {
                setDialogNodeId(null);
            }
        },
        [effectiveConfig.canvasImageCount, effectiveConfig.count, effectiveConfig.imageModel, effectiveConfig.model, effectiveConfig.size, getCanvasCenter, setAnchorCardEditorNodeId],
    );

    const clearDeletedUi = useCallback((deletedIds: ReadonlySet<string>) => {
        if (!deletedIds.size) return;
        const clearIfDeleted = (setter: (update: (current: string | null) => string | null) => void) =>
            setter((current) => (current && deletedIds.has(current) ? null : current));
        clearIfDeleted(setHoveredNodeId);
        clearIfDeleted(setToolbarNodeId);
        clearIfDeleted(setDialogNodeId);
        clearIfDeleted(setTextEditorNodeId);
        setAnchorCardEditorNodeId?.((current) => (current && deletedIds.has(current) ? null : current));
        clearIfDeleted(setInfoNodeId);
        clearIfDeleted(setCropNodeId);
        clearIfDeleted(setAudioTrimNodeId);
        clearIfDeleted(setAudioStemNodeId);
        clearIfDeleted(setAngleNodeId);
        clearIfDeleted(setLightingNodeId);
        clearIfDeleted(setLayerDecomposeNodeId);
        clearIfDeleted(setTextEditNodeId);
        clearIfDeleted(setPreviewNodeId);
        clearIfDeleted(setRunningNodeId);
        clearIfDeleted(setOpenDirectorNodeId);
        clearIfDeleted(setSplitNodeId);
        clearIfDeleted(setUpscaleNodeId);
        clearIfDeleted(setRegionEditNodeId);
        setAnnotationDialog?.((current) => (current && deletedIds.has(current.nodeId) ? null : current));
        clearIfDeleted(setMediaVersionNodeId);
        clearIfDeleted(setVideoFrameNodeId);
        setVideoSegmentDialog((current) => (current && deletedIds.has(current.nodeId) ? null : current));
        clearIfDeleted(setVideoEnhanceNodeId);
        clearIfDeleted(setVideoDepthNodeId);
        clearIfDeleted(setReferencePickerNodeId);
        setContextMenu((current) => (current?.type === "node" && deletedIds.has(current.nodeId) ? null : current));
        setSelectedConnectionId((current) => (current && !connectionsRef.current.some((connection) => connection.id === current) ? null : current));
    }, []);

    const deleteNodes = useCallback(
        (ids: ReadonlySet<string>) => {
            if (!ids.size) return null;
            const before = nodesRef.current;
            const outcome = editor.tools.runCommand("delete", ids);
            if (!outcome.ok || !outcome.deletedNodeIds?.size) {
                if (before.some((node) => ids.has(node.id) && node.metadata?.locked)) message.info("请先解锁节点");
                return null;
            }
            const deletedIds = outcome.deletedNodeIds;
            // 删除涂鸦节点时不立即物理删除本地 IDB 矢量文档，由历史栈回收（use-canvas-history）按活跃节点∪历史栈并集延迟清理，
            // 确保离线删除涂鸦节点后按 Mod+Z 可 100% 恢复可编辑矢量层。
            clearDeletedUi(deletedIds);
            cleanupCanvasFiles({ nodes: nodesRef.current });
            return deletedIds;
        },
        [cleanupCanvasFiles, clearDeletedUi, editor, message, nodesRef],
    );

    const deleteConnection = useCallback((connectionId: string) => {
        const nextConnections = connectionsRef.current.filter((connection) => connection.id !== connectionId);
        connectionsRef.current = nextConnections;
        setConnections(nextConnections);
        setSelectedConnectionId((current) => (current === connectionId ? null : current));
        setContextMenu((current) => (current?.type === "connection" && current.connectionId === connectionId ? null : current));
    }, []);

    const deselectCanvas = useCallback(() => {
        editor.tools.run("clearSelection");
        setContextMenu(null);
        setSelectionBox(null);
        setHoveredNodeId(null);
        setToolbarNodeId(null);
        setDialogNodeId(null);
    }, [editor]);

    const clearCanvas = useCallback(() => {
        const project = readCurrentProject();
        if (!project) return;
        if (project.nodes.some((node) => node.metadata?.locked)) {
            message.info("请先解锁所有节点再清空画布");
            setClearConfirmOpen(false);
            return;
        }
        if (project.nodes.length && !deleteNodes(new Set(project.nodes.map((node) => node.id)))) return;
        deselectCanvas();
        setClearConfirmOpen(false);
    }, [deleteNodes, deselectCanvas, message, readCurrentProject]);

    const duplicateNode = useCallback((nodeId: string, mode: "copy" | "variant" = "copy") => {
        const source = nodesRef.current.find((node) => node.id === nodeId);
        if (!source) return;
        // P1-27：依据 L1 注册表 supportsVariant 判定，锚点卡等不支持参数变体的节点强制走完整深拷贝副本。
        const isVariant = mode === "variant" && nodeSupportsVariant(source.type);
        const incomingConnections = isVariant
            ? connectionsRef.current.filter((edge) => edge.toNodeId === source.id)
            : [];
        const preservedUpstreamIds = new Set(incomingConnections.map((edge) => edge.fromNodeId));
        const filterNodeRefs = (text?: string) =>
            text?.replace(CONFIG_REFERENCE_PATTERN, (token, refId: string) => (preservedUpstreamIds.has(refId) ? token : ""));

        let variantMetadata: CanvasNodeMetadata | undefined;
        if (isVariant && source.metadata) {
            const metadata = source.metadata;
            const keys = [
                "generationMode", "generationSpec", "model", "channelId", "logicalModelId", "size", "imageSizeSource", "quality",
                "imageResolution", "imageParameters", "transparentBackground", "imageOutputFormat", "count",
                "cameraControl", "excludeUpstreamText", "seconds", "vquality", "mode", "videoDraft", "negativePrompt",
                "multiShot", "shotType", "generateAudio", "characterOrientation", "watermark",
                "videoPromptExtend", "videoOutputFormat", "videoCameraFixed", "videoReturnLastFrame", "fpsBand",
                "audioVoice", "audioFormat", "audioSpeed", "audioInstructions", "audioMode",
                "referenceAudioNodeId", "referenceAudioSlot", "audioVoiceBindings",
                "firstFrameNodeId", "firstFrameSlotId", "lastFrameNodeId", "lastFrameSlotId", "videoReferenceMode", "videoEditOperation",
            ] as const satisfies readonly (keyof CanvasNodeMetadata)[];
            const composerContent = filterNodeRefs(metadata.composerContent);
            const prompt = filterNodeRefs(metadata.prompt);
            // 使用 structuredClone 深拷贝全部嵌套配置字段，杜绝原节点与变体共享对象引用。
            const picked = structuredClone(
                Object.fromEntries(keys.filter((key) => metadata[key] !== undefined).map((key) => [key, metadata[key]])),
            ) as CanvasNodeMetadata;
            const generationSpec = picked.generationSpec && typeof picked.generationSpec === "object" && !Array.isArray(picked.generationSpec)
                ? { ...picked.generationSpec, prompt: composerContent || prompt || "" }
                : undefined;
            variantMetadata = {
                ...picked,
                ...(generationSpec ? { generationSpec } : {}),
                composerContent,
                ...(prompt !== undefined ? { prompt } : {}),
                panoramaSourcePrompt: filterNodeRefs(metadata.panoramaSourcePrompt),
                status: "idle",
            };
        }

        const gap = 36;
        const id = `${source.type}-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
        const position = { x: source.position.x + source.width + gap, y: source.position.y };
        const draft: CanvasNodeData = { ...source, id, position };
        const idMap = new Map([[source.id, id]]);
        const isolatedMetadata = !isVariant && source.metadata
            ? structuredClone(isolateCopiedNodeMetadata(source, idMap))
            : undefined;
        if (isolatedMetadata && (source.type === CanvasNodeType.Character || source.type === CanvasNodeType.Product)) {
            isolatedMetadata.status = "idle";
        }
        // 含本地矢量涂鸦标识的副本分配独立 drawingId 并克隆本地记录，避免两个节点共享同一涂鸦键。
        if (isolatedMetadata?.drawingId) {
            const sourceDrawingId = isolatedMetadata.drawingId;
            const clonedDrawingId = nanoid();
            isolatedMetadata.drawingId = clonedDrawingId;
            isolatedMetadata.drawingRevision = 1;
            void cloneCanvasDrawing(projectId, sourceDrawingId, clonedDrawingId).catch(() => undefined);
        }
        const next: CanvasNodeData = {
            ...draft,
            title: isVariant ? `${source.title} · 变体` : nextCopiedNodeTitle(source.title, nodesRef.current.map((node) => node.title)),
            metadata: isVariant ? variantMetadata : isolatedMetadata,
        };

        setNodes((prev) => {
            const hiddenIds = getCanvasHiddenNodeIds(prev);
            const { x: startX, y } = next.position;
            let x = startX;
            for (;;) {
                const occupied = prev.find((node) =>
                    node.position.y < y + next.height && y < node.position.y + node.height &&
                    node.position.x < x + next.width + gap && x < node.position.x + node.width + gap &&
                    !hiddenIds.has(node.id),
                );
                if (!occupied) return [...prev, { ...next, position: { x, y } }];
                x = occupied.position.x + occupied.width + gap;
            }
        });
        if (incomingConnections.length > 0) {
            setConnections((prev) => [
                ...prev,
                ...incomingConnections.map((edge) => ({
                    id: nanoid(),
                    fromNodeId: edge.fromNodeId,
                    toNodeId: id,
                })),
            ]);
        }
        setSelectedNodeIds(new Set([id]));
        setSelectedConnectionId(null);
        setDialogNodeId(nodeSupportsBottomPanel(next.type) ? id : null);
    }, [projectId]);

    const createGroupFromSelection = useCallback((nodeIds?: string[]) => {
        const selectedIds = new Set(nodeIds || Array.from(selectedNodeIdsRef.current));
        const selectedNodes = nodesRef.current.filter((node) => selectedIds.has(node.id));
        if (selectedNodes.length < 2 || selectedNodes.some((node) => node.metadata?.locked || node.type === CanvasNodeType.Group || node.metadata?.groupId)) return null;

        const bounds = getNodeBounds(selectedNodes);
        const width = bounds.right - bounds.left + GROUP_PADDING * 2;
        const height = bounds.bottom - bounds.top + GROUP_PADDING * 2;
        const group = createCanvasNode(CanvasNodeType.Group, {
            x: bounds.left - GROUP_PADDING + width / 2,
            y: bounds.top - GROUP_PADDING + height / 2,
        });
        group.width = width;
        group.height = height;
        group.position = { x: bounds.left - GROUP_PADDING, y: bounds.top - GROUP_PADDING };

        const nextNodes = [
            ...nodesRef.current.map((node) => (selectedIds.has(node.id) ? { ...node, metadata: { ...node.metadata, groupId: group.id } } : node)),
            group,
        ];
        nodesRef.current = nextNodes;
        selectedNodeIdsRef.current = new Set([group.id]);
        setNodes(nextNodes);
        setSelectedNodeIds(new Set([group.id]));
        setSelectedConnectionId(null);
        setDialogNodeId(null);
        return group.id;
    }, []);

    const handleNodeContentChange = useCallback((nodeId: string, content: string) => {
        const current = nodesRef.current.find((node) => node.id === nodeId);
        if (!current || current.metadata?.locked || current.metadata?.content === content && current.metadata?.richText === undefined) return;
        canvasEditLeases.input(projectId, nodeId);
        runWithCanvasChangeOrigin({ kind: "author-input", nodeId, field: "content" }, () => {
            setNodes((prev) => prev.map((node) => (node.id === nodeId ? { ...node, metadata: { ...node.metadata, content, richText: undefined } } : node)));
        });
    }, [nodesRef, projectId, setNodes]);

    const openTextEditor = useCallback((node: CanvasNodeData) => {
        if (node.type !== CanvasNodeType.Text) return;
        setSelectedNodeIds(new Set([node.id]));
        setSelectedConnectionId(null);
        setContextMenu(null);
        setDialogNodeId(null);
        setToolbarNodeId(null);
        setTextEditorNodeId(node.id);
    }, [setContextMenu, setDialogNodeId, setSelectedConnectionId, setSelectedNodeIds, setTextEditorNodeId, setToolbarNodeId]);

    const updateTextNode = useCallback((nodeId: string, title: string, content: string, richText: Record<string, unknown>) => {
        const current = nodesRef.current.find((node) => node.id === nodeId);
        if (!current || current.metadata?.locked) return;
        const titleChanged = current.title !== title;
        const contentChanged = current.metadata?.content !== content || JSON.stringify(current.metadata?.richText) !== JSON.stringify(richText);
        if (!titleChanged && !contentChanged) return;
        canvasEditLeases.input(projectId, nodeId);
        runWithCanvasChangeOrigin({ kind: "author-input", nodeId, field: titleChanged ? "title" : "content" }, () => {
            setNodes((prev) => {
                const next = prev.map((node) => (node.id === nodeId ? { ...node, title, metadata: { ...node.metadata, ...(title !== node.title ? { manualTitle: true } : {}), content, richText } } : node));
                nodesRef.current = next;
                return next;
            });
        });
    }, [nodesRef, projectId, setNodes]);

    const updateTextNodeFormat = useCallback((nodeId: string, textFormat: "plain" | "markdown") => {
        const current = nodesRef.current.find((node) => node.id === nodeId);
        if (!current || current.metadata?.locked || current.metadata?.textFormat === textFormat) return;
        setNodes((prev) => prev.map((node) => (node.id === nodeId && !node.metadata?.locked ? { ...node, type: CanvasNodeType.Text, metadata: { ...node.metadata, textFormat } } : node)));
    }, [nodesRef, setNodes]);

    const handleNodeTitleChange = useCallback((nodeId: string, title: string) => {
        const current = nodesRef.current.find((node) => node.id === nodeId);
        if (!current || current.metadata?.locked || current.title === title) return;
        canvasEditLeases.input(projectId, nodeId);
        runWithCanvasChangeOrigin({ kind: "author-input", nodeId, field: "title" }, () => {
            setNodes((prev) => prev.map((node) => (node.id === nodeId ? { ...node, title, metadata: { ...node.metadata, manualTitle: true } } : node)));
        });
    }, [nodesRef, projectId, setNodes]);

    const toggleBatchExpanded = useCallback((nodeId: string) => {
        const isExpanded = Boolean(nodesRef.current.find((node) => node.id === nodeId)?.metadata?.imageBatchExpanded);
        const existingTimer = batchAnimTimersRef.current.get(nodeId);
        if (existingTimer !== undefined) {
            window.clearTimeout(existingTimer);
            batchAnimTimersRef.current.delete(nodeId);
        }
        if (isExpanded) {
            setOpeningBatchIds((prev) => {
                if (!prev.has(nodeId)) return prev;
                const next = new Set(prev);
                next.delete(nodeId);
                return next;
            });
            setCollapsingBatchIds((prev) => new Set(prev).add(nodeId));
            const timer = window.setTimeout(() => {
                batchAnimTimersRef.current.delete(nodeId);
                setCollapsingBatchIds((prev) => {
                    const next = new Set(prev);
                    next.delete(nodeId);
                    return next;
                });
            }, 320);
            batchAnimTimersRef.current.set(nodeId, timer);
        } else {
            setCollapsingBatchIds((prev) => {
                if (!prev.has(nodeId)) return prev;
                const next = new Set(prev);
                next.delete(nodeId);
                return next;
            });
            setOpeningBatchIds((prev) => new Set(prev).add(nodeId));
            const timer = window.setTimeout(() => {
                batchAnimTimersRef.current.delete(nodeId);
                setOpeningBatchIds((prev) => {
                    const next = new Set(prev);
                    next.delete(nodeId);
                    return next;
                });
            }, 260);
            batchAnimTimersRef.current.set(nodeId, timer);
        }
        setNodes((prev) =>
            prev.map((node) => {
                if (node.id !== nodeId) return node;
                return { ...node, metadata: { ...node.metadata, imageBatchExpanded: !node.metadata?.imageBatchExpanded } };
            }),
        );
    }, []);

    const setBatchPrimary = useCallback((child: CanvasNodeData) => {
        const rootId = child.metadata?.batchRootId;
        if (!rootId || !nodeMediaTools(child).hasSource) return;
        setNodes((prev) => prev.map((node) => node.id === rootId && !node.metadata?.locked ? applyBatchPrimary(node, child) : node));
    }, []);

    const handleNodePromptChange = useCallback((nodeId: string, prompt: string) => {
        const current = nodesRef.current.find((node) => node.id === nodeId);
        if (!current || current.metadata?.locked) return;
        const existingPrompt = nodePromptValue(current);
        if (existingPrompt === prompt) return;
        canvasEditLeases.input(projectId, nodeId);
        runWithCanvasChangeOrigin({ kind: "author-input", nodeId, field: "prompt" }, () => {
            setNodes((prev) => prev.map((node) => {
                if (node.id !== nodeId) return node;
                const patch = node.type === CanvasNodeType.Panorama ? { composerContent: prompt, panoramaSourcePrompt: prompt } : { composerContent: prompt };
                return applyNodeConfigPatch(node, patch);
            }));
        });
    }, [nodesRef, projectId, setNodes]);

    const handleConfigNodeChange = useCallback((nodeId: string, patch: Partial<CanvasNodeData["metadata"]>) => {
        const project = readCurrentProject();
        const node = project?.nodes.find((item) => item.id === nodeId);
        if (!project || !node || node.metadata?.locked || !patch) return;
        const type = node.type;
        const nodes = project.nodes.map((item) => item.id === nodeId ? applyNodeConfigPatch(item, patch) : item);
        let connections = project.connections;
        if ((type === CanvasNodeType.Video || (type === CanvasNodeType.Config && node.metadata?.generationMode === "video"))
            && ("firstFrameNodeId" in patch || "lastFrameNodeId" in patch)) {
            const metadata = { ...node.metadata, ...patch };
            const ids = getContextResourceNodes(nodeId, nodes, connections).map((item) => item.id);
            const pinned = new Set([metadata.firstFrameNodeId, metadata.lastFrameNodeId].filter((id): id is string => Boolean(id && ids.includes(id))));
            if (pinned.size) connections = setNodeReferenceOrder(connections, nodeId, [...pinned, ...ids.filter((id) => !pinned.has(id))]);
        }
        const promptAuthorEdit = Object.keys(patch).length > 0
            && Object.entries(patch).every(([key, value]) => value !== undefined && (key === "composerContent" || key === "prompt"));
        if (promptAuthorEdit) canvasEditLeases.input(projectId, nodeId);
        // 首尾帧配置和引用顺序必须一起撤销，避免只回退一半；作者提示词编辑按节点/字段分组进入历史。
        const committed = commitProjectPatch(
            { nodes, ...(connections !== project.connections ? { connections } : {}) },
            { origin: promptAuthorEdit ? { kind: "author-input", nodeId, field: "prompt" } : { kind: "local-structure", label: "node-config" } },
        );
        if (!committed) return;
        connectionsRef.current = committed.change.after.connections;
        if (type === CanvasNodeType.Image || type === CanvasNodeType.Video) {
            const settings = Object.fromEntries(Object.entries(patch || {}).filter(([key, value]) =>
                value !== undefined && (key === "size" || key === (type === CanvasNodeType.Image ? "quality" : "vquality"))));
            if (Object.keys(settings).length) useCanvasUiStore.setState((state) => ({
                generationDefaults: { ...state.generationDefaults, [type]: { ...state.generationDefaults[type], ...settings } },
            }));
        }
    }, []);

    const toggleGroupCollapsed = useCallback((groupId: string) => {
        const currentNodes = nodesRef.current;
        const target = currentNodes.find((node) => node.id === groupId && node.type === CanvasNodeType.Group);
        if (!target || target.metadata?.locked) return;
        const collapsing = !target.metadata?.collapsed;
        const nextNodes = toggleGroupCollapsedNodes(currentNodes, groupId);
        runWithCanvasChangeOrigin({ kind: "local-structure", entry: "other" }, () => {
            setNodes((prev) => toggleGroupCollapsedNodes(prev, groupId));
        });
        if (!collapsing) return;
        // 折叠分组时同步将所有被隐藏的子节点从选区及悬停/面板状态中清理，避免隐藏节点残留在选区中。
        const hiddenIds = getCanvasHiddenNodeIds(nextNodes);
        if (!hiddenIds.size) return;
        const currentSelected = selectedNodeIdsRef.current;
        let selectionChanged = false;
        const nextSelected = new Set<string>();
        for (const id of currentSelected) {
            if (hiddenIds.has(id)) selectionChanged = true;
            else nextSelected.add(id);
        }
        if (selectionChanged) {
            selectedNodeIdsRef.current = nextSelected;
            setSelectedNodeIds(nextSelected);
        }
        setHoveredNodeId((current) => (current && hiddenIds.has(current) ? null : current));
        setToolbarNodeId((current) => (current && hiddenIds.has(current) ? null : current));
        setDialogNodeId((current) => (current && hiddenIds.has(current) ? null : current));
        setSelectedConnectionId((current) => {
            if (!current) return current;
            const selectedConn = connectionsRef.current.find((connection) => connection.id === current);
            if (!selectedConn) return current;
            return hiddenIds.has(selectedConn.fromNodeId) || hiddenIds.has(selectedConn.toNodeId) ? null : current;
        });
    }, [connectionsRef, nodesRef, selectedNodeIdsRef, setDialogNodeId, setHoveredNodeId, setNodes, setSelectedConnectionId, setSelectedNodeIds, setToolbarNodeId]);

    const changeGroupAccentColor = useCallback((groupId: string, accentColor: CanvasGroupAccentColor) => {
        const target = nodesRef.current.find((node) => node.id === groupId && node.type === CanvasNodeType.Group);
        if (!target || target.metadata?.locked || target.metadata?.accentColor === accentColor) return;
        runWithCanvasChangeOrigin({ kind: "local-structure", entry: "other" }, () => {
            setNodes((prev) => prev.map((node) => (node.id === groupId ? { ...node, metadata: { ...node.metadata, accentColor } } : node)));
        });
    }, [nodesRef, setNodes]);

    const changeGroupFolderStyle = useCallback((groupId: string, folderStyle: CanvasGroupFolderStyle) => {
        const target = nodesRef.current.find((node) => node.id === groupId && node.type === CanvasNodeType.Group);
        if (!target || target.metadata?.locked || target.metadata?.groupFolderStyle === folderStyle) return;
        runWithCanvasChangeOrigin({ kind: "local-structure", entry: "other" }, () => {
            setNodes((prev) => changeGroupFolderStyleNodes(prev, groupId, folderStyle));
        });
    }, [nodesRef, setNodes]);

    const convertNoteToText = useCallback((noteId: string) => {
        const target = nodesRef.current.find((node) => node.id === noteId && node.type === CanvasNodeType.Note);
        if (!target || target.metadata?.locked) return;
        runWithCanvasChangeOrigin({ kind: "local-structure", entry: "other" }, () => {
            setNodes((prev) => prev.map((node) => (node.id === noteId ? convertNoteToTextNode(node) : node)));
        });
        message.success("已转为文本节点，可直接连线参与生成");
    }, [message, nodesRef, setNodes]);

    return {
        createNode,
        deleteNodes,
        deleteConnection,
        deselectCanvas,
        clearCanvas,
        duplicateNode,
        createGroupFromSelection,
        toggleGroupCollapsed,
        changeGroupAccentColor,
        changeGroupFolderStyle,
        convertNoteToText,
        toggleBatchExpanded,
        setBatchPrimary,
        handleNodeContentChange,
        handleNodeTitleChange,
        handleNodePromptChange,
        handleConfigNodeChange,
        openTextEditor,
        updateTextNode,
        updateTextNodeFormat,
    };
}

export type CanvasNodeActionsModel = ReturnType<typeof useCanvasNodeActions>;
