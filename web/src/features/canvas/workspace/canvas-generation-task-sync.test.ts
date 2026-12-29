import { describe, expect, test } from "vitest";

import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { stringifyGenerationResultJson } from "@/shared/api/generation-task/generation-task";
import {
    applyCanvasVideoTaskUpdate,
    restoreVideoDraftAfterUpgradeFailure,
} from "./canvas-generation-task-sync";

function draftCatalog(): AiConfig {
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
                                draft: { resolution: "480p", finalResolutions: ["720p", "1080p"], referenceOnly: true },
                            },
                        },
                    },
                ],
            },
        ],
    };
}

function succeededVideoTask(id: string, url: string, storageKey: string, extra: Record<string, unknown> = {}) {
    return {
        id,
        status: "succeeded",
        model: "seedance-2.5",
        url,
        storageKey,
        resultJson: stringifyGenerationResultJson({
            mode: "video",
            media: [{ mediaType: "video", dataUrl: url, storageKey, width: 1920, height: 1080, durationMs: 5000 }],
        }),
        ...extra,
    };
}

describe("canvas-generation-task-sync 单源视频样片状态机与回滚", () => {
    test("样片创建完成 -> draft_ready；原地升成片完成 -> final_ready 且写入 mediaVersions 的成片快照无 draft 残留", () => {
        const config = draftCatalog();
        const creatingDraftNode: CanvasNodeData = {
            id: "vid-1",
            type: CanvasNodeType.Video,
            title: "镜头 1",
            position: { x: 0, y: 0 },
            width: 320,
            height: 180,
            metadata: {
                status: "loading",
                model: "seedance-2.5",
                channelId: "ch-sd25",
                mode: "draft",
                vquality: "480p",
                clientTaskId: "client-draft-1",
                taskId: "client-draft-1",
                videoDraft: true,
                videoDraftStage: "draft_generating",
                videoDraftReferenceOnly: true,
            },
        };

        const afterDraft = applyCanvasVideoTaskUpdate(
            [creatingDraftNode],
            "vid-1",
            succeededVideoTask("server-draft-1", "https://cdn.example/draft.mp4", "resource:draft-1", { draft: true }),
            config,
            Date.now() - 1000,
            { width: 320, height: 180 },
            "client-draft-1",
        );
        const draftReadyNode = afterDraft[0]!;
        expect(draftReadyNode.metadata?.status).toBe("success");
        expect(draftReadyNode.metadata?.videoDraft).toBe(true);
        expect(draftReadyNode.metadata?.videoDraftStage).toBe("draft_ready");
        expect(draftReadyNode.metadata?.videoDraftSourceTaskId).toBe("server-draft-1");
        expect(draftReadyNode.metadata?.mediaVersions).toHaveLength(1);

        // 模拟进入原地升成片阶段
        const upgradingNode: CanvasNodeData = {
            ...draftReadyNode,
            metadata: {
                ...draftReadyNode.metadata,
                status: "loading",
                clientTaskId: "client-final-1",
                taskId: "client-final-1",
                content: undefined,
                storageKey: "",
                vquality: "1080p",
                mode: "draft", // 即便旧 mode 尚未清空，单源终态也必须先净化再登记版本
                videoDraft: false,
                videoDraftStage: "final_generating",
                videoDraftSourceTaskId: "server-draft-1",
                videoDraftResolution: "1080p",
            },
        };

        const afterFinal = applyCanvasVideoTaskUpdate(
            [upgradingNode],
            "vid-1",
            succeededVideoTask("server-final-1", "https://cdn.example/final-1080p.mp4", "resource:final-1", { draft: false }),
            { ...config, vquality: "1080p", videoMode: "" },
            Date.now() - 2000,
            { width: 320, height: 180 },
            "client-final-1",
        );
        const finalNode = afterFinal[0]!;
        expect(finalNode.metadata?.status).toBe("success");
        expect(finalNode.metadata?.videoDraft).toBe(false);
        expect(finalNode.metadata?.videoDraftStage).toBe("final_ready");
        expect(finalNode.metadata?.videoDraftSourceTaskId).toBeUndefined();
        expect(finalNode.metadata?.videoDraftResolution).toBe("1080p");
        expect(finalNode.metadata?.videoDraftReferenceOnly).toBeUndefined();
        expect(finalNode.metadata?.mode).toBeUndefined();
        expect(finalNode.metadata?.mediaVersions).toHaveLength(2);
        const committedFinalVersion = finalNode.metadata?.mediaVersions?.[1];
        expect(committedFinalVersion?.media.storageKey).toBe("resource:final-1");
        expect(committedFinalVersion?.generation?.mode).toBeUndefined();
        expect(committedFinalVersion?.generation?.vquality).toBe("1080p");
    });

    test("原地升成片失败与 restoreVideoDraftAfterUpgradeFailure 回滚到可用原样片时置 status: success", () => {
        const config = draftCatalog();
        const upgradingNode: CanvasNodeData = {
            id: "vid-2",
            type: CanvasNodeType.Video,
            title: "镜头 2",
            position: { x: 0, y: 0 },
            width: 320,
            height: 180,
            metadata: {
                status: "loading",
                model: "seedance-2.5",
                clientTaskId: "client-final-2",
                taskId: "client-final-2",
                videoDraft: false,
                videoDraftStage: "final_generating",
                videoDraftSourceTaskId: "server-draft-2",
                videoDraftResolution: "1080p",
                currentMediaVersionId: "ver-draft-2",
                mediaVersions: [
                    {
                        id: "ver-draft-2",
                        number: 1,
                        createdAt: "2026-12-28T00:00:00Z",
                        source: "generate",
                        media: {
                            content: "https://cdn.example/draft-2.mp4",
                            storageKey: "resource:draft-2",
                            previewContent: "https://cdn.example/draft-2.jpg",
                            naturalWidth: 854,
                            naturalHeight: 480,
                            durationMs: 5000,
                        },
                        generation: { taskId: "server-draft-2" },
                    },
                ],
            },
        };

        const rolledBackNodes = applyCanvasVideoTaskUpdate(
            [upgradingNode],
            "vid-2",
            { id: "server-final-2", status: "failed", error: { message: "上游额度不足" } },
            config,
            Date.now() - 1000,
            { width: 320, height: 180 },
            "client-final-2",
        );
        const rolledBack = rolledBackNodes[0]!;
        expect(rolledBack.metadata?.status).toBe("success");
        expect(rolledBack.metadata?.videoDraft).toBe(true);
        expect(rolledBack.metadata?.videoDraftStage).toBe("draft_ready");
        expect(rolledBack.metadata?.taskId).toBe("server-draft-2");
        expect(rolledBack.metadata?.videoDraftSourceTaskId).toBe("server-draft-2");
        expect(rolledBack.metadata?.content).toBe("https://cdn.example/draft-2.mp4");
        expect(rolledBack.metadata?.storageKey).toBe("resource:draft-2");
        expect(rolledBack.metadata?.videoDraftError).toBe("上游额度不足");

        // 无可用原样片媒体时安全回落 idle
        const emptyRestored = restoreVideoDraftAfterUpgradeFailure(
            { videoDraftStage: "final_generating", videoDraftSourceTaskId: "server-draft-empty" },
            "已停止生成成片",
        );
        expect(emptyRestored.status).toBe("idle");
        expect(emptyRestored.videoDraft).toBe(true);
        expect(emptyRestored.videoDraftStage).toBe("draft_ready");
    });
});
