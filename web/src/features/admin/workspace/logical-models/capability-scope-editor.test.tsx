import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";

import type { LogicalCapabilityPreviewResponse, LogicalCapabilityPreviewRouteInput } from "@/features/admin";
import type { CapabilitySpec } from "@/shared/api/logical-models";

const mocks = vi.hoisted(() => ({
    previewAdminLogicalModelCapability: vi.fn(),
}));

vi.mock("@/features/admin", async () => {
    const actual = await vi.importActual<typeof import("@/features/admin")>("@/features/admin");
    return {
        ...actual,
        previewAdminLogicalModelCapability: (...args: unknown[]) => mocks.previewAdminLogicalModelCapability(...args),
    };
});

import {
    CapabilityScopeEditor,
    clampCapabilityScopeToUnion,
    useLogicalCapabilityPreview,
    type CapabilityKind,
} from "./capability-scope-editor";

function deferred<T>() {
    let resolve!: (value: T) => void;
    let reject!: (reason?: unknown) => void;
    const promise = new Promise<T>((res, rej) => {
        resolve = res;
        reject = rej;
    });
    return { promise, resolve, reject };
}

function makePreview(overrides: Partial<LogicalCapabilityPreviewResponse> = {}): LogicalCapabilityPreviewResponse {
    const union: CapabilitySpec = {
        version: 1,
        capability: "video",
        operations: ["text_to_video", "image_to_video", "extend"],
        inputs: { image: { min: 0, max: 4 } },
        options: {
            vquality: { values: ["720p", "1080p", "4k"] },
            videoSeconds: { values: [5, 8, 10] },
        },
    };
    const intersection: CapabilitySpec = {
        version: 1,
        capability: "video",
        operations: ["text_to_video"],
        inputs: { image: { min: 0, max: 2 } },
        options: {
            vquality: { values: ["720p"] },
            videoSeconds: { values: [5] },
        },
    };
    return {
        capability: "video",
        union,
        intersection,
        activeRouteCount: 2,
        totalRouteCount: 2,
        routeSpecs: [
            { channelModelId: "cm-a", modelKey: "kling-a", displayName: "Kling A", enabled: true, available: true },
            { channelModelId: "cm-b", modelKey: "kling-b", displayName: "Kling B", enabled: true, available: true },
        ],
        warnings: [],
        ...overrides,
    };
}

describe("CapabilityScopeEditor 后端单源能力预览与防乱序", () => {
    beforeEach(() => {
        Object.defineProperty(window, "matchMedia", {
            writable: true,
            value: (query: string) => ({
                matches: false,
                media: query,
                onchange: null,
                addListener: () => undefined,
                removeListener: () => undefined,
                addEventListener: () => undefined,
                removeEventListener: () => undefined,
                dispatchEvent: () => false,
            }),
        });
        mocks.previewAdminLogicalModelCapability.mockReset();
    });

    test("useLogicalCapabilityPreview 支持防抖、AbortController 取消与请求序号防乱序", async () => {
        const first = deferred<LogicalCapabilityPreviewResponse>();
        const second = deferred<LogicalCapabilityPreviewResponse>();
        const signals: AbortSignal[] = [];

        mocks.previewAdminLogicalModelCapability.mockImplementation((_req: unknown, signal?: AbortSignal) => {
            if (signal) signals.push(signal);
            return signals.length === 1 ? first.promise : second.promise;
        });

        function Probe({ capability, routes }: { capability: CapabilityKind; routes: LogicalCapabilityPreviewRouteInput[] }) {
            const state = useLogicalCapabilityPreview({ enabled: true, capability, routes, debounceMs: 20 });
            return (
                <div>
                    <span data-testid="active-count">{state.preview?.activeRouteCount ?? -1}</span>
                    <span data-testid="ops">{(state.preview?.union.operations || []).join(",")}</span>
                </div>
            );
        }

        const routesA: LogicalCapabilityPreviewRouteInput[] = [{ channelModelId: "cm-a", enabled: true, priority: 0, weight: 1 }];
        const routesB: LogicalCapabilityPreviewRouteInput[] = [
            { channelModelId: "cm-a", enabled: true, priority: 0, weight: 1 },
            { channelModelId: "cm-b", enabled: true, priority: 1, weight: 1 },
        ];

        const { rerender } = render(<Probe capability="video" routes={routesA} />);
        await waitFor(() => expect(mocks.previewAdminLogicalModelCapability).toHaveBeenCalledTimes(1));

        // 路由变更触发第二次请求，同时应 abort 第一次未完成请求
        rerender(<Probe capability="video" routes={routesB} />);
        await waitFor(() => expect(mocks.previewAdminLogicalModelCapability).toHaveBeenCalledTimes(2));
        expect(signals[0]?.aborted).toBe(true);
        expect(signals[1]?.aborted).toBe(false);

        // 先返回最新请求（第 2 次），再晚到返回过期请求（第 1 次）—— 过期结果绝不能覆盖最新结果
        await act(async () => {
            second.resolve(makePreview({ activeRouteCount: 2 }));
            await second.promise;
        });
        await waitFor(() => expect(screen.getByTestId("active-count").textContent).toBe("2"));

        await act(async () => {
            first.resolve(
                makePreview({
                    activeRouteCount: 1,
                    union: { version: 1, capability: "video", operations: ["stale_op"], inputs: {}, options: {} },
                }),
            );
            await first.promise;
        });
        expect(screen.getByTestId("active-count").textContent).toBe("2");
        expect(screen.getByTestId("ops").textContent).not.toContain("stale_op");
    });

    test("单条标红展示 broken 失效路线与 brokenReason，并直接采用后端交集/并集", () => {
        const onChange = vi.fn();
        const preview = makePreview({
            activeRouteCount: 2,
            totalRouteCount: 3,
            routeSpecs: [
                { channelModelId: "cm-a", displayName: "Kling A", enabled: true, available: true },
                { channelModelId: "cm-b", displayName: "Kling B", enabled: true, available: true },
                {
                    channelModelId: "cm-broken",
                    displayName: "已失效线路",
                    enabled: true,
                    available: false,
                    broken: true,
                    brokenReason: "供应线路引用的渠道模型不存在或已删除",
                },
            ],
            warnings: ["渠道价策略下有线路尚未配置销售价档"],
        });

        render(<CapabilityScopeEditor capability="video" preview={preview} value={preview.union} onChange={onChange} />);

        const brokenItem = screen.getByTestId("broken-route-cm-broken");
        expect(brokenItem.textContent).toContain("失效线路");
        expect(brokenItem.textContent).toContain("已失效线路");
        expect(brokenItem.textContent).toContain("供应线路引用的渠道模型不存在或已删除");
        // [M-D1] warnings 独立展示，不再因 brokenRoutes.length > 0 而被隐藏
        expect(screen.getByText("渠道价策略下有线路尚未配置销售价档")).toBeTruthy();

        fireEvent.click(screen.getByRole("button", { name: /采用路由交集/ }));
        expect(onChange).toHaveBeenLastCalledWith(preview.intersection);

        fireEvent.click(screen.getByRole("button", { name: /采用全部并集/ }));
        expect(onChange).toHaveBeenLastCalledWith(preview.union);
    });

    test("clampCapabilityScopeToUnion 仅按后端 union 裁剪越界项并保留合法子集", () => {
        const narrowed: CapabilitySpec = {
            version: 1,
            capability: "video",
            operations: ["text_to_video", "extend"],
            inputs: { image: { min: 0, max: 3 } },
            options: { vquality: { values: ["720p", "4k"] } },
        };
        const unionFromBackend: CapabilitySpec = {
            version: 1,
            capability: "video",
            operations: ["text_to_video", "image_to_video"],
            inputs: { image: { min: 0, max: 2 } },
            options: { vquality: { values: ["720p", "1080p"] } },
        };
        const clamped = clampCapabilityScopeToUnion(narrowed, unionFromBackend);
        expect(clamped.operations).toEqual(["text_to_video"]);
        expect(clamped.inputs?.image).toEqual({ min: 0, max: 2 });
        expect(clamped.options?.vquality?.values).toEqual(["720p"]);
    });

    test("展示 enhance/depth 操作中文标签、fpsBand 友好帧率标签与 videoDraft 样片能力预览", () => {
        const preview = {
            ...makePreview({
                union: {
                    version: 1,
                    capability: "video",
                    operations: ["enhance", "depth"],
                    inputs: { video: { min: 1, max: 1 } },
                    options: {
                        fpsBand: { values: ["le30", "le60", "le120"] },
                    },
                },
                intersection: {
                    version: 1,
                    capability: "video",
                    operations: ["enhance"],
                    inputs: { video: { min: 1, max: 1 } },
                    options: {
                        fpsBand: { values: ["le30", "le60"] },
                    },
                },
            }),
            videoDraft: {
                resolution: "480p",
                finalResolutions: ["720p", "1080p", "4k"],
                referenceOnly: true,
            },
        };

        render(<CapabilityScopeEditor capability="video" preview={preview} value={preview.union} onChange={vi.fn()} />);

        expect(screen.getByText("交集：画质增强")).toBeTruthy();
        expect(screen.getByText("深度估计")).toBeTruthy();
        expect(screen.getByText(/≤30fps \/ ≤60fps \/ ≤120fps/)).toBeTruthy();
        const draftPreview = screen.getByTestId("logical-video-draft-preview");
        expect(draftPreview.textContent).toContain("预览：480p");
        expect(draftPreview.textContent).toContain("可升成片：720p / 1080p / 4k");
        expect(draftPreview.textContent).toContain("支持仅参考素材生样片");
    });
});
