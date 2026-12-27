import { useEffect } from "react";
import { AssetPickerModal } from "@/features/assets";
import { PromptSelectDialog } from "@/features/prompts";








import { VIDEO_POLL_INTERVAL_MS } from "@/shared/api/video";
import { ensureGenerationHistoryTombstonesLoaded } from "@/shared/lib/generation-history-tombstones";
import { useCopyText } from "@/shared/hooks/use-copy-text";
import { planVideoInput } from "@/shared/lib/video-input-plan";












import { moveListItem } from "@/features/workbench/services/generation-history/video-history";

import { WorkbenchPanel } from "./video-composer";
import { ResultsPanel } from "./video-gallery";



import { useVideoPageState, type VideoPageState } from "./use-video-page-state";
import { useVideoLogActions, type VideoLogActions } from "./use-video-log-actions";
import { useVideoReferenceActions, type VideoReferenceActions } from "./use-video-reference-actions";
import { useVideoGenerationActions, type VideoGenerationActions } from "./use-video-generation-actions";
import { useVideoResultActions, type VideoResultActions } from "./use-video-result-actions";
import { useVideoHistoryActions, type VideoHistoryActions } from "./use-video-history-actions";

type VideoPageView = VideoPageState & VideoLogActions & VideoReferenceActions & VideoGenerationActions & VideoResultActions & VideoHistoryActions;

/** 合并各动作域返回值并禁止同名键静默覆盖。 */
function mergeVideoViewParts(parts: object[]): VideoPageView {
    const merged: Record<string, unknown> = {};
    for (const part of parts) {
        for (const [key, value] of Object.entries(part)) {
            if (Object.prototype.hasOwnProperty.call(merged, key)) throw new Error(`视频工作台动作域字段重复：${key}`);
            merged[key] = value;
        }
    }
    return merged as VideoPageView;
}

/**
 * 视频工作台页面入口：组合状态、日志持久化、参考素材、生成任务、结果操作与轮询恢复 Hook，
 * 仅保留必要的副作用编排与界面渲染。
 */
export default function VideoPage() {
    const copyText = useCopyText();
    const state = useVideoPageState();
    const logActions = useVideoLogActions(state);
    const refActions = useVideoReferenceActions(state);
    const generationActions = useVideoGenerationActions({ state, logActions });
    const resultActions = useVideoResultActions({ state, logActions, refActions });
    const historyActions = useVideoHistoryActions({ state, logActions, generationActions, resultActions });
    const view = mergeVideoViewParts([state, logActions, refActions, generationActions, resultActions, historyActions]);
    const { fileInputRef, elementFileInputRef, firstFrameInputRef, lastFrameInputRef, videoConfig, updateVideoConfig, openConfigDialog, token, userId, isUserReady, prompt, setPrompt, results, logs, running, promptDialogOpen, setPromptDialogOpen, assetPickerOpen, setAssetPickerOpen, elementUploadIndex, now, setNow, selectedLogIds, setSelectedLogIds, previewLog, taskCount, setTaskCount, historySyncRef, logsRef, effectiveConfigRef, model, referenceLimits, canGenerate, pendingCount, hasPendingLogs, hasPendingTasks, references, setReferences, firstFrame, lastFrame, videoReferences, setVideoReferences, audioReferences, setAudioReferences, addReferences, uploadFrameReference, removeReference, removeFrameReference, removeVideoReference, removeAudioReference, createSession, deleteSelectedLogs, refreshLogs, syncBackendVideoTasks, loadAccountVideoHistory, openAssetPicker, addElementReferences, generate, stopVideoTask, previewGenerationResult, downloadVideo, saveResultToAssets, insertPickedAsset, restorePendingLogResults, pollPendingLogsOnce, retryResult, previewGenerationLog, retryGenerationLog } = view;
    const changeOperation = (operation: string) => {
        const nextPlan = planVideoInput({ ...videoConfig, videoMode: operation }, model, { references, firstFrame, lastFrame, videoReferences, audioReferences });
        if (nextPlan.unusedMessage) state.message.warning(nextPlan.unusedMessage);
        updateVideoConfig("videoMode", operation);
    };
    useEffect(() => {
        if (!pendingCount && !hasPendingLogs) return;
        const timer = window.setInterval(() => setNow(Date.now()), 1000);
        return () => window.clearInterval(timer);
    }, [pendingCount, hasPendingLogs]);

    useEffect(() => {
        logsRef.current = logs;
    }, [logs]);

    useEffect(() => {
        if (!hasPendingTasks) return;
        const controller = new AbortController();
        const context = { token: token || "", signal: controller.signal };
        // 首次进入 pending 立即轮询一次，之后按固定间隔继续。
        pollPendingLogsOnce(logsRef.current, context);
        const timer = window.setInterval(() => {
            pollPendingLogsOnce(logsRef.current, context);
        }, VIDEO_POLL_INTERVAL_MS);
        return () => {
            controller.abort();
            window.clearInterval(timer);
        };
    }, [hasPendingTasks, token, userId]);

    useEffect(() => {
        effectiveConfigRef.current = videoConfig;
    }, [videoConfig]);

    useEffect(() => {
        restorePendingLogResults(logs);
    }, [logs]);

    useEffect(() => {
        if (!isUserReady) return;
        historySyncRef.current = ensureGenerationHistoryTombstonesLoaded().then(() => (token ? loadAccountVideoHistory() : refreshLogs())).then((items) => syncBackendVideoTasks(items)).catch(() => undefined);
    }, [isUserReady, token]);


    return (
        <div className="flex h-full flex-col overflow-hidden bg-background text-foreground [&_.ant-btn]:!rounded-md">
            <main className="grid min-h-0 flex-1 grid-cols-1 gap-4 overflow-y-auto p-4 lg:grid-cols-[420px_minmax(0,1fr)] lg:overflow-hidden xl:grid-cols-[460px_minmax(0,1fr)]">
                <WorkbenchPanel
                    prompt={prompt}
                    references={references}
                    firstFrame={firstFrame}
                    lastFrame={lastFrame}
                    videoReferences={videoReferences}
                    audioReferences={audioReferences}
                    config={videoConfig}
                    model={model}
                    canGenerate={canGenerate}
                    running={running}
                    pendingCount={pendingCount}
                    taskCount={taskCount}
                    onTaskCountChange={setTaskCount}
                    updateConfig={updateVideoConfig}
                    openConfigDialog={openConfigDialog}
                    onPromptChange={setPrompt}
                    onOpenPromptLibrary={() => setPromptDialogOpen(true)}
                    onOpenAssetPicker={openAssetPicker}
                    onOperationChange={changeOperation}
                    onUploadReferences={() => fileInputRef.current?.click()}
                    onUploadFrame={(slot) => (slot === "first" ? firstFrameInputRef.current?.click() : lastFrameInputRef.current?.click())}
                    onRemoveFrame={(slot) => void removeFrameReference(slot)}
                    onRemoveReference={(id) => void removeReference(id)}
                    onMoveReference={(index, offset) => setReferences((value) => moveListItem(value, index, offset))}
                    onRemoveVideoReference={(id) => void removeVideoReference(id)}
                    onMoveVideoReference={(index, offset) => setVideoReferences((value) => moveListItem(value, index, offset))}
                    onRemoveAudioReference={(id) => void removeAudioReference(id)}
                    onMoveAudioReference={(index, offset) => setAudioReferences((value) => moveListItem(value, index, offset))}
                    onGenerate={() => void generate()}
                />
                <ResultsPanel
                    results={results}
                    logs={logs}
                    pendingCount={pendingCount}
                    now={now}
                    selectedLogIds={selectedLogIds}
                    activeLogId={previewLog?.id}
                    onSelectedLogIdsChange={setSelectedLogIds}
                    onCreateSession={createSession}
                    onDeleteSelected={() => void deleteSelectedLogs()}
                    onDeleteLog={(log) => {
                        setSelectedLogIds([log.id]);
                        void deleteSelectedLogs([log.id]);
                    }}
                    onPreviewLog={previewGenerationLog}
                    onRetryLog={retryGenerationLog}
                    onPreviewResult={previewGenerationResult}
                    onRetryResult={retryResult}
                    onStopResult={(result) => void stopVideoTask(result.taskLogId || result.id)}
                    onCopyPrompt={(value) => copyText(value, "提示词已复制")}
                    onDownload={downloadVideo}
                    onSaveAsset={saveResultToAssets}
                />
            </main>
            <input
                ref={fileInputRef}
                type="file"
                accept={[referenceLimits.images ? "image/*" : "", referenceLimits.videos ? "video/mp4,video/quicktime" : "", referenceLimits.audios ? "audio/mpeg,audio/wav,audio/x-wav,.mp3,.wav" : ""].filter(Boolean).join(",") || ".none"}
                multiple
                className="hidden"
                onChange={(event) => {
                    void addReferences(event.target.files);
                    event.target.value = "";
                }}
            />
            <input
                ref={elementFileInputRef}
                type="file"
                accept="image/*,video/mp4,video/quicktime,audio/mpeg,audio/wav,audio/x-wav,.mp3,.wav"
                multiple
                className="hidden"
                onChange={(event) => {
                    void addElementReferences(elementUploadIndex, event.target.files);
                    event.target.value = "";
                }}
            />
            <input
                ref={firstFrameInputRef}
                type="file"
                accept="image/*"
                className="hidden"
                onChange={(event) => {
                    void uploadFrameReference("first", event.target.files);
                    event.target.value = "";
                }}
            />
            <input
                ref={lastFrameInputRef}
                type="file"
                accept="image/*"
                className="hidden"
                onChange={(event) => {
                    void uploadFrameReference("last", event.target.files);
                    event.target.value = "";
                }}
            />
            <PromptSelectDialog open={promptDialogOpen} onOpenChange={setPromptDialogOpen} onSelect={setPrompt} />
            <AssetPickerModal open={assetPickerOpen} defaultTab="my-assets" onInsert={(payload) => void insertPickedAsset(payload)} onClose={() => setAssetPickerOpen(false)} />
        </div>
    );
}
