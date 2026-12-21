"use client";

import { CANVAS_GLASS_BACKDROP_CLASS, canvasGlassSurface } from "@/shared/lib/canvas-theme";
import { CanvasNodeType } from "@/shared/types/canvas";
import { CanvasCollaborationLayer } from "../../components/canvas-collaboration-layer";
import { CanvasActiveTaskPanel } from "../../components/canvas-active-task-panel";
import { CanvasFreeformEmptyState } from "../../components/canvas-freeform-empty-state";
import { CanvasDirector } from "../../components/canvas-director";
import { CanvasNodeHoverToolbar } from "../../components/canvas-node-hover-toolbar";
import { CanvasToolbar } from "../../components/canvas-toolbar";
import { CanvasZoomControls } from "../../components/canvas-zoom-controls";
import { CanvasMinimap } from "../../components/canvas-minimap";
import { CanvasNodeContextMenu } from "../../components/canvas-context-menu";
import { buildGenerationConfig } from "../../canvas-generation-task-sync";
import type { CanvasPageModel } from "../canvas-page-model";

/** CanvasPageOverlays：页面视图拆分组件，依赖通过 CanvasPageModel 显式注入。 */
export function CanvasPageOverlays({ view }: { view: CanvasPageModel }) {
    const { state, tasks, history, projectRestore, renderData, viewport: viewportDomain, nodeActions, nodeLayout, directorReference, imports, audioTrim, mediaActions, imageEdit, interactions } = view;
    const { containerRef, imageInputRef, assetInsertPositionRef, effectiveConfig, colorTheme, theme, nodes, viewport, setViewport, canvasTool, setCanvasTool, size, miniMapOpen, setMiniMapOpen, selectedNodeIds, contextMenu, setContextMenu, backgroundMode, setBackgroundMode, showImageInfo, setShowImageInfo, hideNodeConnections, setHideNodeConnections, setShortcutsOpen, setClearConfirmOpen, setAssetPickerOpen, setAssetPickerTab, pendingPanoramaImport, projectLoaded, nodeImageSettingsOpen, setDialogNodeId, setOpenDirectorNodeId, setInfoNodeId, setCropNodeId, setAudioTrimNodeId, setMaskEditNodeId, setMaskEditModel, setMaskEditChannelId, setSplitNodeId, setUpscaleNodeId, setSuperResolveNodeId, setAngleNodeId, setLayerDecomposeNodeId, setRegionEditNodeId, setPreviewNodeId, historyState, isNodeDragging, referencePickerNodeId, rotateImageNode, viewportRef, projectId, nodeCreatePosition } = state;
    const { executeRetry } = tasks;
    const { undoCanvas, redoCanvas } = history;
    const { canvasStorageScope } = projectRestore;
    const { activeTasksQuery, minimapNodes, toolbarNode, contextMenuNode, openDirectorNode, directorPanoramasByNodeId } = renderData;
    const { getCanvasCenter, fitCanvasContent, setZoomScale } = viewportDomain;
    const { createNode, deleteNodes, deleteConnection, duplicateNode } = nodeActions;
    const { autoArrangeCanvasNodes, toggleNodeFreeResize } = nodeLayout;
    const { handleDirectorProjectChange, handleDirectorPanoramaRemoved, handleDirectorCapturesSent, handleDirectorVideoSent, exitNodeReferenceSelection } = directorReference;
    const { finishPanoramaImport, handleUploadRequest, handleImageInputChange } = imports;
    const { extractAudio } = audioTrim;
    const { downloadNodeImage, captureVideoNodeFrame, uploadNodeMediaToCloud, uploadNodeImageToCloud, saveNodeAsset, createImageReversePromptNodes } = mediaActions;
    const { generateImageFromTextNode } = imageEdit;
    const { keepNodeToolbar, hideNodeToolbar } = interactions;
    const showEmptyCanvasHint = nodes.length === 0 && !referencePickerNodeId && !nodeCreatePosition;

    return (
        <>
            <CanvasCollaborationLayer
                key={`${canvasStorageScope}:${projectId}`}
                canvasId={projectId}
                enabled={projectLoaded}
                containerRef={containerRef}
                viewportRef={viewportRef}
            />
            <CanvasActiveTaskPanel tasks={activeTasksQuery.data || []} onHidden={() => void activeTasksQuery.refetch()} />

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

            {referencePickerNodeId ? <button type="button" className={`absolute left-1/2 top-4 z-[90] -translate-x-1/2 rounded-full border px-4 py-2 text-sm font-medium shadow-lg ${CANVAS_GLASS_BACKDROP_CLASS}`} style={{ ...canvasGlassSurface(colorTheme), color: theme.node.text }} onClick={exitNodeReferenceSelection}>从画布选择参考 · ESC 返回输入框</button> : null}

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
                node={isNodeDragging || nodeImageSettingsOpen ? null : toolbarNode}
                viewport={viewport}
                onKeep={keepNodeToolbar}
                onLeave={hideNodeToolbar}
                onInfo={(node) => setInfoNodeId(node.id)}
                onToggleDialog={(node) => setDialogNodeId((current) => (current === node.id ? null : node.id))}
                onGenerateImage={generateImageFromTextNode}
                onUpload={(node) => handleUploadRequest(node.id)}
                onExtractAudio={(node) => void extractAudio(node)}
                onTrimAudio={(node) => setAudioTrimNodeId(node.id)}
                onDownload={downloadNodeImage}
                onSaveAsset={(node) => void saveNodeAsset(node)}
                onUploadMediaToCloud={(node) => void uploadNodeMediaToCloud(node)}
                onUploadImageToCloud={(node) => void uploadNodeImageToCloud(node)}
                onMaskEdit={(node) => {
                    const nodeConfig = buildGenerationConfig(effectiveConfig, node, "image");
                    setMaskEditModel(nodeConfig.model);
                    setMaskEditChannelId(nodeConfig.imageChannelId || nodeConfig.activeChannelId || "");
                    setMaskEditNodeId(node.id);
                }}
                onCrop={(node) => setCropNodeId(node.id)}
                onSplit={(node) => setSplitNodeId(node.id)}
                onUpscale={(node) => setUpscaleNodeId(node.id)}
                onSuperResolve={(node) => setSuperResolveNodeId(node.id)}
                onAngle={(node) => setAngleNodeId(node.id)}
                onViewImage={(node) => setPreviewNodeId(node.id)}
                onReversePrompt={createImageReversePromptNodes}
                onRotateImage={(node, direction) => void rotateImageNode(node.id, direction)}
                onRetry={(node) => void executeRetry(node)}
                onToggleFreeResize={(node) => toggleNodeFreeResize(node.id)}
                onDelete={(node) => deleteNodes(new Set([node.id]))}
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
                onOpenShortcuts={() => setShortcutsOpen(true)}
            />

            {miniMapOpen ? (
                <CanvasMinimap
                    nodes={minimapNodes}
                    viewport={viewport}
                    viewportSize={size}
                    canvasContainerRef={containerRef}
                    onViewportPreviewChange={setViewport}
                    onViewportChange={(next) => {
                        setViewport(next);
                        setContextMenu(null);
                    }}
                />
            ) : null}

            {contextMenu ? (
                <CanvasNodeContextMenu
                    menu={contextMenu}
                    canCaptureVideoFrame={contextMenuNode?.type === CanvasNodeType.Video && Boolean(contextMenuNode.metadata?.content)}
                    onClose={() => setContextMenu(null)}
                    onCaptureVideoFrame={(position) => {
                        if (contextMenu.type !== "node") return;
                        void captureVideoNodeFrame(contextMenu.nodeId, position);
                    }}
                    onDecomposeLayers={
                        contextMenuNode?.type === CanvasNodeType.Image && contextMenuNode.metadata?.content
                            ? () => {
                                setLayerDecomposeNodeId(contextMenuNode.id);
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
                            deleteNodes(new Set([contextMenu.nodeId]));
                        } else {
                            deleteConnection(contextMenu.connectionId);
                        }
                        setContextMenu(null);
                    }}
                />
            ) : null}

            {pendingPanoramaImport ? (
                <div
                    className={`fixed left-1/2 top-1/2 z-[130] w-56 -translate-x-1/2 -translate-y-1/2 overflow-hidden rounded-lg border shadow-xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
                    style={canvasGlassSurface(colorTheme)}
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
