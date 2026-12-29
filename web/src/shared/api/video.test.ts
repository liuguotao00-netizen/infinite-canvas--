import { beforeEach, describe, expect, test, vi } from "vitest";

import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";

const mocks = vi.hoisted(() => ({
    createGenerationTask: vi.fn(),
    fetchGenerationTask: vi.fn(),
    listGenerationTasks: vi.fn(),
    prepareBackendVideoReferences: vi.fn(),
}));

vi.mock("@/shared/auth/auth-gate", () => ({
    LOGIN_REQUIRED_MESSAGE: "请先登录",
    requireGenerationAuth: vi.fn(),
    usesAccountProxy: () => true,
}));

vi.mock("@/shared/api/generation-task/generation-task", async () => {
    const actual = await vi.importActual<typeof import("@/shared/api/generation-task/generation-task")>(
        "@/shared/api/generation-task/generation-task",
    );
    return {
        ...actual,
        createGenerationTask: (...args: unknown[]) => mocks.createGenerationTask(...args),
        fetchGenerationTask: (...args: unknown[]) => mocks.fetchGenerationTask(...args),
        listGenerationTasks: (...args: unknown[]) => mocks.listGenerationTasks(...args),
    };
});

vi.mock("@/shared/api/generation-task/generation-task-input", async () => {
    const actual = await vi.importActual<typeof import("@/shared/api/generation-task/generation-task-input")>(
        "@/shared/api/generation-task/generation-task-input",
    );
    return {
        ...actual,
        prepareBackendVideoReferences: (...args: unknown[]) => mocks.prepareBackendVideoReferences(...args),
    };
});

import { createVideoGenerationTask, listVideoGenerationTasks, pollVideoGenerationTaskStatus } from "./video";

function draftCapableConfig(overrides: Partial<AiConfig> = {}): AiConfig {
    return {
        ...defaultConfig,
        model: "seedance-2.5",
        videoModel: "seedance-2.5",
        videoChannelId: "ch-sd25",
        activeChannelId: "ch-sd25",
        vquality: "480p",
        videoMode: "draft",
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
                                operations: ["text_to_video", "image_to_video", "reference_to_video"],
                                resolutions: ["480p", "720p", "1080p", "4k"],
                                ratios: ["16:9"],
                                duration: { values: [5] },
                                references: { maxImages: 4, maxVideos: 1, maxAudios: 1 },
                                draft: {
                                    resolution: "480p",
                                    finalResolutions: ["720p", "1080p", "4k"],
                                    referenceOnly: true,
                                },
                            },
                        },
                    },
                ],
            },
        ],
        ...overrides,
    };
}

describe("shared/api/video 样片身份还原与升成片/仅参考参数透传", () => {
    beforeEach(() => {
        mocks.createGenerationTask.mockReset();
        mocks.fetchGenerationTask.mockReset();
        mocks.listGenerationTasks.mockReset();
        mocks.prepareBackendVideoReferences.mockReset().mockResolvedValue({
            references: [],
            firstFrame: null,
            lastFrame: null,
            videoReferences: [],
            audioReferences: [],
        });
    });

    test("listVideoGenerationTasks 与 pollVideoGenerationTaskStatus 从 inputJson / metadata 精准还原 draft，且摘要缺省输入时不误判为 false", async () => {
        mocks.listGenerationTasks.mockResolvedValue([
            {
                id: "task-draft-1",
                status: "running",
                model: "seedance-2.5",
                sourceId: "log-1",
                prompt: "雨夜街景",
                inputJson: JSON.stringify({
                    mode: "video",
                    prompt: "雨夜街景",
                    config: { vquality: "480p", videoMode: "draft" },
                    metadata: { videoDraft: true },
                }),
            },
            {
                id: "task-legacy-config-draft-only",
                status: "running",
                model: "seedance-2.5",
                sourceId: "log-legacy",
                inputJson: JSON.stringify({
                    mode: "video",
                    draft: true,
                    config: { draft: true, vquality: "480p" },
                }),
            },
            {
                id: "task-final-1",
                status: "running",
                model: "seedance-2.5",
                sourceId: "log-1",
                inputJson: JSON.stringify({
                    mode: "video",
                    config: { vquality: "1080p" },
                    metadata: { videoDraftSourceTaskId: "task-draft-1" },
                }),
            },
            {
                id: "task-summary-only",
                status: "running",
                model: "seedance-2.5",
                sourceId: "log-2",
            },
        ]);

        const tasks = await listVideoGenerationTasks(draftCapableConfig());
        expect(tasks).toHaveLength(4);
        expect(tasks[0]?.draft).toBe(true);
        expect(tasks[0]?.inputJson).toContain("videoDraft");
        expect(tasks[0]?.prompt).toBe("雨夜街景");
        // 已废弃的 config.draft / input.draft 不再被识别为样片
        expect(tasks[1]?.draft).toBe(false);
        expect(tasks[2]?.draft).toBe(false);
        // 后端精简摘要不含 inputJson/metadata 时保持 undefined，避免下游刷新合并擦除本地已确认的 draft: true
        expect(tasks[3]?.draft).toBeUndefined();

        mocks.fetchGenerationTask.mockResolvedValue({
            type: "video",
            task: {
                id: "task-draft-1",
                status: "running",
                model: "seedance-2.5",
                input: { metadata: { videoDraft: true } },
            },
        });
        const polled = await pollVideoGenerationTaskStatus(draftCapableConfig(), { id: "task-draft-1" });
        expect(polled.draft).toBe(true);
    });

    test("createVideoGenerationTask 升成片透传显式 finalizeResolution 且清除样片标记；创建仅参考样片透传 videoDraftReferenceOnly", async () => {
        mocks.createGenerationTask.mockResolvedValue({
            type: "video",
            task: { id: "server-task-final", status: "queued", model: "seedance-2.5" },
        });

        const finalize = await createVideoGenerationTask(
            draftCapableConfig({ vquality: "480p", videoMode: "draft" }),
            "生成 1080P 成片",
            {},
            undefined,
            {
                source: "video-workbench",
                sourceId: "log-draft-1",
                draftTaskId: "task-draft-1",
                finalizeResolution: "1080p",
            },
        );
        expect(finalize.task.draft).toBe(false);
        const finalizeBody = mocks.createGenerationTask.mock.calls[0]?.[0] as {
            input: { config: Record<string, unknown>; metadata: Record<string, unknown> };
        };
        expect(finalizeBody.input.config.vquality).toBe("1080p");
        expect(finalizeBody.input.config.draft).toBeUndefined();
        expect(finalizeBody.input.metadata.videoDraft).toBeUndefined();
        expect(finalizeBody.input.metadata.videoDraftSourceTaskId).toBe("task-draft-1");

        mocks.createGenerationTask.mockResolvedValueOnce({
            type: "video",
            task: { id: "server-task-draft", status: "queued", model: "seedance-2.5" },
        });
        const refOnlyDraft = await createVideoGenerationTask(
            draftCapableConfig({ videoMode: "draft" }),
            "",
            {},
            undefined,
            {
                source: "video-workbench",
                sourceId: "log-draft-2",
                videoDraftReferenceOnly: true,
            },
        );
        expect(refOnlyDraft.task.draft).toBe(true);
        const draftBody = mocks.createGenerationTask.mock.calls[1]?.[0] as {
            input: { config: Record<string, unknown>; metadata: Record<string, unknown> };
        };
        expect(draftBody.input.config.vquality).toBe("480p");
        expect(draftBody.input.metadata.videoDraft).toBe(true);
        expect(draftBody.input.metadata.videoDraftReferenceOnly).toBe(true);
    });
});
