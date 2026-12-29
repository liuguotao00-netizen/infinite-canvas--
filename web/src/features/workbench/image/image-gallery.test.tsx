// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { App } from "antd";
import { afterEach, describe, expect, test, vi } from "vitest";

vi.mock("@/shared/media/image-storage", () => ({
    ensureImagePreview: vi.fn(async () => undefined),
    getImagePreviewRevision: () => 0,
    previewUrlFor: (_key: string, fallback = "") => fallback,
    subscribeImagePreviews: () => () => undefined,
}));

vi.mock("@/shared/hooks/use-resource-access-url", () => ({
    useResourceAccessUrl: (_key?: string | null, fallback = "") => fallback,
}));

vi.mock("@/features/workbench/components/generation-history-shared", () => ({
    GenerationFailureDetailModal: () => null,
    ReferenceThumbnailOverlay: () => null,
}));

import type { GeneratedImage, GenerationLog, GenerationResult } from "@/features/workbench/services/generation-history/image-workbench-types";
import { ResultsPanel } from "./image-gallery";

afterEach(() => {
    cleanup();
});

const SAMPLE_IMAGE: GeneratedImage = {
    id: "img-instant-1",
    dataUrl: "https://cdn.example/instant-1.png",
    storageKey: "resource:img-instant-1",
    durationMs: 800,
    width: 1024,
    height: 1024,
    bytes: 2048,
    mimeType: "image/png",
};

const HISTORY_IMAGE: GeneratedImage = {
    id: "img-history-1",
    dataUrl: "https://cdn.example/history-1.png",
    storageKey: "resource:img-history-1",
    durationMs: 900,
    width: 1024,
    height: 1024,
    bytes: 2048,
    mimeType: "image/png",
};

const baseConfig = {
    model: "gpt-image-1",
    imageModel: "gpt-image-1",
    activeChannelId: "ch-1",
    imageChannelId: "ch-1",
    quality: "high",
    size: "1024x1024",
    count: "1",
};

describe("生图画廊 ResultImageCard 与 HistoryLogCard 标注编辑入口（P2-1）", () => {
    test("即时结果卡 ResultImageCard 提供标注编辑入口并透传 (result, image)", () => {
        const onAnnotationEdit = vi.fn();
        const instantResult: GenerationResult = {
            id: "res-1",
            status: "success",
            createdAt: 1_700_000_000_000,
            prompt: "晴空云海",
            model: "gpt-image-1",
            config: baseConfig,
            references: [],
            image: SAMPLE_IMAGE,
        };
        const historyLog: GenerationLog = {
            id: "log-1",
            createdAt: 1_700_000_000_001,
            title: "森林木屋",
            prompt: "森林木屋",
            time: "2026/12/28 10:00:00",
            model: "gpt-image-1",
            config: baseConfig,
            references: [],
            durationMs: 900,
            successCount: 1,
            failCount: 0,
            imageCount: 1,
            size: "1024x1024",
            quality: "high",
            status: "成功",
            images: [HISTORY_IMAGE],
            thumbnails: [HISTORY_IMAGE.dataUrl],
            errors: [],
            categoryIds: [],
        };

        render(
            <App>
                <ResultsPanel
                    results={[instantResult]}
                    logs={[historyLog]}
                    categories={[]}
                    resultViewMode="all"
                    activeCategoryId={null}
                    pendingCount={0}
                    now={Date.now()}
                    selectedLogIds={[]}
                    onSelectedLogIdsChange={() => undefined}
                    onCreateSession={() => undefined}
                    onResultViewModeChange={() => undefined}
                    onActiveCategoryChange={() => undefined}
                    onCreateCategory={async () => null}
                    onRenameCategory={() => undefined}
                    onDeleteCategory={() => undefined}
                    onToggleLogCategory={() => undefined}
                    onClearLogCategories={() => undefined}
                    onDeleteSelected={() => undefined}
                    onDeleteLog={() => undefined}
                    onPreviewLog={() => undefined}
                    onRetryLog={() => undefined}
                    onCopyPrompt={() => undefined}
                    onEdit={() => undefined}
                    onAnnotationEdit={onAnnotationEdit}
                    onDownload={() => undefined}
                    onSaveAsset={() => undefined}
                    onRetry={() => undefined}
                />
            </App>,
        );

        fireEvent.click(screen.getByRole("button", { name: "标注编辑" }));
        expect(onAnnotationEdit).toHaveBeenCalledTimes(1);
        expect(onAnnotationEdit).toHaveBeenCalledWith(instantResult, SAMPLE_IMAGE);
    });
});
