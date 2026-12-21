"use client";

import { CanvasAssistantPanel } from "../../components/canvas-assistant-panel";
import type { CanvasPageModel } from "../canvas-page-model";

/** CanvasPageAssistant：页面视图拆分组件，依赖通过 CanvasPageModel 显式注入。 */
export function CanvasPageAssistant({ view }: { view: CanvasPageModel }) {
    const { state, nodeLayout, imports, agent, interactions } = view;
    const { assetInsertPositionRef, nodes, chatSessions, activeChatId, initialAgentRequest, setInitialAgentRequest, selectedNodeIds, agentReferenceNodeClick, setAssetPickerOpen, setAssetPickerTab, agentPanel, setAgentPanel, assistantMounted, setAssistantMounted, resolvedAgentConfig, projectId } = state;
    const { focusNode } = nodeLayout;
    const { handleUploadRequest, pasteAssistantImage } = imports;
    const { getCanvasAgentContext, executeCanvasAgentAction } = agent;
    const { handleAssistantSessionsChange, handleAgentConfigChange } = interactions;

    return (
        <>
            {assistantMounted ? (
                <CanvasAssistantPanel
                    canvasId={projectId}
                    nodes={nodes}
                    selectedNodeIds={selectedNodeIds}
                    referenceNodeClick={agentReferenceNodeClick}
                    sessions={chatSessions}
                    activeSessionId={activeChatId}
                    agentConfig={resolvedAgentConfig}
                    width={agentPanel.width}
                    onWidthChange={(width) => setAgentPanel((current) => ({ ...current, width }))}
                    onFocusNode={focusNode}
                    onSessionsChange={handleAssistantSessionsChange}
                    onAgentConfigChange={handleAgentConfigChange}
                    onPasteImage={pasteAssistantImage}
                    onOpenUpload={() => handleUploadRequest()}
                    onOpenAssets={() => {
                        assetInsertPositionRef.current = null;
                        setAssetPickerTab("my-assets");
                        setAssetPickerOpen(true);
                    }}
                    getAgentContext={getCanvasAgentContext}
                    onExecuteAction={executeCanvasAgentAction}
                    onCollapseStart={() =>
                        setAgentPanel((current) => ({ ...current, open: false }))
                    }
                    onCollapse={() => setAssistantMounted(false)}
                    initialRequest={initialAgentRequest}
                    onInitialRequestConsumed={() => setInitialAgentRequest(null)}
                />
            ) : null}
        </>
    );
}
