import { useEffect, useMemo, useState } from "react";
import { CANVAS_GLASS_BACKDROP_CLASS, canvasGlassSurface } from "@/shared/lib/canvas-theme";
import { cancelGenerationTask } from "@/shared/api/generation-task/generation-task";
import { resourceFileUrl, resourceIdFromStorageKey } from "@/shared/api/resources";
import { readCanvasVideoTime } from "@/features/canvas/lib/canvas-video-playback-memory";
import { resolveUpstreamCompareNode } from "@/features/canvas/lib/canvas-compare-source";
import { nodeMediaTools } from "@/features/canvas/editor/media-tools";
import { CanvasNodeType } from "@/shared/types/canvas";
import { Download, FastForward, Images, Layers, Music2, Scissors, Sparkles } from "lucide-react";
import { videoNodeToolReasons } from "../../../media/domain/video-tools";
import { imageNodeToolReasons } from "../../../media/domain/image-tools";
import { imageLayerDecompositionAvailability } from "../../../media/domain/image-layer-plan";
import { CanvasCollaborationLayer } from "../../components/canvas-collaboration-layer";
import { CanvasFocusModeBar } from "../../components/canvas-focus-mode-bar";
import { CanvasActiveTaskPanel } from "../../components/canvas-active-task-panel";
import { CanvasAudioStemTask } from "../../components/canvas-audio-stem-task";
import { CanvasImageLayerTaskPanel } from "../../components/canvas-image-layer-task";
import { CanvasVideoTaskPanel } from "../../components/canvas-video-task";
import { CanvasFreeformEmptyState } from "../../components/canvas-freeform-empty-state";
import { CanvasEmptyViewportNotice } from "../../components/canvas-empty-viewport-notice";
import {
    CANVAS_EMPTY_VIEWPORT_NOTICE_DELAY_MS,
    isCanvasViewportEmpty,
    nearestCanvasNodeToViewport,
    nextCanvasEmptyViewportNoticeState,
    type CanvasEmptyViewportNoticeState,
} from "@/features/canvas/lib/canvas-empty-viewport";
import { CanvasDirector } from "../../components/canvas-director";
import { CanvasEmotionWorkspace } from "../../components/canvas-emotion-workspace";
import { CanvasFloatingToolOverlay } from "../../components/canvas-floating-tool-overlay";
import { CanvasNodeAnglePanel } from "../../components/canvas-node-angle-dialog";
import { CanvasNodeLightingPanel } from "../../components/canvas-node-lighting-dialog";
import { CanvasNodeHoverToolbar } from "../../components/canvas-node-hover-toolbar";
import { CanvasToolbar } from "../../components/canvas-toolbar";
import { CanvasZoomControls } from "../../components/canvas-zoom-controls";
import { CanvasMinimap } from "../../components/canvas-minimap";
import { CanvasNodeContextMenu } from "../../components/canvas-context-menu";
import { CanvasStackFocusOverlay } from "../../components/canvas-stack-focus-overlay";
import { expandNodesWithStackMembers } from "@/features/canvas/lib/canvas-stack";
import type { CanvasPageModel } from "../canvas-page-model";
import { useCanvasOverlayLayer } from "../../components/canvas-overlay-layer";
import { CanvasSelectionToolbar } from "./canvas-selection-toolbar";
import { CanvasDependencyImpact } from "./canvas-dependency-impact";
import { deriveCanvasContextMenuState } from "./canvas-context-menu-props";
import { useMediaDialogNode } from "../hooks/use-media-dialog-node";

/** CanvasPageOverlays：页面视图拆分组件，依赖通过 CanvasPageModel 显式注入。 */
export function CanvasPageOverlays({ view }: { view: CanvasPageModel }) {
    const pageOverlayLayer = useCanvasOverlayLayer("page-overlay");
    const topRightStatusLayer = useCanvasOverlayLayer("top-right-status");
    const { state, tasks, history, projectRestore, renderData, viewport: viewportDomain, nodeActions, stackActions, nodeLayout, directorReference, imports, audioTrim, audioStem, mediaActions, video, imageEdit, imageTextEdit, imageLayerDecomposition, imageRegionEdit, interactions, extraTools, videoMerge, anchorCards } = view;
    const { containerRef, imageInputRef, assetInsertPositionRef, effectiveConfig, colorTheme, theme, nodes, nodesRef, viewport, canvasTool, setCanvasTool, size, miniMapOpen, setMiniMapOpen, selectedNodeIds, selectionBox, contextMenu, setContextMenu, backgroundMode, setBackgroundMode, connectionStyle, setConnectionStyle, showImageInfo, setShowImageInfo, hideNodeConnections, setHideNodeConnections, setShortcutsOpen, setClearConfirmOpen, setAssetPickerOpen, setAssetPickerTab, setAgentPanel, setAssistantMounted, setAgentReferenceNodeClick, pendingPanoramaImport, projectLoaded, isDraftProject, nodeImageSettingsOpen, setDialogNodeId, setToolbarNodeId, setOpenDirectorNodeId, setInfoNodeId, setCropNodeId, setOutpaintNodeId, setAudioTrimNodeId, setSplitNodeId, setUpscaleNodeId, setAngleNodeId, setLightingNodeId, setPanoramaConfigNodeId, setEmotionNodeId, setAnnotationDialog, setVideoFrameNodeId, setVideoSegmentDialog, setVideoEnhanceNodeId, setVideoDepthNodeId, setMediaVersionNodeId, setPreviewNodeId, historyState, isNodeDragging, referencePickerNodeId, rotateImageNode, viewportRef, projectId, nodeCreatePosition } = state;
    const { executeRetry, executeImageEmotion, executeImageAngle, executeImageLighting } = tasks;
    const { undoCanvas, redoCanvas } = history;
    const { canvasStorageScope } = projectRestore;
    const { activeTasksQuery, minimapNodes, toolbarNode, contextMenuNode, openDirectorNode, emotionNode, directorPanoramasByNodeId, hiddenRenderNodeIds } = renderData;
    const angleNode = useMediaDialogNode(renderData.angleNode, state.message, view.media);
    const lightingNode = useMediaDialogNode(renderData.lightingNode, state.message, view.media);
    const resolveImagePanelSource = (node: typeof angleNode) => {
        if (!node) return "";
        const content = node.metadata?.content?.trim();
        if (content) return content;
        const resourceId = resourceIdFromStorageKey(node.metadata?.storageKey);
        if (resourceId) return resourceFileUrl(resourceId, undefined, { proxy: true });
        return node.metadata?.previewContent?.trim() || "";
    };
    const angleSourceUrl = resolveImagePanelSource(angleNode);
    const lightingSourceUrl = resolveImagePanelSource(lightingNode);
    const emotionSourceUrl = resolveImagePanelSource(emotionNode);

    useEffect(() => {
        if (angleNode && !angleSourceUrl) {
            state.message.warning("当前图片暂无可用数据源，无法打开多角度面板");
            setAngleNodeId(null);
        }
    }, [angleNode, angleSourceUrl, setAngleNodeId, state.message]);

    useEffect(() => {
        if (lightingNode && !lightingSourceUrl) {
            state.message.warning("当前图片暂无可用数据源，无法打开 AI 打光面板");
            setLightingNodeId(null);
        }
    }, [lightingNode, lightingSourceUrl, setLightingNodeId, state.message]);

    useEffect(() => {
        if (emotionNode && !emotionSourceUrl) {
            state.message.warning("当前图片暂无可用数据源，无法打开表情微调面板");
            setEmotionNodeId(null);
        }
    }, [emotionNode, emotionSourceUrl, setEmotionNodeId, state.message]);
    const { getCanvasCenter, fitCanvasContent, setZoomScale } = viewportDomain;
    const { createNode, deleteNodes, deleteConnection, duplicateNode, openTextEditor, createGroupFromSelection, convertNoteToText } = nodeActions;
    const { autoArrangeCanvasNodes, alignSelectedNodes, spreadSelectedNodes, arrangeSelectedNodes, toggleNodeFreeResize } = nodeLayout;
    const { handleDirectorProjectChange, handleDirectorPanoramaRemoved, handleDirectorCapturesSent, handleDirectorVideoSent, exitNodeReferenceSelection } = directorReference;
    const { finishPanoramaImport, handleUploadRequest, handleImageInputChange } = imports;
    const { extractAudio } = audioTrim;
    const { downloadNodeImage, saveNodeAsset, createImageReversePromptNodes } = mediaActions;
    const { generateImageFromTextNode, generateAudioFromTextNode } = imageEdit;
    const { keepNodeToolbar, hideNodeToolbar, copyNodesToClipboard, pasteFromClipboardAt } = interactions;
    const showEmptyCanvasHint = nodes.length === 0 && !referencePickerNodeId && !nodeCreatePosition;
    const renderableNodes = useMemo(
        () => (hiddenRenderNodeIds.size === 0 ? nodes : nodes.filter((node) => !hiddenRenderNodeIds.has(node.id))),
        [hiddenRenderNodeIds, nodes],
    );
    const viewportEmpty =
        !referencePickerNodeId &&
        !isNodeDragging &&
        isCanvasViewportEmpty(renderableNodes, viewport, size);
    const [emptyViewportNoticeState, setEmptyViewportNoticeState] = useState<CanvasEmptyViewportNoticeState>("hidden");

    useEffect(() => {
        setEmptyViewportNoticeState((prev) => nextCanvasEmptyViewportNoticeState(prev, viewportEmpty, false));
        if (!viewportEmpty) return;
        const timer = window.setTimeout(() => {
            setEmptyViewportNoticeState((prev) => nextCanvasEmptyViewportNoticeState(prev, true, true));
        }, CANVAS_EMPTY_VIEWPORT_NOTICE_DELAY_MS);
        return () => window.clearTimeout(timer);
    }, [viewportEmpty]);

    const handleReturnToNearestNode = () => {
        const nearest = nearestCanvasNodeToViewport(renderableNodes, viewport, size);
        if (!nearest) return;
        setEmptyViewportNoticeState("hidden");
        nodeLayout.focusNode(nearest.id);
    };
    const toolbarVideoReasons = videoNodeToolReasons(toolbarNode, effectiveConfig);
    const contextVideoReasons = videoNodeToolReasons(contextMenuNode, effectiveConfig);
    const toolbarUpstreamCompareNode = toolbarNode
        ? resolveUpstreamCompareNode(toolbarNode, nodes, state.connections)
        : null;
    const toolbarImageReasons = {
        ...imageNodeToolReasons(toolbarNode, effectiveConfig),
        ...(toolbarNode && !toolbarUpstreamCompareNode ? { compareSource: "当前图片暂无可对比的上游原图" } : {}),
    };
    const contextDecomposeReason = contextMenuNode ? imageLayerDecompositionAvailability(contextMenuNode, effectiveConfig).reason : undefined;
    const contextState = deriveCanvasContextMenuState({
        menu: contextMenu,
        node: contextMenuNode,
        nodes,
        selectedNodeIds,
    });
    const sendNodesToAgent = (targetNodeId?: string, explicitNodes?: typeof nodes) => {
        const rawTargets = explicitNodes
            ? explicitNodes
            : targetNodeId && selectedNodeIds.size >= 2 && selectedNodeIds.has(targetNodeId)
              ? nodes.filter((n) => selectedNodeIds.has(n.id))
              : targetNodeId
                ? nodes.filter((n) => n.id === targetNodeId)
                : [];
        const expanded = expandNodesWithStackMembers(nodes, rawTargets);
        const targetIds = expanded.map((n) => n.id);
        setAssistantMounted(true);
        setAgentPanel((current) => ({ ...current, open: true }));
        if (targetIds.length) {
            setAgentReferenceNodeClick((current) => ({
                nodeId: targetIds[0] ?? null,
                nodeIds: targetIds,
                insertDirectly: true,
                version: current.version + 1,
            }));
        }
        window.requestAnimationFrame(() => {
            const input = document.querySelector<HTMLElement>('[data-canvas-agent-panel] [contenteditable="true"], [data-canvas-agent-panel] textarea');
            input?.focus();
        });
    };
    const copyContextMediaUrl = async () => {
        if (!contextMenuNode) return;
        const resourceId = resourceIdFromStorageKey(contextMenuNode.metadata?.storageKey);
        const url = resourceId ? new URL(resourceFileUrl(resourceId), window.location.origin).toString() : contextMenuNode.metadata?.content || "";
        if (!url) {
            state.message.warning("当前节点暂无可复制的媒体链接");
            return;
        }
        try {
            await navigator.clipboard.writeText(url);
            state.message.success("已复制媒体链接");
        } catch {
            state.message.error("复制链接失败，请检查浏览器剪贴板权限");
        }
    };
    const copyContextTextContent = async () => {
        const text = contextMenuNode?.metadata?.content?.trim() || "";
        if (!text) return;
        try {
            await navigator.clipboard.writeText(text);
            state.message.success("已复制文本内容");
        } catch {
            state.message.error("复制文本失败，请检查浏览器剪贴板权限");
        }
    };
    const contextVideoTools = contextMenuNode?.type === CanvasNodeType.Video && nodeMediaTools(contextMenuNode).hasSource
        ? [
            { id: "frames", label: "提取画面…", icon: <Images className="size-4" />, onClick: () => { setVideoFrameNodeId(contextMenuNode.id); setContextMenu(null); }, disabledReason: contextVideoReasons.frames },
            { id: "extend", label: "延长视频（尾帧续写）", icon: <FastForward className="size-4" />, onClick: () => { void video.extendVideo(contextMenuNode.id); setContextMenu(null); }, disabledReason: contextVideoReasons.frames },
            { id: "segment", label: "参考片段…", icon: <Scissors className="size-4" />, onClick: () => { setVideoSegmentDialog({ nodeId: contextMenuNode.id, mode: "video" }); setContextMenu(null); }, disabledReason: contextVideoReasons.segment },
            { id: "audio-sample", label: "提取声音样本…", icon: <Music2 className="size-4" />, onClick: () => { setVideoSegmentDialog({ nodeId: contextMenuNode.id, mode: "audio" }); setContextMenu(null); }, disabledReason: contextVideoReasons.frames },
            { id: "enhance", label: "画质增强…", icon: <Sparkles className="size-4" />, onClick: () => { setVideoEnhanceNodeId(contextMenuNode.id); setContextMenu(null); }, disabledReason: contextVideoReasons.enhance },
            { id: "depth", label: "相对深度…", icon: <Layers className="size-4" />, onClick: () => { setVideoDepthNodeId(contextMenuNode.id); setContextMenu(null); }, disabledReason: contextVideoReasons.depth },
            { id: "subtitles", label: "下载字幕（SRT）", icon: <Download className="size-4" />, onClick: () => { void video.downloadSubtitles(contextMenuNode); setContextMenu(null); }, disabledReason: contextVideoReasons.subtitles },
        ]
        : [];

    return (
        <>
            <CanvasCollaborationLayer
                key={`${canvasStorageScope}:${projectId}`}
                canvasId={projectId}
                enabled={projectLoaded && !isDraftProject}
                containerRef={containerRef}
                viewportRef={viewportRef}
                nodesRef={nodesRef}
            />
            <CanvasFocusModeBar active={extraTools.focusMode} onExit={() => extraTools.setFocusMode(false)} />
            {emptyViewportNoticeState === "shown" ? (
                <CanvasEmptyViewportNotice
                    colorTheme={colorTheme}
                    onReturnToNearestNode={handleReturnToNearestNode}
                    onDismiss={() => setEmptyViewportNoticeState("dismissed")}
                />
            ) : null}
            <CanvasSelectionToolbar
                containerRef={containerRef}
                nodes={nodes}
                selectedNodeIds={selectedNodeIds}
                viewport={viewport}
                hidden={isNodeDragging || Boolean(selectionBox) || Boolean(referencePickerNodeId) || Boolean(nodeImageSettingsOpen)}
                onAlign={alignSelectedNodes}
                onArrange={arrangeSelectedNodes}
                onSpread={spreadSelectedNodes}
                onSetLocked={(locked) => view.editor.tools.run(locked ? "lock" : "unlock", selectedNodeIds)}
                onCreateGroup={() => createGroupFromSelection()}
                onCreateStack={() => stackActions.createStackFromSelection()}
                onDelete={() => deleteNodes(new Set(selectedNodeIds))}
                onCompareImages={() => extraTools.setCompareOpen(true)}
                onCreateCollage={() => extraTools.setCollageOpen(true)}
                onMergeVideos={() => videoMerge.setOpen(true)}
            />
            {!extraTools.focusMode ? (
                <div
                    className="pointer-events-none absolute right-4 top-16 flex items-start justify-end gap-1.5"
                    style={{ zIndex: topRightStatusLayer.zIndex }}
                    onPointerDownCapture={topRightStatusLayer.activate}
                >
                    <CanvasDependencyImpact view={view} embedded />
                    <CanvasActiveTaskPanel
                        tasks={activeTasksQuery.data || []}
                        nodes={nodes}
                        onFocusNode={(nodeId) => nodeLayout.focusNode(nodeId)}
                        onCancelTask={async (task) => {
                            await cancelGenerationTask(task.id);
                            state.message.success("已发送取消任务请求");
                            void activeTasksQuery.refetch();
                        }}
                        onHidden={() => void activeTasksQuery.refetch()}
                        embedded
                    />
                </div>
            ) : null}
            {audioStem.task ? (
                <CanvasAudioStemTask
                    task={audioStem.task}
                    onCancel={audioStem.cancel}
                    onRetry={audioStem.retry}
                    onDismiss={audioStem.dismissTask}
                    onView={(nodeId) => nodeLayout.focusNode(nodeId)}
                />
            ) : null}
            {video.task ? (
                <CanvasVideoTaskPanel
                    task={video.task}
                    onCancel={video.cancelTask}
                    onRetry={video.retryTask}
                    onDismiss={video.dismissTask}
                    onView={(nodeId) => nodeLayout.focusNode(nodeId)}
                />
            ) : null}
            {imageLayerDecomposition.task ? (
                <CanvasImageLayerTaskPanel
                    task={imageLayerDecomposition.task}
                    onCancel={imageLayerDecomposition.cancelTask}
                    onRetry={imageLayerDecomposition.retryTask}
                    onDismiss={imageLayerDecomposition.dismissTask}
                    onView={(nodeId) => nodeLayout.focusNode(nodeId)}
                />
            ) : null}

            {showEmptyCanvasHint ? (
                <CanvasFreeformEmptyState
                    onCreate={(type) => createNode(type, getCanvasCenter())}
                    onUpload={() => handleUploadRequest(undefined, getCanvasCenter())}
                    onOpenAssetLibrary={() => {
                        assetInsertPositionRef.current = getCanvasCenter();
                        setAssetPickerTab("library");
                        setAssetPickerOpen(true);
                    }}
                />
            ) : null}

            {referencePickerNodeId ? <button type="button" className={`absolute left-1/2 top-4 -translate-x-1/2 rounded-full border px-4 py-2 text-sm font-medium shadow-lg ${CANVAS_GLASS_BACKDROP_CLASS}`} style={{ zIndex: pageOverlayLayer.zIndex, ...canvasGlassSurface(colorTheme), color: theme.node.text }} onClick={exitNodeReferenceSelection}>从画布选择参考 · ESC 返回输入框</button> : null}
            {extraTools.batchConnectActive ? (
                <button
                    type="button"
                    data-canvas-no-zoom
                    className={`absolute left-1/2 top-16 -translate-x-1/2 rounded-full border px-4 py-2 text-xs font-medium shadow-lg ${CANVAS_GLASS_BACKDROP_CLASS}`}
                    style={{ zIndex: pageOverlayLayer.zIndex, ...canvasGlassSurface(colorTheme), color: theme.node.text }}
                    onClick={extraTools.cancelBatchConnect}
                >
                    批量连线模式：点击目标节点建立连线，Esc 取消
                </button>
            ) : null}

            {openDirectorNode?.type === CanvasNodeType.Director ? (
                <CanvasDirector
                    nodeId={openDirectorNode.id}
                    project={openDirectorNode.metadata?.directorProject}
                    panoramas={directorPanoramasByNodeId.get(openDirectorNode.id) || []}
                    theme={colorTheme}
                    onClose={() => setOpenDirectorNodeId(null)}
                    onProjectChange={handleDirectorProjectChange}
                    onPanoramaRemoved={handleDirectorPanoramaRemoved}
                    onCapturesSent={handleDirectorCapturesSent}
                    onVideoSent={handleDirectorVideoSent}
                />
            ) : null}

            {emotionNode && emotionSourceUrl ? (
                <CanvasEmotionWorkspace
                    node={emotionNode}
                    sourceUrl={emotionSourceUrl}
                    viewport={viewport}
                    containerRef={containerRef}
                    media={{
                        detectFaces: view.media.detectFaces,
                        buildEmotionArtifacts: view.media.buildEmotionArtifacts,
                    }}
                    onClose={() => setEmotionNodeId(null)}
                    onConfirm={(payload) => void executeImageEmotion(emotionNode, payload)}
                />
            ) : null}

            {angleNode && angleSourceUrl ? (
                <CanvasFloatingToolOverlay
                    overlayKey={`angle-panel:${angleNode.id}`}
                    node={angleNode}
                    viewport={viewport}
                    containerRef={containerRef}
                    panelWidth={720}
                    estimatedHeight={540}
                    onClose={() => setAngleNodeId(null)}
                >
                    <CanvasNodeAnglePanel
                        dataUrl={angleSourceUrl}
                        onClose={() => setAngleNodeId(null)}
                        onConfirm={(params) => void executeImageAngle(angleNode, params)}
                    />
                </CanvasFloatingToolOverlay>
            ) : null}

            {lightingNode && lightingSourceUrl ? (
                <CanvasFloatingToolOverlay
                    overlayKey={`lighting-panel:${lightingNode.id}`}
                    node={lightingNode}
                    viewport={viewport}
                    containerRef={containerRef}
                    panelWidth={720}
                    estimatedHeight={620}
                    onClose={() => setLightingNodeId(null)}
                >
                    <CanvasNodeLightingPanel
                        dataUrl={lightingSourceUrl}
                        onClose={() => setLightingNodeId(null)}
                        onConfirm={(options, prompt) => void executeImageLighting(lightingNode, options, prompt)}
                    />
                </CanvasFloatingToolOverlay>
            ) : null}

            <CanvasNodeHoverToolbar
                nodes={nodes}
                node={isNodeDragging || nodeImageSettingsOpen || Boolean(emotionNode && emotionSourceUrl) || Boolean(angleNode && angleSourceUrl) || Boolean(lightingNode && lightingSourceUrl) ? null : toolbarNode}
                viewport={viewport}
                containerRef={containerRef}
                onKeep={keepNodeToolbar}
                onLeave={hideNodeToolbar}
                onInfo={(node) => setInfoNodeId(node.id)}
                onToggleLock={(node) => view.editor.tools.run(node.metadata?.locked ? "unlock" : "lock", new Set([node.id]))}
                onToggleDialog={(node) => view.editor.tools.run("settings", new Set([node.id]))}
                onOpenTextEditor={openTextEditor}
                onGenerateImage={generateImageFromTextNode}
                onGenerateAudio={generateAudioFromTextNode}
                onUpload={(node) => handleUploadRequest(node.id)}
                onExtractAudio={(node) => void extractAudio(node)}
                onTrimAudio={(node) => setAudioTrimNodeId(node.id)}
                onSeparateAudio={(node) => audioStem.open(node)}
                onDownload={downloadNodeImage}
                onSaveAsset={(node) => void saveNodeAsset(node)}
                onRegionEdit={(node) => imageRegionEdit.open(node)}
                onTextEdit={(node) => imageTextEdit.open(node)}
                onAnnotation={(node) => setAnnotationDialog({ nodeId: node.id, mode: "annotation" })}
                onAnnotationEdit={(node) => setAnnotationDialog({ nodeId: node.id, mode: "annotationEdit" })}
                onSketchBoard={(node) => void extraTools.openDrawingBoardForNode(node)}
                onCompareSource={(node) => {
                    const source = resolveUpstreamCompareNode(node, nodes, state.connections);
                    if (!source) {
                        state.message.info("当前图片暂无可对比的上游原图");
                        return;
                    }
                    extraTools.openCompareForPair(source, node);
                }}
                onRemoveBackground={(node) => imageEdit.removeImageBackground(node)}
                onLayerDecomposition={(node) => imageLayerDecomposition.open(node)}
                onCrop={(node) => setCropNodeId(node.id)}
                onOutpaint={(node) => setOutpaintNodeId(node.id)}
                onSplit={(node) => setSplitNodeId(node.id)}
                onQuickSplit={(node, params) => void imageEdit.quickSplitImageNode(node, params)}
                onUpscale={(node) => setUpscaleNodeId(node.id)}
                onAngle={(node) => {
                    setDialogNodeId(null);
                    setToolbarNodeId(null);
                    setLightingNodeId(null);
                    setAngleNodeId(node.id);
                }}
                onPanorama={(node) => setPanoramaConfigNodeId(node.id)}
                onLighting={(node) => {
                    setDialogNodeId(null);
                    setToolbarNodeId(null);
                    setAngleNodeId(null);
                    setLightingNodeId(node.id);
                }}
                onEmotion={(node) => {
                    setDialogNodeId(null);
                    setToolbarNodeId(null);
                    setEmotionNodeId(node.id);
                }}
                onPortraitTexture={(node) => imageEdit.openPortraitTextureEditor(node)}
                onViewImage={(node) => view.editor.tools.run("preview", new Set([node.id]))}
                onReversePrompt={createImageReversePromptNodes}
                onRotateImage={(node, direction) => void rotateImageNode(node.id, direction)}
                onRetry={(node) => void executeRetry(node)}
                onToggleFreeResize={(node) => toggleNodeFreeResize(node.id)}
                onDelete={(node) => deleteNodes(new Set([node.id]))}
                imageToolReasons={toolbarImageReasons}
                videoToolReasons={toolbarVideoReasons}
                onExtractVideoFrames={(node) => setVideoFrameNodeId(node.id)}
                onExtendVideo={(node) => void video.extendVideo(node.id)}
                onTrimVideoSegment={(node) => setVideoSegmentDialog({ nodeId: node.id, mode: "video" })}
                onExtractVideoAudioSample={(node) => setVideoSegmentDialog({ nodeId: node.id, mode: "audio" })}
                onEnhanceVideo={(node) => setVideoEnhanceNodeId(node.id)}
                onDepthVideo={(node) => setVideoDepthNodeId(node.id)}
                onDownloadSubtitles={(node) => void video.downloadSubtitles(node)}
                onOpenMediaVersions={(node) => setMediaVersionNodeId(node.id)}
                onEditAnchorCard={(node) => anchorCards.openAnchorCardEditor(node)}
                onUploadAnchorCardImage={(node) => void anchorCards.quickUploadAnchorCardImage(node)}
                onSaveAnchorCardToLibrary={(node) => void anchorCards.saveNodeAnchorCardToLibrary(node)}
                onSyncAnchorCardFromLibrary={(node) => void anchorCards.syncNodeAnchorCardFromLibrary(node)}
                onConvertImageToCharacterCard={(node) => { anchorCards.convertImageNodeToAnchorCard(node, CanvasNodeType.Character); }}
                onConvertImageToProductCard={(node) => { anchorCards.convertImageNodeToAnchorCard(node, CanvasNodeType.Product); }}
            />

            <CanvasToolbar
                selectedCount={selectedNodeIds.size}
                canvasTool={canvasTool}
                canUndo={historyState.canUndo}
                canRedo={historyState.canRedo}
                onUndo={undoCanvas}
                onRedo={redoCanvas}
                onOpenSearch={() => extraTools.setSearchOpen(true)}
                onDelete={() => deleteNodes(new Set(selectedNodeIds))}
                onClear={() => setClearConfirmOpen(true)}
                onCanvasToolChange={setCanvasTool}
                backgroundMode={backgroundMode}
                showImageInfo={showImageInfo}
                onBackgroundModeChange={setBackgroundMode}
                onShowImageInfoChange={setShowImageInfo}
                hideNodeConnections={hideNodeConnections}
                onHideNodeConnectionsChange={setHideNodeConnections}
                connectionStyle={connectionStyle}
                onConnectionStyleChange={setConnectionStyle}
                containerRef={containerRef}
            />

            <CanvasZoomControls
                scale={viewport.k}
                containerRef={containerRef}
                onScaleChange={setZoomScale}
                onFitContent={fitCanvasContent}
                onAutoArrange={autoArrangeCanvasNodes}
                isMiniMapOpen={miniMapOpen}
                onToggleMiniMap={() => setMiniMapOpen((current) => !current)}
                onOpenShortcuts={() => setShortcutsOpen(true)}
            />

            {miniMapOpen ? (
                <CanvasMinimap
                    nodes={minimapNodes}
                    viewport={viewport}
                    viewportSize={size}
                    canvasContainerRef={containerRef}
                    controller={view.editor.viewport}
                />
            ) : null}

            {contextMenu ? (
                <CanvasNodeContextMenu
                    menu={contextMenu}
                    selectedCount={selectedNodeIds.size}
                    downloadableSelectionCount={contextState.downloadableSelectionCount}
                    isNodeInMultiSelection={contextMenu.type === "node" && selectedNodeIds.has(contextMenu.nodeId)}
                    isNodeLocked={Boolean(contextMenuNode?.metadata?.locked)}
                    canUndo={historyState.canUndo}
                    canRedo={historyState.canRedo}
                    canPaste
                    canCaptureVideoFrame={Boolean(contextMenuNode?.type === CanvasNodeType.Video && nodeMediaTools(contextMenuNode).hasSource)}
                    captureFrameDisabledReason={contextVideoReasons.frames}
                    videoTools={contextVideoTools}
                    versionCount={contextState.versionCount}
                    onClose={() => setContextMenu(null)}
                    onCreateNode={(type, worldPosition) => {
                        if (type === CanvasNodeType.Character) {
                            assetInsertPositionRef.current = worldPosition;
                            anchorCards.openAnchorCardLibrary("character");
                            return;
                        }
                        createNode(type, worldPosition);
                    }}
                    onUploadHere={(worldPosition) => handleUploadRequest(undefined, worldPosition)}
                    onOpenAssetLibrary={(worldPosition) => {
                        assetInsertPositionRef.current = worldPosition;
                        setAssetPickerTab("library");
                        setAssetPickerOpen(true);
                    }}
                    onOpenAnchorCardLibrary={(worldPosition) => {
                        assetInsertPositionRef.current = worldPosition;
                        anchorCards.openAnchorCardLibrary("character");
                    }}
                    onOpenPoseLibrary={(worldPosition) => {
                        assetInsertPositionRef.current = worldPosition;
                        extraTools.setPoseLibraryOpen(true);
                    }}
                    onOpenDrawingBoard={(worldPosition) => {
                        extraTools.openNewDrawingBoard(worldPosition);
                    }}
                    onUndo={undoCanvas}
                    onRedo={redoCanvas}
                    onPaste={() => void pasteFromClipboardAt(contextMenu.type === "canvas" ? contextMenu.worldPosition : undefined)}
                    onSeparateAudio={
                        contextMenuNode?.type === CanvasNodeType.Audio && Boolean(contextMenuNode.metadata?.storageKey || contextMenuNode.metadata?.content)
                            ? () => audioStem.open(contextMenuNode)
                            : undefined
                    }
                    onTrimAudio={
                        contextMenuNode?.type === CanvasNodeType.Audio && Boolean(contextMenuNode.metadata?.storageKey || contextMenuNode.metadata?.content)
                            ? () => setAudioTrimNodeId(contextMenuNode.id)
                            : undefined
                    }
                    onCopyNode={
                        contextMenu.type === "node" && contextMenuNode
                            ? () => {
                                if (copyNodesToClipboard(new Set([contextMenuNode.id]), { syncSystemTextMarker: true })) {
                                    state.message.success("已复制节点");
                                }
                            }
                            : undefined
                    }
                    onCopySelection={
                        selectedNodeIds.size >= 2
                            ? () => {
                                if (copyNodesToClipboard(selectedNodeIds, { syncSystemTextMarker: true })) {
                                    state.message.success(`已复制 ${selectedNodeIds.size} 个节点`);
                                }
                            }
                            : undefined
                    }
                    onSpreadSelection={selectedNodeIds.size >= 2 ? spreadSelectedNodes : undefined}
                    onCreateStack={contextState.canCreateStack ? () => stackActions.createStackFromSelection() : undefined}
                    onOpenStackFocus={contextState.isStack && contextMenuNode ? () => stackActions.openStackFocus(contextMenuNode.id) : undefined}
                    onUnstack={contextState.isStack && contextMenuNode ? () => stackActions.unstackGroup(contextMenuNode.id) : undefined}
                    onConvertNoteToText={contextState.isNote && contextMenuNode ? () => convertNoteToText(contextMenuNode.id) : undefined}
                    onSendToAgent={
                        contextMenu.type === "node" && (contextState.canSendToAgent || (selectedNodeIds.size >= 2 && selectedNodeIds.has(contextMenu.nodeId)))
                            ? () => sendNodesToAgent(contextMenu.nodeId)
                            : undefined
                    }
                    onViewMedia={contextState.canPreview && contextMenuNode ? () => setPreviewNodeId(contextMenuNode.id) : undefined}
                    onOpenVersions={contextState.versionCount > 0 && contextMenuNode ? () => setMediaVersionNodeId(contextMenuNode.id) : undefined}
                    onSaveAsset={contextState.canSaveAsset && contextMenuNode ? () => void saveNodeAsset(contextMenuNode) : undefined}
                    onCopyMediaUrl={contextState.hasMediaUrl ? () => void copyContextMediaUrl() : undefined}
                    onCopyTextContent={contextState.canCopyTextContent ? () => void copyContextTextContent() : undefined}
                    onGenerateImageFromText={
                        contextState.canGenerateImageFromText && contextMenuNode
                            ? () => generateImageFromTextNode(contextMenuNode)
                            : undefined
                    }
                    onGenerateAudioFromText={
                        contextState.canGenerateImageFromText && contextMenuNode
                            ? () => generateAudioFromTextNode(contextMenuNode)
                            : undefined
                    }
                    onCaptureVideoFrame={(position) => {
                        if (contextMenu.type !== "node") return;
                        let currentSeconds: number | undefined;
                        if (position === "current") {
                            const liveVideo = containerRef.current?.querySelector<HTMLVideoElement>(`[data-node-id="${CSS.escape(contextMenu.nodeId)}"] video:not([data-canvas-hover-preview="true"])`);
                            if (liveVideo && Number.isFinite(liveVideo.currentTime)) {
                                currentSeconds = liveVideo.currentTime;
                            } else if (contextMenuNode) {
                                const sourceIdentity = contextMenuNode.metadata?.storageKey?.trim() || contextMenuNode.metadata?.content?.trim() || "";
                                currentSeconds = readCanvasVideoTime(contextMenu.nodeId, sourceIdentity);
                            }
                        }
                        setContextMenu(null);
                        void video.captureFrame(contextMenu.nodeId, position, currentSeconds === undefined ? undefined : currentSeconds * 1000);
                    }}
                    onDecomposeLayers={
                        contextMenuNode && contextState.hasImageContent
                            ? () => {
                                  imageLayerDecomposition.open(contextMenuNode);
                                  setContextMenu(null);
                              }
                            : undefined
                    }
                    decomposeLayersDisabledReason={contextState.hasImageContent ? contextDecomposeReason : undefined}
                    onOpenTextEditor={
                        contextMenuNode?.type === CanvasNodeType.Text
                            ? () => {
                                openTextEditor(contextMenuNode);
                                setContextMenu(null);
                            }
                            : undefined
                    }
                    onEditAnchorCard={
                        contextMenuNode && (contextMenuNode.type === CanvasNodeType.Character || contextMenuNode.type === CanvasNodeType.Product)
                            ? () => {
                                anchorCards.openAnchorCardEditor(contextMenuNode);
                                setContextMenu(null);
                            }
                            : undefined
                    }
                    onSaveAnchorCardToLibrary={
                        contextMenuNode && (contextMenuNode.type === CanvasNodeType.Character || contextMenuNode.type === CanvasNodeType.Product)
                            ? () => {
                                void anchorCards.saveNodeAnchorCardToLibrary(contextMenuNode);
                                setContextMenu(null);
                            }
                            : undefined
                    }
                    anchorCardHasLibrarySource={Boolean(contextMenuNode?.metadata?.sourceCardId)}
                    onConvertImageToCharacterCard={
                        contextMenuNode?.type === CanvasNodeType.Image && contextState.hasImageContent
                            ? () => {
                                anchorCards.convertImageNodeToAnchorCard(contextMenuNode, CanvasNodeType.Character);
                                setContextMenu(null);
                            }
                            : undefined
                    }
                    onConvertImageToProductCard={
                        contextMenuNode?.type === CanvasNodeType.Image && contextState.hasImageContent
                            ? () => {
                                anchorCards.convertImageNodeToAnchorCard(contextMenuNode, CanvasNodeType.Product);
                                setContextMenu(null);
                            }
                            : undefined
                    }
                    onRegionEdit={
                        contextMenuNode && contextState.hasImageContent
                            ? () => {
                                imageRegionEdit.open(contextMenuNode);
                                setContextMenu(null);
                            }
                            : undefined
                    }
                    onCopyImagePng={
                        contextMenuNode && contextState.hasImageContent
                            ? () => {
                                void extraTools.handleCopyNodeImagePng(contextMenuNode);
                                setContextMenu(null);
                            }
                            : undefined
                    }
                    onBatchDownloadMedia={
                        contextState.canBatchDownload
                            ? () => {
                                void extraTools.handleBatchDownloadSelectionMedia(contextMenuNode);
                                setContextMenu(null);
                            }
                            : undefined
                    }
                    onCreateVariant={
                        contextState.canCreateVariant && contextMenuNode
                            ? () => {
                                duplicateNode(contextMenuNode.id, "variant");
                                setContextMenu(null);
                            }
                            : undefined
                    }
                    onDuplicate={() => {
                        if (contextMenu.type !== "node") return;
                        duplicateNode(contextMenu.nodeId, "copy");
                        setContextMenu(null);
                    }}
                    onDelete={() => {
                        if (contextMenu.type === "node") {
                            const targets =
                                selectedNodeIds.size >= 2 && selectedNodeIds.has(contextMenu.nodeId)
                                    ? new Set(selectedNodeIds)
                                    : new Set([contextMenu.nodeId]);
                            if (!deleteNodes(targets)) return;
                        } else if (contextMenu.type === "connection") {
                            deleteConnection(contextMenu.connectionId);
                        }
                        setContextMenu(null);
                    }}
                />
            ) : null}

            {pendingPanoramaImport ? (
                <div
                    className={`fixed left-1/2 top-1/2 w-56 -translate-x-1/2 -translate-y-1/2 overflow-hidden rounded-lg border shadow-xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
                    style={{ zIndex: pageOverlayLayer.zIndex, ...canvasGlassSurface(colorTheme) }}
                    onMouseDown={(event) => event.stopPropagation()}
                    onPointerDown={(event) => event.stopPropagation()}
                >
                    <button
                        type="button"
                        className="flex h-10 w-full items-center px-3 text-left text-sm transition-colors"
                        style={{ color: theme.toolbar.item }}
                        onClick={() => finishPanoramaImport(CanvasNodeType.Panorama)}
                        onMouseEnter={(event) => { event.currentTarget.style.background = theme.toolbar.itemHover; }}
                        onMouseLeave={(event) => { event.currentTarget.style.background = "transparent"; }}
                    >
                        作为全景图导入
                    </button>
                    <div className="h-px" style={{ background: theme.toolbar.border }} />
                    <button
                        type="button"
                        className="flex h-10 w-full items-center px-3 text-left text-sm transition-colors"
                        style={{ color: theme.toolbar.item }}
                        onClick={() => finishPanoramaImport(CanvasNodeType.Image)}
                        onMouseEnter={(event) => { event.currentTarget.style.background = theme.toolbar.itemHover; }}
                        onMouseLeave={(event) => { event.currentTarget.style.background = "transparent"; }}
                    >
                        作为普通图片导入
                    </button>
                </div>
            ) : null}
            <CanvasStackFocusOverlay
                stackId={stackActions.activeStackFocusId}
                nodes={nodes}
                containerRef={containerRef}
                viewport={viewport}
                onClose={stackActions.closeStackFocus}
                onUnstack={stackActions.unstackGroup}
                onTakeMember={stackActions.takeMemberFromStack}
                onPromoteCover={stackActions.promoteStackCover}
                onPreviewMember={(member) => {
                    if (member.type === CanvasNodeType.Text) {
                        stackActions.closeStackFocus();
                        openTextEditor(member);
                        return;
                    }
                    if (member.type === CanvasNodeType.Character || member.type === CanvasNodeType.Product) {
                        stackActions.closeStackFocus();
                        anchorCards.openAnchorCardEditor(member);
                        return;
                    }
                    if (
                        member.type === CanvasNodeType.Image ||
                        member.type === CanvasNodeType.Panorama ||
                        member.type === CanvasNodeType.Video
                    ) {
                        setPreviewNodeId(member.id);
                    }
                }}
                onSendMembersToAgent={(members) => sendNodesToAgent(undefined, members)}
                onBatchDownloadMembers={(members) => {
                    for (const m of members) {
                        void downloadNodeImage(m);
                    }
                }}
            />

            <input ref={imageInputRef} type="file" accept="image/*,video/*,audio/mpeg,audio/wav,audio/x-wav,.mp3,.wav" className="hidden" onChange={handleImageInputChange} />
        </>
    );
}
