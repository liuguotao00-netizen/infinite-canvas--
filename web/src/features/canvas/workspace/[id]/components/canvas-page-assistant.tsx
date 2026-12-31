import { CanvasBridgeConnectorPill } from "@/features/bridge";
import { CanvasAssistantPanel } from "../../components/canvas-assistant-panel";
import type { CanvasPageModel } from "../canvas-page-model";

/** CanvasPageAssistant（L4 组合根）：装配画布助手面板并注入 `<CanvasBridgeConnectorPill />` 底栏插槽。 */
export function CanvasPageAssistant({ view }: { view: CanvasPageModel }) {
    const { state, nodeLayout, imports, interactions, extraTools } = view;
    const {
        assetInsertPositionRef,
        nodes,
        connections,
        chatSessions,
        activeChatId,
        initialAgentRequest,
        setInitialAgentRequest,
        selectedNodeIds,
        agentReferenceNodeClick,
        setAssetPickerOpen,
        setAssetPickerTab,
        agentPanel,
        setAgentPanel,
        assistantMounted,
        setAssistantMounted,
        resolvedAgentConfig,
        projectId,
        isDraftProject,
    } = state;
    const { focusNode, focusNodes } = nodeLayout;
    const { handleUploadRequest, pasteAssistantImage } = imports;
    const { handleAssistantSessionsChange, handleAgentConfigChange } = interactions;

    if (extraTools.focusMode) return null;

    return (
        <>
            {assistantMounted ? (
                <CanvasAssistantPanel
                    canvasId={projectId}
                    isDraftProject={isDraftProject}
                    nodes={nodes}
                    connections={connections}
                    selectedNodeIds={selectedNodeIds}
                    referenceNodeClick={agentReferenceNodeClick}
                    sessions={chatSessions}
                    activeSessionId={activeChatId}
                    agentConfig={resolvedAgentConfig}
                    width={agentPanel.width}
                    onWidthChange={(width) => setAgentPanel((current) => ({ ...current, width }))}
                    onFocusNode={focusNode}
                    onFocusNodes={focusNodes}
                    onSessionsChange={handleAssistantSessionsChange}
                    onAgentConfigChange={handleAgentConfigChange}
                    onPasteImage={pasteAssistantImage}
                    onOpenUpload={() => handleUploadRequest()}
                    onOpenAssets={() => {
                        assetInsertPositionRef.current = null;
                        setAssetPickerTab("my-assets");
                        setAssetPickerOpen(true);
                    }}
                    onCollapseStart={() => setAgentPanel((current) => ({ ...current, open: false }))}
                    onCollapse={() => setAssistantMounted(false)}
                    initialRequest={initialAgentRequest}
                    onInitialRequestConsumed={() => setInitialAgentRequest(null)}
                    bridgeControl={<CanvasBridgeConnectorPill />}
                />
            ) : null}
        </>
    );
}
