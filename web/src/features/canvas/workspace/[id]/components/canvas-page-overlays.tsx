import { CANVAS_GLASS_BACKDROP_CLASS, canvasGlassSurface } from "@/shared/lib/canvas-theme";
import { readCanvasVideoTime } from "@/features/canvas/lib/canvas-video-playback-memory";
import { CanvasNodeType } from "@/shared/types/canvas";
import { Download, Images, Layers, Scissors, Sparkles } from "lucide-react";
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
import { CanvasDirector } from "../../components/canvas-director";
import { CanvasNodeHoverToolbar } from "../../components/canvas-node-hover-toolbar";
import { CanvasToolbar } from "../../components/canvas-toolbar";
import { CanvasZoomControls } from "../../components/canvas-zoom-controls";
import { CanvasMinimap } from "../../components/canvas-minimap";
import { CanvasNodeContextMenu } from "../../components/canvas-context-menu";
import { buildGenerationConfig } from "../../canvas-generation-task-sync";
import type { CanvasPageModel } from "../canvas-page-model";
import { useCanvasOverlayLayer } from "../../components/canvas-overlay-layer";
import { CanvasSelectionToolbar } from "./canvas-selection-toolbar";
import { CanvasDependencyImpact } from "./canvas-dependency-impact";

/** CanvasPageOverlays：页面视图拆分组件，依赖通过 CanvasPageModel 显式注入。 */
export function CanvasPageOverlays({ view }: { view: CanvasPageModel }) {
    const pageOverlayLayer = useCanvasOverlayLayer("page-overlay");
    const { state, tasks, history, projectRestore, renderData, viewport: viewportDomain, nodeActions, nodeLayout, directorReference, imports, audioTrim, audioStem, mediaActions, video, imageEdit, imageTextEdit, imageLayerDecomposition, interactions, extraTools } = view;
    const { containerRef, imageInputRef, assetInsertPositionRef, effectiveConfig, colorTheme, theme, nodes, nodesRef, viewport, canvasTool, setCanvasTool, size, miniMapOpen, setMiniMapOpen, selectedNodeIds, selectionBox, contextMenu, setContextMenu, backgroundMode, setBackgroundMode, connectionStyle, setConnectionStyle, showImageInfo, setShowImageInfo, hideNodeConnections, setHideNodeConnections, setShortcutsOpen, setClearConfirmOpen, setAssetPickerOpen, setAssetPickerTab, pendingPanoramaImport, projectLoaded, isDraftProject, nodeImageSettingsOpen, setOpenDirectorNodeId, setInfoNodeId, setCropNodeId, setAudioTrimNodeId, setMaskEditNodeId, setMaskEditModel, setMaskEditChannelId, setSplitNodeId, setUpscaleNodeId, setAngleNodeId, setRegionEditNodeId, setVideoFrameNodeId, setVideoSegmentNodeId, setVideoEnhanceNodeId, setVideoDepthNodeId, setMediaVersionNodeId, historyState, isNodeDragging, referencePickerNodeId, rotateImageNode, viewportRef, projectId, nodeCreatePosition } = state;
    const { executeRetry } = tasks;
    const { undoCanvas, redoCanvas } = history;
    const { canvasStorageScope } = projectRestore;
    const { activeTasksQuery, minimapNodes, toolbarNode, contextMenuNode, openDirectorNode, directorPanoramasByNodeId } = renderData;
    const { getCanvasCenter, fitCanvasContent, setZoomScale } = viewportDomain;
    const { createNode, deleteNodes, deleteConnection, duplicateNode, openTextEditor, createGroupFromSelection } = nodeActions;
    const { autoArrangeCanvasNodes, alignSelectedNodes, spreadSelectedNodes, arrangeSelectedNodes, toggleNodeFreeResize } = nodeLayout;
    const { handleDirectorProjectChange, handleDirectorPanoramaRemoved, handleDirectorCapturesSent, handleDirectorVideoSent, exitNodeReferenceSelection } = directorReference;
    const { finishPanoramaImport, handleUploadRequest, handleImageInputChange } = imports;
    const { extractAudio } = audioTrim;
    const { downloadNodeImage, saveNodeAsset, createImageReversePromptNodes } = mediaActions;
    const { generateImageFromTextNode } = imageEdit;
    const { keepNodeToolbar, hideNodeToolbar } = interactions;
    const showEmptyCanvasHint = nodes.length === 0 && !referencePickerNodeId && !nodeCreatePosition;
    const toolbarVideoReasons = videoNodeToolReasons(toolbarNode, effectiveConfig);
    const contextVideoReasons = videoNodeToolReasons(contextMenuNode, effectiveConfig);
    const toolbarImageReasons = imageNodeToolReasons(toolbarNode, effectiveConfig);
    const contextDecomposeReason = contextMenuNode ? imageLayerDecompositionAvailability(contextMenuNode, effectiveConfig).reason : undefined;
    const contextIsImage = contextMenuNode?.type === CanvasNodeType.Image || contextMenuNode?.type === CanvasNodeType.Panorama;
    const contextHasImageContent = Boolean(
        contextIsImage && (contextMenuNode?.metadata?.content || contextMenuNode?.metadata?.storageKey || contextMenuNode?.metadata?.previewContent),
    );
    const selectionHasMedia = nodes.some(
        (node) =>
            selectedNodeIds.has(node.id) &&
            (node.type === CanvasNodeType.Image || node.type === CanvasNodeType.Panorama || node.type === CanvasNodeType.Video || node.type === CanvasNodeType.Audio) &&
            Boolean(node.metadata?.content || node.metadata?.storageKey || node.metadata?.previewContent),
    );
    const contextNodeHasMedia = Boolean(
        contextMenuNode &&
            (contextMenuNode.type === CanvasNodeType.Image || contextMenuNode.type === CanvasNodeType.Panorama || contextMenuNode.type === CanvasNodeType.Video || contextMenuNode.type === CanvasNodeType.Audio) &&
            (contextMenuNode.metadata?.content || contextMenuNode.metadata?.storageKey || contextMenuNode.metadata?.previewContent),
    );
    const canBatchDownloadContext = Boolean(
        contextMenu?.type === "node" &&
            ((selectedNodeIds.size >= 2 && selectionHasMedia) || contextNodeHasMedia),
    );
    const contextVideoTools = contextMenuNode?.type === CanvasNodeType.Video
        ? [
            { id: "frames", label: "提取画面…", icon: <Images className="size-4" />, onClick: () => { setVideoFrameNodeId(contextMenuNode.id); setContextMenu(null); }, disabledReason: contextVideoReasons.frames },
            { id: "segment", label: "参考片段…", icon: <Scissors className="size-4" />, onClick: () => { setVideoSegmentNodeId(contextMenuNode.id); setContextMenu(null); }, disabledReason: contextVideoReasons.segment },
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
                onDelete={() => deleteNodes(new Set(selectedNodeIds))}
                onCompareImages={() => extraTools.setCompareOpen(true)}
                onCreateCollage={() => extraTools.setCollageOpen(true)}
            />
            {!extraTools.focusMode ? (
                <CanvasActiveTaskPanel
                    tasks={activeTasksQuery.data || []}
                    nodes={nodes}
                    onFocusNode={(nodeId) => nodeLayout.focusNode(nodeId)}
                    onHidden={() => void activeTasksQuery.refetch()}
                />
            ) : null}
            <CanvasDependencyImpact view={view} />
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

            <CanvasNodeHoverToolbar
                nodes={nodes}
                node={isNodeDragging || nodeImageSettingsOpen ? null : toolbarNode}
                viewport={viewport}
                containerRef={containerRef}
                onKeep={keepNodeToolbar}
                onLeave={hideNodeToolbar}
                onInfo={(node) => setInfoNodeId(node.id)}
                onToggleLock={(node) => view.editor.tools.run(node.metadata?.locked ? "unlock" : "lock", new Set([node.id]))}
                onToggleDialog={(node) => view.editor.tools.run("settings", new Set([node.id]))}
                onOpenTextEditor={openTextEditor}
                onGenerateImage={generateImageFromTextNode}
                onUpload={(node) => handleUploadRequest(node.id)}
                onExtractAudio={(node) => void extractAudio(node)}
                onTrimAudio={(node) => setAudioTrimNodeId(node.id)}
                onSeparateAudio={(node) => audioStem.open(node)}
                onDownload={downloadNodeImage}
                onSaveAsset={(node) => void saveNodeAsset(node)}
                onMaskEdit={(node) => {
                    const nodeConfig = buildGenerationConfig(effectiveConfig, node, "image");
                    setMaskEditModel(nodeConfig.model);
                    setMaskEditChannelId(nodeConfig.imageChannelId || nodeConfig.activeChannelId || "");
                    setMaskEditNodeId(node.id);
                }}
                onTextEdit={(node) => imageTextEdit.open(node)}
                onLayerDecomposition={(node) => imageLayerDecomposition.open(node)}
                onCrop={(node) => setCropNodeId(node.id)}
                onSplit={(node) => setSplitNodeId(node.id)}
                onUpscale={(node) => setUpscaleNodeId(node.id)}
                onAngle={(node) => setAngleNodeId(node.id)}
                onViewImage={(node) => view.editor.tools.run("preview", new Set([node.id]))}
                onReversePrompt={createImageReversePromptNodes}
                onRotateImage={(node, direction) => void rotateImageNode(node.id, direction)}
                onRetry={(node) => void executeRetry(node)}
                onToggleFreeResize={(node) => toggleNodeFreeResize(node.id)}
                onDelete={(node) => deleteNodes(new Set([node.id]))}
                imageToolReasons={toolbarImageReasons}
                videoToolReasons={toolbarVideoReasons}
                onExtractVideoFrames={(node) => setVideoFrameNodeId(node.id)}
                onTrimVideoSegment={(node) => setVideoSegmentNodeId(node.id)}
                onEnhanceVideo={(node) => setVideoEnhanceNodeId(node.id)}
                onDepthVideo={(node) => setVideoDepthNodeId(node.id)}
                onDownloadSubtitles={(node) => void video.downloadSubtitles(node)}
                onOpenMediaVersions={(node) => setMediaVersionNodeId(node.id)}
            />

            <CanvasToolbar
                selectedCount={selectedNodeIds.size}
                canvasTool={canvasTool}
                canUndo={historyState.canUndo}
                canRedo={historyState.canRedo}
                onAddImage={() => createNode(CanvasNodeType.Image)}
                onAddVideo={() => createNode(CanvasNodeType.Video)}
                onAddAudio={() => createNode(CanvasNodeType.Audio)}
                onAddText={() => createNode(CanvasNodeType.Text)}
                onAddPanorama={() => createNode(CanvasNodeType.Panorama)}
                onAddDirector={() => createNode(CanvasNodeType.Director)}
                onAddConfig={() => createNode(CanvasNodeType.Config)}
                onUndo={undoCanvas}
                onRedo={redoCanvas}
                onUpload={() => handleUploadRequest()}
                onDelete={() => deleteNodes(new Set(selectedNodeIds))}
                onClear={() => setClearConfirmOpen(true)}
                onCanvasToolChange={setCanvasTool}
                backgroundMode={backgroundMode}
                showImageInfo={showImageInfo}
                onBackgroundModeChange={setBackgroundMode}
                onShowImageInfoChange={setShowImageInfo}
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
                hideNodeConnections={hideNodeConnections}
                onHideNodeConnectionsChange={setHideNodeConnections}
                connectionStyle={connectionStyle}
                onConnectionStyleChange={setConnectionStyle}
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
                    canCaptureVideoFrame={contextMenuNode?.type === CanvasNodeType.Video}
                    captureFrameDisabledReason={contextVideoReasons.frames}
                    videoTools={contextVideoTools}
                    onClose={() => setContextMenu(null)}
                    onCaptureVideoFrame={(position) => {
                        if (contextMenu.type !== "node") return;
                        let currentSeconds: number | undefined;
                        if (position === "current") {
                            const liveVideo = containerRef.current?.querySelector<HTMLVideoElement>(`[data-node-id="${CSS.escape(contextMenu.nodeId)}"] video`);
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
                        contextMenuNode && contextIsImage
                            ? () => {
                                  imageLayerDecomposition.open(contextMenuNode);
                                  setContextMenu(null);
                              }
                            : undefined
                    }
                    decomposeLayersDisabledReason={contextIsImage ? contextDecomposeReason : undefined}
                    onOpenTextEditor={
                        contextMenuNode?.type === CanvasNodeType.Text
                            ? () => {
                                openTextEditor(contextMenuNode);
                                setContextMenu(null);
                            }
                            : undefined
                    }
                    onRegionEdit={
                        contextMenuNode?.type === CanvasNodeType.Image && contextMenuNode.metadata?.content
                            ? () => {
                                setRegionEditNodeId(contextMenuNode.id);
                                setContextMenu(null);
                            }
                            : undefined
                    }
                    onCopyImagePng={
                        contextMenuNode && contextHasImageContent
                            ? () => {
                                void extraTools.handleCopyNodeImagePng(contextMenuNode);
                                setContextMenu(null);
                            }
                            : undefined
                    }
                    onBatchDownloadMedia={
                        canBatchDownloadContext
                            ? () => {
                                void extraTools.handleBatchDownloadSelectionMedia(contextMenuNode);
                                setContextMenu(null);
                            }
                            : undefined
                    }
                    onCopyGenerationConfig={
                        contextMenuNode?.metadata && contextMenuNode.type !== CanvasNodeType.Group && contextMenuNode.type !== CanvasNodeType.Director
                            ? () => {
                                duplicateNode(contextMenuNode.id, true);
                                setContextMenu(null);
                            }
                            : undefined
                    }
                    onDuplicate={() => {
                        if (contextMenu.type !== "node") return;
                        duplicateNode(contextMenu.nodeId);
                        setContextMenu(null);
                    }}
                    onDelete={() => {
                        if (contextMenu.type === "node") {
                            if (!deleteNodes(new Set([contextMenu.nodeId]))) return;
                        } else {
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
            <input ref={imageInputRef} type="file" accept="image/*,video/*,audio/mpeg,audio/wav,audio/x-wav,.mp3,.wav" className="hidden" onChange={handleImageInputChange} />
        </>
    );
}
