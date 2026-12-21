"use client";

import { useEffect, useState } from "react";
import { useParams } from "react-router";

import { CanvasRefreshShell } from "./canvas-page-shared";
import type { CanvasPageModel } from "./canvas-page-model";
import { useCanvasPageState } from "./hooks/use-canvas-page-state";
import { useCanvasNodeTasks } from "./hooks/use-canvas-node-tasks";
import { useCanvasHistory } from "./hooks/use-canvas-history";
import { useCanvasProjectRestore } from "./hooks/use-canvas-project-restore";
import { useCanvasRenderData } from "./hooks/use-canvas-render-data";
import { useCanvasViewport } from "./hooks/use-canvas-viewport";
import { useCanvasNodeActions } from "./hooks/use-canvas-node-actions";
import { useCanvasNodeLayoutActions } from "./hooks/use-canvas-node-layout-actions";
import { useCanvasDirectorReferenceActions } from "./hooks/use-canvas-director-reference-actions";
import { useCanvasImports } from "./hooks/use-canvas-imports";
import { useCanvasAudioTrim } from "./hooks/use-canvas-audio-trim";
import { useCanvasMediaActions } from "./hooks/use-canvas-media-actions";
import { useCanvasImageEditActions } from "./hooks/use-canvas-image-edit-actions";
import { useCanvasAgentAction } from "./hooks/use-canvas-agent-action";
import { useCanvasInteractions } from "./hooks/use-canvas-interactions";
import { CanvasPageStage } from "./components/canvas-page-stage";
import { CanvasPageOverlays } from "./components/canvas-page-overlays";
import { CanvasPageDialogs } from "./components/canvas-page-dialogs";
import { CanvasPageAssistant } from "./components/canvas-page-assistant";

/** 画布视图模型按领域显式装配：每个领域独立命名空间，不做跨域展平。 */
function buildCanvasPageModel(domains: CanvasPageModel): CanvasPageModel {
    return domains;
}

/** 画布页面入口：等待客户端挂载后按键渲染具体项目，避免 SSR/首帧闪烁。 */
export default function CanvasPage() {
    const params = useParams<{ id: string }>();
    const [mounted, setMounted] = useState(false);

    useEffect(() => {
        setMounted(true);
    }, []);

    if (!mounted) return <CanvasRefreshShell />;

    return <InfiniteCanvasPage key={params.id} projectId={params.id ?? ""} />;
}

/**
 * 画布主页面装配层：只负责按稳定顺序调用各职责 hook 并聚合视图模型，
 * 具体状态、副作用与 UI 分别位于 hooks/ 与 components/ 中。
 */
function InfiniteCanvasPage({ projectId }: { projectId: string }) {
    const page = useCanvasPageState(projectId);
    const nodeTasks = useCanvasNodeTasks(page);
    const history = useCanvasHistory(page);
    const projectRestore = useCanvasProjectRestore(page);
    const renderData = useCanvasRenderData(page);
    const viewport = useCanvasViewport(page);
    const nodeActions = useCanvasNodeActions(page, {
        cleanupCanvasFiles: history.cleanupCanvasFiles,
        getCanvasCenter: viewport.getCanvasCenter,
    });
    const nodeLayoutActions = useCanvasNodeLayoutActions(page, {
        toggleBatchExpanded: nodeActions.toggleBatchExpanded,
    });
    const directorReferenceActions = useCanvasDirectorReferenceActions(page, renderData);
    const imports = useCanvasImports(page, {
        viewport,
        createNode: nodeActions.createNode,
    });
    const audioTrim = useCanvasAudioTrim(page, {
        audioTrimNode: renderData.audioTrimNode,
        createAudioFileNode: imports.createAudioFileNode,
    });
    const mediaActions = useCanvasMediaActions(page);
    const imageEditActions = useCanvasImageEditActions(page);
    const agentAction = useCanvasAgentAction(page, {
        handleGenerateNode: nodeTasks.executeGeneration,
        getCanvasCenter: viewport.getCanvasCenter,
        deleteNodes: nodeActions.deleteNodes,
        deleteConnection: nodeActions.deleteConnection,
        createGroupFromSelection: nodeActions.createGroupFromSelection,
    });
    const interactions = useCanvasInteractions(page, {
        viewport,
        nodeActions,
        history,
        imports,
    });

    const view = buildCanvasPageModel({
        state: page,
        tasks: nodeTasks,
        history,
        projectRestore,
        renderData,
        viewport,
        nodeActions,
        nodeLayout: nodeLayoutActions,
        directorReference: directorReferenceActions,
        imports,
        audioTrim,
        mediaActions,
        imageEdit: imageEditActions,
        agent: agentAction,
        interactions,
    });

    if (!view.state.projectLoaded) return <CanvasRefreshShell />;

    return (
        <main
            className="flex h-full min-h-0 overflow-hidden"
            style={{ background: view.state.theme.canvas.background, color: view.state.theme.node.text }}
            onPointerDownCapture={(event) => {
                const panel = document.querySelector("[data-canvas-agent-panel]");
                const selection = window.getSelection();
                if (selection?.toString() && panel?.contains(selection.anchorNode) && !panel.contains(event.target as Node)) selection.removeAllRanges();
            }}
        >
            <section className="relative min-w-0 flex-1 overflow-hidden">
                <CanvasPageStage view={view} />
                <CanvasPageOverlays view={view} />
                <CanvasPageDialogs view={view} />
            </section>
            <CanvasPageAssistant view={view} />
        </main>
    );
}
