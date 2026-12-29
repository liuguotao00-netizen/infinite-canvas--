// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, test, vi } from "vitest";

import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { useConfigStore } from "@/shared/stores/use-config-store";
import type { GenerationLog, GenerationResult } from "@/features/workbench/services/generation-history/video-workbench-types";
import { ResultsPanel } from "./video-gallery";

vi.mock("@/shared/components/media/resource-media", () => ({
    ResourceVideo: ({
        src,
        controls,
        autoPlay,
        playsInline,
    }: {
        src?: string;
        controls?: boolean;
        autoPlay?: boolean;
        playsInline?: boolean;
    }) => (
        <div
            data-testid="mock-resource-video"
            data-src={src}
            data-controls={String(Boolean(controls))}
            data-autoplay={String(Boolean(autoPlay))}
            data-playsinline={String(Boolean(playsInline))}
        />
    ),
    ResourceVideoThumbnail: ({ src, alt }: { src?: string; alt?: string }) => (
        <div data-testid="mock-resource-video-thumbnail" data-src={src} data-alt={alt} />
    ),
}));

vi.mock("@/features/workbench/components/generation-history-shared", () => ({
    GenerationFailureDetailModal: () => null,
    ReferenceThumbnailOverlay: () => null,
}));

function buildCatalog(finalResolutions: string[]): AiConfig {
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
                                resolutions: ["480p", "720p", "1080p", "4k"],
                                ratios: ["16:9"],
                                duration: { values: [5] },
                                draft: { resolution: "480p", finalResolutions, referenceOnly: true },
                            },
                        },
                    },
                ],
            },
        ],
    };
}

const baseLogConfig: GenerationLog["config"] = {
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
};

function makeDraftLog(id: string, taskId: string): GenerationLog {
    return {
        id,
        createdAt: 1_700_000_000_000,
        title: "赛博霓虹",
        prompt: "赛博霓虹街道",
        time: "2026/12/28 10:00:00",
        model: "seedance-2.5",
        config: baseLogConfig,
        references: [],
        firstFrame: null,
        lastFrame: null,
        videoReferences: [],
        audioReferences: [],
        durationMs: 4000,
        status: "成功",
        taskBackend: "account",
        task: { id: taskId, sourceId: id, status: "succeeded", model: "seedance-2.5", draft: true },
        video: {
            id: taskId,
            url: `https://cdn.example/${taskId}.mp4`,
            storageKey: `resource:${taskId}`,
            durationMs: 5000,
            width: 854,
            height: 480,
            bytes: 1024,
            mimeType: "video/mp4",
        },
    };
}

function makeDraftResult(id: string, taskId: string): GenerationResult {
    return {
        id,
        taskLogId: id,
        status: "success",
        createdAt: 1_700_000_000_100,
        prompt: "海边落日",
        model: "seedance-2.5",
        config: baseLogConfig,
        references: [],
        firstFrame: null,
        lastFrame: null,
        videoReferences: [],
        audioReferences: [],
        task: { id: taskId, sourceId: id, status: "succeeded", model: "seedance-2.5", draft: true },
        video: {
            id: taskId,
            url: `https://cdn.example/${taskId}.mp4`,
            storageKey: `resource:${taskId}`,
            durationMs: 5000,
            width: 854,
            height: 480,
            bytes: 1024,
            mimeType: "video/mp4",
        },
    };
}

describe("ResultsPanel（视频工作台样片单轨术语与多分辨率生成成片）", () => {
    const previousConfig = useConfigStore.getState().config;
    const previousPublicSettings = useConfigStore.getState().publicSettings;

    const setCatalog = (finalResolutions: string[]) => {
        const catalog = buildCatalog(finalResolutions);
        useConfigStore.setState({
            config: catalog,
            publicSettings: { modelChannel: { channels: catalog.publicChannels } } as never,
        });
    };

    afterEach(() => {
        cleanup();
        useConfigStore.setState({ config: previousConfig, publicSettings: previousPublicSettings });
    });

    test("即时结果卡与历史卡统一展示「样片」角标，彻底消除「草稿 / 生成正片」并支持多档成片分辨率选择", async () => {
        setCatalog(["720p", "1080p", "4k"]);
        const onRetryLog = vi.fn();
        const historyLog = makeDraftLog("log-history-1", "task-draft-history");
        const resultLog = makeDraftLog("log-result-1", "task-draft-result");
        const instantResult = makeDraftResult("log-result-1", "task-draft-result");

        render(
            <ResultsPanel
                results={[instantResult]}
                logs={[resultLog, historyLog]}
                pendingCount={0}
                now={Date.now()}
                selectedLogIds={[]}
                onSelectedLogIdsChange={() => undefined}
                onCreateSession={() => undefined}
                onDeleteSelected={() => undefined}
                onDeleteLog={() => undefined}
                onPreviewLog={() => undefined}
                onRetryLog={onRetryLog}
                onPreviewResult={() => undefined}
                onRetryResult={() => undefined}
                onStopResult={() => undefined}
                onCopyPrompt={() => undefined}
                onDownload={() => undefined}
                onSaveAsset={() => undefined}
            />,
        );

        // 两张卡均为「样片」角标，不再出现「草稿」或「生成正片」
        expect(screen.getAllByText("样片")).toHaveLength(2);
        expect(screen.queryByText("草稿")).toBeNull();
        expect(screen.queryByText("生成正片")).toBeNull();

        // 多档分辨率点击第一张卡（即时结果卡）的「生成成片」下拉，选择 1080P
        const triggers = screen.getAllByRole("button", { name: /生成成片/ });
        expect(triggers).toHaveLength(2);
        fireEvent.click(triggers[0]!);
        const option1080 = await screen.findByText("生成 1080P 成片");
        expect(screen.getByText("生成 720P 成片")).toBeInTheDocument();
        expect(screen.getByText("生成 4K 成片")).toBeInTheDocument();
        fireEvent.click(option1080);

        expect(onRetryLog).toHaveBeenCalledWith(resultLog, "task-draft-result", "1080p");
    });

    test("单档分辨率直接呈现「生成 720P 成片」按钮并点击透传 720p", () => {
        setCatalog(["720p"]);
        const onRetryLog = vi.fn();
        const historyLog = makeDraftLog("log-single", "task-single");

        render(
            <ResultsPanel
                results={[]}
                logs={[historyLog]}
                pendingCount={0}
                now={Date.now()}
                selectedLogIds={[]}
                onSelectedLogIdsChange={() => undefined}
                onCreateSession={() => undefined}
                onDeleteSelected={() => undefined}
                onDeleteLog={() => undefined}
                onPreviewLog={() => undefined}
                onRetryLog={onRetryLog}
                onPreviewResult={() => undefined}
                onRetryResult={() => undefined}
                onStopResult={() => undefined}
                onCopyPrompt={() => undefined}
                onDownload={() => undefined}
                onSaveAsset={() => undefined}
            />,
        );

        fireEvent.click(screen.getByRole("button", { name: "生成 720P 成片" }));
        expect(onRetryLog).toHaveBeenCalledWith(historyLog, "task-single", "720p");
    });

    test("网格默认渲染轻量缩略图零常驻视频解码器，点播切卡恒定 ≤ 1 个活跃播放态且删卡自动复位", () => {
        setCatalog(["1080p"]);
        const resultA = makeDraftResult("result-a", "task-a");
        const logB = makeDraftLog("log-b", "task-b");
        const logC = makeDraftLog("log-c", "task-c");

        const baseProps = {
            pendingCount: 0,
            now: Date.now(),
            selectedLogIds: [] as string[],
            onSelectedLogIdsChange: () => undefined,
            onCreateSession: () => undefined,
            onDeleteSelected: () => undefined,
            onDeleteLog: () => undefined,
            onPreviewLog: () => undefined,
            onRetryLog: () => undefined,
            onPreviewResult: () => undefined,
            onRetryResult: () => undefined,
            onStopResult: () => undefined,
            onCopyPrompt: () => undefined,
            onDownload: () => undefined,
            onSaveAsset: () => undefined,
        };

        const { rerender } = render(<ResultsPanel {...baseProps} results={[resultA]} logs={[logB, logC]} />);

        // 默认态：3 张卡全部渲染 ResourceVideoThumbnail，0 个常驻 ResourceVideo
        expect(screen.queryAllByTestId("mock-resource-video")).toHaveLength(0);
        expect(screen.getAllByTestId("mock-resource-video-thumbnail")).toHaveLength(3);
        const playButtons = screen.getAllByRole("button", { name: "播放视频" });
        expect(playButtons).toHaveLength(3);

        // 点击卡 A（即时结果卡）激活播放：仅挂载 1 个 ResourceVideo（含 controls/autoPlay/playsInline），其余 2 张仍为缩略图
        fireEvent.click(playButtons[0]!);
        const activeAfterA = screen.getAllByTestId("mock-resource-video");
        expect(activeAfterA).toHaveLength(1);
        expect(activeAfterA[0]?.getAttribute("data-src")).toBe("https://cdn.example/task-a.mp4");
        expect(activeAfterA[0]?.getAttribute("data-controls")).toBe("true");
        expect(activeAfterA[0]?.getAttribute("data-autoplay")).toBe("true");
        expect(activeAfterA[0]?.getAttribute("data-playsinline")).toBe("true");
        expect(screen.getAllByTestId("mock-resource-video-thumbnail")).toHaveLength(2);

        // 点击卡 B（历史记录卡）切换播放：卡 A 自动切回缩略图，仅卡 B 保持唯一活跃 ResourceVideo
        const remainingPlayButtons = screen.getAllByRole("button", { name: "播放视频" });
        expect(remainingPlayButtons).toHaveLength(2);
        fireEvent.click(remainingPlayButtons[0]!);
        const activeAfterB = screen.getAllByTestId("mock-resource-video");
        expect(activeAfterB).toHaveLength(1);
        expect(activeAfterB[0]?.getAttribute("data-src")).toBe("https://cdn.example/task-b.mp4");
        expect(screen.getAllByTestId("mock-resource-video-thumbnail").map((node) => node.getAttribute("data-src"))).toEqual([
            "https://cdn.example/task-a.mp4",
            "https://cdn.example/task-c.mp4",
        ]);

        // 删除当前正在播放的卡 B 后自动复位；重新放回卡 B 时也不残留自动播放态
        rerender(<ResultsPanel {...baseProps} results={[resultA]} logs={[logC]} />);
        expect(screen.queryAllByTestId("mock-resource-video")).toHaveLength(0);
        expect(screen.getAllByTestId("mock-resource-video-thumbnail")).toHaveLength(2);

        rerender(<ResultsPanel {...baseProps} results={[resultA]} logs={[logB, logC]} />);
        expect(screen.queryAllByTestId("mock-resource-video")).toHaveLength(0);
        expect(screen.getAllByTestId("mock-resource-video-thumbnail")).toHaveLength(3);
    });
});
