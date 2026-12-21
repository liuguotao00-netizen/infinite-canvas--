"use client";

import { CanvasTopBar } from "../../components/canvas-top-bar";
import { CanvasShareModal } from "../../components/canvas-share-modal";
import { CanvasFloatingNav } from "../../components/canvas-floating-nav";
import { CanvasSidePanel } from "../../components/canvas-side-panel";
import { InfiniteCanvas } from "../../components/mfncanvas";
import { CanvasGestureRenderWindow } from "../../components/canvas-gesture-render-window";
import { CanvasWorldLayers } from "../../components/canvas-world-layers";
import { CanvasConfigComposer } from "../../components/canvas-config-composer";
import { CanvasNodeReferenceBar } from "../../components/canvas-node-reference-bar";
import { CanvasNodePromptPanel } from "../../components/canvas-node-prompt-panel";
import { CanvasDirectorNodePanel } from "../../components/canvas-director-node-panel";
import { CanvasConfigNodePanel } from "../../components/canvas-config-node-panel";
import { ConnectionCreateMenu, NodeCreateMenu } from "../../components/canvas-node-create-menus";
import { saveRemoteUserDataNow } from "@/shared/runtime-bridge";
import { CanvasNodeType } from "@/shared/types/canvas";
import { filterCanvasDisplayConnections } from "../../utils/canvas-connection-visibility";
import { getInputSummary } from "../../utils/canvas-node-helpers";
import { catalogVideoCapability, videoSupportsDraftFinalize } from "@/shared/lib/catalog-capability";
import { NODE_STATUS_LOADING, NODE_STATUS_SUCCESS } from "../canvas-page-shared";
import type { CanvasPageModel } from "../canvas-page-model";

/** CanvasPageStage：页面视图拆分组件，依赖通过 CanvasPageModel 显式注入。 */
export function CanvasPageStage({ view }: { view: CanvasPageModel }) {
    const { state, tasks, history, renderData, viewport: viewportDomain, nodeActions, nodeLayout, directorReference, imports, interactions } = view;
    const { navigate, containerRef, assetInsertPositionRef, draggedAssetPayloadRef, nodeDraggingRef, effectiveConfig, currentProject, theme, nodesRef, shareOpen, setShareOpen, nodes, viewport, setViewport, canvasTool, size, selectedNodeIds, setSelectedNodeIds, selectedConnectionId, setSelectedConnectionId, hoveredNodeId, setHoveredNodeId, connectingParams, connectionTargetNodeId, pendingConnectionCreate, mouseWorld, selectionBox, setContextMenu, nodeCreatePosition, setNodeCreatePosition, runningNodeId, backgroundMode, showImageInfo, hideNodeConnections, sidePanel, setSidePanel, sidePanelTab, shortcutsOpen, setShortcutsOpen, setAssetPickerOpen, setAssetPickerTab, setToolbarNodeId, setNodeImageSettingsOpen, dialogNodeId, setDialogNodeId, setOpenDirectorNodeId, setPreviewNodeId, setMediaVersionNodeId, agentPanel, setAgentPanel, setAssistantMounted, titleEditing, setTitleEditing, titleDraft, setTitleDraft, historyState, collapsingBatchIds, openingBatchIds, dropTargetGroupId, alignmentGuides, referencePickerNodeId, canvasNow, projectId } = state;
    const { handleStopNode, executeGeneration, executeRetry } = tasks;
    const { undoCanvas, redoCanvas } = history;
    const { visibleNodes, visibleNodeIds, nodeRenderLODById, queryGesturePreview, nodeById, activeNodeId, batchChildCountById, groupChildCountById, batchMotionById, relatedHighlight, visibleConnections, configInputsById, mentionReferencesByNodeId, mediaReferencePanel, connectedNodesByNodeId, referenceConnectedNodeIds, videoFrameOptionsByNodeId, videoResourceOptionsByNodeId } = renderData;
    const { toggleSidePanelTab } = viewportDomain;
    const { cancelPendingConnectionCreate, createNode, deselectCanvas, toggleBatchExpanded, setBatchPrimary, handleNodeContentChange, handleNodeTitleChange, handleNodePromptChange, handleConfigNodeChange } = nodeActions;
    const { handleNodeResize, focusNode } = nodeLayout;
    const { disconnectNodeReference, moveNodeReference, startNodeReferenceSelection, selectNodeReference } = directorReference;
    const { handleUploadRequest, handleDrop, handleAssetInsert } = imports;
    const { createConnectedNode, createAndOpenProject, deleteCurrentProject, handleCanvasMouseDown, handleNodeMouseDown, handleConnectStart, startTitleEditing, finishTitleEditing, handleCanvasContextMenu, handleCanvasDoubleClick } = interactions;

    return (
        <>
            <CanvasTopBar
                projectId={projectId}
                title={currentProject?.title || "未命名画布"}
                titleDraft={titleDraft}
                isTitleEditing={titleEditing}
                onTitleDraftChange={setTitleDraft}
                onStartTitleEditing={startTitleEditing}
                onFinishTitleEditing={finishTitleEditing}
                onCancelTitleEditing={() => setTitleEditing(false)}
                canUndo={historyState.canUndo}
                canRedo={historyState.canRedo}
                onHome={() => navigate("/")}
                onProjects={() => navigate("/canvas")}
                onCreateProject={createAndOpenProject}
                onDeleteProject={deleteCurrentProject}
                onImportImage={() => handleUploadRequest()}
                onUndo={undoCanvas}
                onRedo={redoCanvas}
                shortcutsOpen={shortcutsOpen}
                onShortcutsOpenChange={setShortcutsOpen}
                assistantCollapsed={!agentPanel.open}
                onExpandAssistant={() => {
                    setAssistantMounted(true);
                    setAgentPanel((current) => ({ ...current, open: true }));
                }}
                onShare={() => setShareOpen(true)}
            />
            <CanvasShareModal
                projectId={projectId}
                open={shareOpen}
                onClose={() => setShareOpen(false)}
                beforeCreate={async () => {
                    await saveRemoteUserDataNow([projectId]);
                }}
            />
            <CanvasFloatingNav activeTab={sidePanelTab} panelOpen={sidePanel.open} onSelectTab={toggleSidePanelTab} />

            <CanvasSidePanel
                nodes={nodes}
                selectedNodeIds={selectedNodeIds}
                open={sidePanel.open}
                tab={sidePanelTab}
                width={sidePanel.width}
                onWidthChange={(width) => setSidePanel((current) => ({ ...current, width }))}
                onFocusNode={focusNode}
                onAssetDragStart={(payload) => {
                    draggedAssetPayloadRef.current = payload;
                }}
                onAssetDragEnd={() => {
                    window.setTimeout(() => {
                        draggedAssetPayloadRef.current = null;
                    }, 0);
                }}
                onInsertAsset={handleAssetInsert}
            />

            <InfiniteCanvas
                containerRef={containerRef}
                viewport={viewport}
                tool={canvasTool}
                backgroundMode={backgroundMode}
                alignmentGuides={alignmentGuides}
                onViewportChange={(next) => {
                    setViewport(next);
                    setContextMenu(null);
                }}
                onCanvasMouseDown={(event) => {
                    if (!referencePickerNodeId) handleCanvasMouseDown(event);
                }}
                onCanvasDeselect={referencePickerNodeId ? undefined : deselectCanvas}
                onCanvasDoubleClick={handleCanvasDoubleClick}
                onContextMenu={handleCanvasContextMenu}
                onDrop={handleDrop}
            >
                <CanvasGestureRenderWindow
                    containerRef={containerRef}
                    viewport={viewport}
                    size={size}
                    query={queryGesturePreview}
                    connections={visibleConnections}
                    filterConnections={(items) =>
                        filterCanvasDisplayConnections(items, {
                            enabled: hideNodeConnections,
                            hoveredNodeId,
                            selectedNodeIds,
                            activeNodeId,
                            selectedConnectionId,
                        })
                    }
                >
                    {(gestureNodes, gestureConnections) => (
                <CanvasWorldLayers
                    nodes={nodes}
                    visibleNodes={visibleNodes}
                    visibleNodeIds={visibleNodeIds}
                    visibleConnections={gestureConnections}
                    gestureNodes={gestureNodes}
                    nodeById={nodeById}
                    nodeRenderLODById={nodeRenderLODById}
                    viewportScale={viewport.k}
                    selectedNodeIds={selectedNodeIds}
                    relatedNodeIds={relatedHighlight.nodeIds}
                    relatedConnectionIds={relatedHighlight.connectionIds}
                    activeNodeId={activeNodeId}
                    selectedConnectionId={selectedConnectionId}
                    connectionTargetNodeId={connectionTargetNodeId}
                    connectingParams={connectingParams}
                    mouseWorld={mouseWorld}
                    referencePickerNodeId={referencePickerNodeId}
                    referenceConnectedNodeIds={referenceConnectedNodeIds}
                    dialogNodeId={dialogNodeId}
                    selectionBoxActive={Boolean(selectionBox)}
                    batchChildCountById={batchChildCountById}
                    groupChildCountById={groupChildCountById}
                    dropTargetGroupId={dropTargetGroupId}
                    collapsingBatchIds={collapsingBatchIds}
                    openingBatchIds={openingBatchIds}
                    batchMotionById={batchMotionById}
                    showImageInfo={showImageInfo}
                    mentionReferencesByNodeId={mentionReferencesByNodeId}
                    canvasNow={canvasNow}
                    nodeDragging={nodeDraggingRef.current}
                    renderPanel={(panelNode) =>
                        panelNode.type === CanvasNodeType.Config ? (
                            <CanvasConfigComposer
                                value={panelNode.metadata?.composerContent ?? ""}
                                inputs={configInputsById.get(panelNode.id) || []}
                                onChange={(composerContent) => handleConfigNodeChange(panelNode.id, { composerContent })}
                                onClose={() => setDialogNodeId(null)}
                            >
                                <CanvasNodeReferenceBar
                                    nodeId={panelNode.id}
                                    connectedNodes={mediaReferencePanel?.connected ?? connectedNodesByNodeId.get(panelNode.id) ?? []}
                                    onDisconnect={disconnectNodeReference}
                                    onStartSelection={startNodeReferenceSelection}
                                    movableIds={mediaReferencePanel?.movableIds}
                                    onMove={moveNodeReference}
                                />
                            </CanvasConfigComposer>
                        ) : panelNode.type === CanvasNodeType.Director ? null : (
                            <CanvasNodePromptPanel
                                node={panelNode}
                                isRunning={runningNodeId === panelNode.id}
                                mentionReferences={mediaReferencePanel?.mentions ?? mentionReferencesByNodeId.get(panelNode.id) ?? []}
                                connectedNodes={mediaReferencePanel?.connected ?? connectedNodesByNodeId.get(panelNode.id) ?? []}
                                movableReferenceIds={mediaReferencePanel?.movableIds}
                                onMoveReference={moveNodeReference}
                                videoFrameOptions={videoFrameOptionsByNodeId.get(panelNode.id) || []}
                                videoResourceOptions={videoResourceOptionsByNodeId.get(panelNode.id) || []}
                                onPromptChange={handleNodePromptChange}
                                onConfigChange={handleConfigNodeChange}
                                onGenerate={(nodeId, mode, prompt) => {
                                    if (panelNode.metadata?.status === "stopped" && !prompt.trim()) void executeRetry(panelNode);
                                    else void executeGeneration(nodeId, mode, prompt);
                                }}
                                onStop={handleStopNode}
                                onDisconnectReference={disconnectNodeReference}
                                onStartReferenceSelection={startNodeReferenceSelection}
                                onImageSettingsOpenChange={(open) => {
                                    setNodeImageSettingsOpen(open);
                                    if (open) setToolbarNodeId(null);
                                }}
                                onClose={() => setDialogNodeId(null)}
                            />
                        )
                    }
                    renderNodeContent={(contentNode) =>
                        contentNode.type === CanvasNodeType.Director ? (
                            <CanvasDirectorNodePanel onOpen={() => setOpenDirectorNodeId(contentNode.id)} />
                        ) : (
                            <CanvasConfigNodePanel
                                node={contentNode}
                                isRunning={runningNodeId === contentNode.id}
                                inputSummary={getInputSummary(configInputsById.get(contentNode.id) || [])}
                                videoFrameOptions={videoFrameOptionsByNodeId.get(contentNode.id) || []}
                                videoResourceOptions={videoResourceOptionsByNodeId.get(contentNode.id) || []}
                                onConfigChange={handleConfigNodeChange}
                                onComposerToggle={() => setDialogNodeId((current) => (current === contentNode.id ? null : contentNode.id))}
                                onGenerate={(nodeId) => {
                                    const target = nodesRef.current.find((item) => item.id === nodeId);
                                    void executeGeneration(nodeId, target?.metadata?.generationMode || "image", target?.metadata?.composerContent ?? "");
                                }}
                            />
                        )
                    }
                    onSelectConnection={(connectionId) => {
                        setSelectedConnectionId(connectionId);
                        setSelectedNodeIds(new Set());
                        setToolbarNodeId(null);
                        setContextMenu(null);
                    }}
                    onConnectionContextMenu={(event, connection) => {
                        setSelectedConnectionId(connection.id);
                        setSelectedNodeIds(new Set());
                        setToolbarNodeId(null);
                        setContextMenu({ type: "connection", x: event.clientX, y: event.clientY, connectionId: connection.id });
                    }}
                    onNodeMouseDown={handleNodeMouseDown}
                    onNodeHoverStart={setHoveredNodeId}
                    onNodeHoverEnd={(nodeId) => {
                        setHoveredNodeId((current) => (current === nodeId ? null : current));
                    }}
                    onConnectStart={handleConnectStart}
                    onNodeResize={handleNodeResize}
                    onNodeContentChange={handleNodeContentChange}
                    onNodeTitleChange={handleNodeTitleChange}
                    onToggleBatch={toggleBatchExpanded}
                    onSetBatchPrimary={setBatchPrimary}
                    onRetryNode={(node) => void executeRetry(node)}
                    onUploadNode={(node) => handleUploadRequest(node.id)}
                    convertDraftForNode={(node) =>
                        node.type === CanvasNodeType.Video && node.metadata?.videoDraft && videoSupportsDraftFinalize(catalogVideoCapability(effectiveConfig, node.metadata.model || effectiveConfig.videoModel || effectiveConfig.model, node.metadata.channelId || effectiveConfig.videoChannelId)) && node.metadata?.status === NODE_STATUS_SUCCESS && node.metadata?.videoDraftSourceTaskId
                            ? (draftNode) => executeGeneration(draftNode.id, "video", draftNode.metadata?.composerContent || "", draftNode.metadata?.videoDraftSourceTaskId)
                            : undefined
                    }
                    isConvertingDraft={(node) => Boolean(node.metadata?.videoDraft && node.metadata.videoDraftSourceTaskId && nodes.some((item) => item.type === CanvasNodeType.Video && !item.metadata?.videoDraft && item.metadata?.videoDraftSourceTaskId === node.metadata?.videoDraftSourceTaskId && (item.metadata?.status === NODE_STATUS_LOADING || item.metadata?.status === "stopping")))}
                    onViewImage={(node) => setPreviewNodeId(node.id)}
                    onOpenMediaVersions={(node) => setMediaVersionNodeId(node.id)}
                    onSelectReference={selectNodeReference}
                    onNodeContextMenu={(event, id) => {
                        event.preventDefault();
                        event.stopPropagation();
                        setContextMenu({ type: "node", x: event.clientX, y: event.clientY, nodeId: id });
                    }}
                />
                    )}
                </CanvasGestureRenderWindow>

                {selectionBox ? (
                    <svg
                        className="pointer-events-none absolute z-[100] overflow-visible"
                        style={{
                            left: Math.min(selectionBox.startWorldX, selectionBox.currentWorldX),
                            top: Math.min(selectionBox.startWorldY, selectionBox.currentWorldY),
                            width: Math.abs(selectionBox.currentWorldX - selectionBox.startWorldX),
                            height: Math.abs(selectionBox.currentWorldY - selectionBox.startWorldY),
                        }}
                    >
                        <rect width="100%" height="100%" fill={theme.canvas.selectionFill} stroke={theme.canvas.selectionStroke} strokeWidth={1.5 / viewport.k} strokeDasharray={`${10 / viewport.k} ${6 / viewport.k}`} />
                    </svg>
                ) : null}
                {pendingConnectionCreate ? <ConnectionCreateMenu pending={pendingConnectionCreate} onCreate={(type) => createConnectedNode(type, pendingConnectionCreate)} onClose={cancelPendingConnectionCreate} /> : null}
                {nodeCreatePosition ? (
                    <NodeCreateMenu
                        position={nodeCreatePosition}
                        onCreate={(type) => {
                            createNode(type, nodeCreatePosition);
                            setNodeCreatePosition(null);
                        }}
                        onUpload={() => {
                            handleUploadRequest(undefined, nodeCreatePosition);
                            setNodeCreatePosition(null);
                        }}
                        onOpenAssetLibrary={() => {
                            assetInsertPositionRef.current = nodeCreatePosition;
                            setNodeCreatePosition(null);
                            setAssetPickerTab("library");
                            setAssetPickerOpen(true);
                        }}
                        onClose={() => setNodeCreatePosition(null)}
                    />
                ) : null}
            </InfiniteCanvas>
        </>
    );
}
