








import { isWorkflowProviderProtocol } from "@/shared/lib/model-channel";
import { catalogModelProtocol, type AiConfig } from "@/shared/lib/model-config-pure";





export function videoUsesWorkflowProvider(config: AiConfig, model = config.videoModel || config.model) {
    return isWorkflowProviderProtocol(catalogModelProtocol({ ...config, model, videoModel: model }, model, config.videoChannelId || config.activeChannelId));
}


export { GENERIC_REFERENCE_LIMITS, referenceLimitsFor, logStore, createResultFromLog } from "./video-history-base";
export type { ReferenceLimitSet } from "./video-history-base";
export { parseBackendVideoRequest, normalizeLogConfig, buildLog, buildVideoConfig, videoTaskChannelId, resolveVideoChannelId, normalizeCharacterOrientation, defaultKlingElementList, normalizeKlingElementList, normalizeKlingMultiPrompts, normalizeVideoCount, buildResumeVideoConfig, videoLogTaskId } from "./video-history-config";
export { videoLogRejectsDurableSuccess } from "./video-history-parse";
export { readStoredLogs, serializeLog, isSupportedAudioFile, filterAudioReferencesByDuration, moveListItem } from "./video-history-normalize";
export { replaceStoredVideoHistory, persistStoredVideoLogs, mergeVideoLogs, shouldSyncVideoLog, dedupeVideoLogs, mergeBackendVideoTasks, isClientVideoTaskId, videoTaskIdentityKeys, isLocalClientVideoTask, isLocalClientVideoLog, videoLogIdentityKeys, videoResultIdentityKeys, videoLogDeleteKeys, referenceUsedByGeneration, mediaReferenceUsedByGeneration, disposableLogStorageKeys, updateResultByLogId, mergePendingLogResults, sortVideoResults, sortVideoLogs, videoFromTaskResponse, isCompletedVideoTask, isFailedVideoTask, isTransientVideoPollError, isRecoverableBackendVideoTask } from "./video-history-merge";
