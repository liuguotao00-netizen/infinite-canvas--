import { describe, expect, test } from "vitest";

import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import type { VideoResponse } from "@/shared/api/video";
import type { GenerationLog } from "./video-workbench-types";
import { parseBackendVideoRequest } from "./video-history-config";
import { mergeBackendVideoTasks } from "./video-history-merge";

function buildDraftCatalog(): AiConfig {
    return {
        ...defaultConfig,
        model: "seedance-2.5",
        videoModel: "seedance-2.5",
        videoChannelId: "ch-sd25",
        activeChannelId: "ch-sd25",
        publicChannels: [
            {
                id: "ch-sd25",
                name: "Seedance 2.5",
                models: ["seedance-2.5"],
                modelCosts: [
                    {
                        model: "seedance-2.5",
                        capability: "video",
                        capabilityConfig: {
                            video: {
                                operations: ["text_to_video", "image_to_video"],
                                resolutions: ["480p", "720p", "1080p"],
                                ratios: ["16:9"],
                                duration: { values: [5] },
                                draft: {
                                    resolution: "480p",
                                    finalResolutions: ["720p", "1080p"],
                                    referenceOnly: true,
                                },
                            },
                        },
                    },
                ],
            },
        ],
    };
}

function makeDraftLog(overrides: Partial<GenerationLog> = {}): GenerationLog {
    return {
        id: "log-draft-1",
        createdAt: 1_700_000_000_000,
        title: "霓虹街景",
        prompt: "霓虹街景",
        time: "2026/12/28 10:00:00",
        model: "seedance-2.5",
        config: {
            activeChannelId: "ch-sd25",
            videoChannelId: "ch-sd25",
            model: "seedance-2.5",
            videoModel: "seedance-2.5",
            size: "16:9",
            vquality: "480p",
            videoSeconds: "5",
            videoMode: "draft",
            videoNegativePrompt: "",
            videoMultiShot: "false",
            videoShotType: "intelligence",
            videoMultiPrompt: [],
            videoElementList: [],
            videoGenerateAudio: "false",
            videoWatermark: "false",
            videoCharacterOrientation: "image",
        },
        references: [],
        firstFrame: null,
        lastFrame: null,
        videoReferences: [],
        audioReferences: [],
        durationMs: 2000,
        status: "生成中",
        taskBackend: "account",
        task: {
            id: "task-draft-1",
            sourceId: "log-draft-1",
            status: "running",
            model: "seedance-2.5",
            draft: true,
        },
        requestBody: JSON.stringify({
            mode: "video",
            prompt: "霓虹街景",
            config: { vquality: "480p", videoMode: "draft" },
            metadata: { videoDraft: true },
        }),
        ...overrides,
    };
}

describe("video-history-merge 刷新保留样片身份与升成片隔离", () => {
    test("后端任务带 inputJson 时，backendTaskToLog 还原 draft: true 与 videoMode: draft", () => {
        const backendTask: VideoResponse = {
            id: "task-draft-new",
            sourceId: "log-new",
            status: "running",
            model: "seedance-2.5",
            prompt: "雪山延时",
            inputJson: JSON.stringify({
                mode: "video",
                prompt: "雪山延时",
                config: { vquality: "480p", videoMode: "draft" },
                metadata: { videoDraft: true },
            }),
        };

        const merged = mergeBackendVideoTasks([], [backendTask], buildDraftCatalog());
        expect(merged).toHaveLength(1);
        expect(merged[0]?.task?.draft).toBe(true);
        expect(merged[0]?.config.videoMode).toBe("draft");
        expect(merged[0]?.prompt).toBe("雪山延时");
    });

    test("刷新同步返回精简 TaskSummary（无 inputJson、draft: undefined）时，绝不把本地已确认的 draft: true 擦除为 false", () => {
        const localLog = makeDraftLog();
        const slimBackendTask: VideoResponse = {
            id: "task-draft-1",
            sourceId: "log-draft-1",
            status: "running",
            progress: 55,
            model: "seedance-2.5",
        };

        const merged = mergeBackendVideoTasks([localLog], [slimBackendTask], buildDraftCatalog());
        expect(merged).toHaveLength(1);
        expect(merged[0]?.task?.draft).toBe(true);
        expect(merged[0]?.task?.progress).toBe(55);
        expect(merged[0]?.config.videoMode).toBe("draft");
        // 绝不原地污染入参 task 对象
        expect(slimBackendTask.draft).toBeUndefined();
    });

    test("升成片任务共享原样片 sourceId 时，绝不覆写已绑定原样片的旧日志且成片标记 draft: false", () => {
        const completedDraftLog = makeDraftLog({
            status: "成功",
            task: {
                id: "task-draft-1",
                sourceId: "log-draft-1",
                status: "succeeded",
                model: "seedance-2.5",
                draft: true,
            },
            video: {
                id: "task-draft-1",
                url: "https://cdn.example/draft.mp4",
                storageKey: "resource:draft-1",
                durationMs: 5000,
                width: 854,
                height: 480,
                bytes: 1024,
                mimeType: "video/mp4",
            },
        });
        const finalizeTask: VideoResponse = {
            id: "task-final-2",
            sourceId: "log-draft-1",
            status: "running",
            model: "seedance-2.5",
            draft: false,
            inputJson: JSON.stringify({
                mode: "video",
                config: { vquality: "1080p" },
                metadata: { videoDraftSourceTaskId: "task-draft-1" },
            }),
        };

        const merged = mergeBackendVideoTasks([completedDraftLog], [finalizeTask], buildDraftCatalog());
        expect(merged).toHaveLength(2);
        const draftEntry = merged.find((item) => item.task?.id === "task-draft-1");
        const finalEntry = merged.find((item) => item.task?.id === "task-final-2");
        expect(draftEntry?.task?.draft).toBe(true);
        expect(finalEntry?.task?.draft).toBe(false);
        expect(finalEntry?.config.videoMode).not.toBe("draft");
    });

    test("仅含已废弃 config.draft / input.draft 时不再被误识别为样片", () => {
        const legacyInputJson = JSON.stringify({
            mode: "video",
            draft: true,
            config: { draft: true, vquality: "480p" },
        });
        expect(parseBackendVideoRequest(legacyInputJson).draft).toBe(false);

        const legacyTask: VideoResponse = {
            id: "task-legacy-1",
            sourceId: "log-legacy",
            status: "running",
            model: "seedance-2.5",
            inputJson: legacyInputJson,
        };
        const merged = mergeBackendVideoTasks([], [legacyTask], buildDraftCatalog());
        expect(merged).toHaveLength(1);
        expect(merged[0]?.task?.draft).not.toBe(true);
        expect(merged[0]?.config.videoMode).not.toBe("draft");
    });
});
