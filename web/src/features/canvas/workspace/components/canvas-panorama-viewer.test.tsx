// @vitest-environment jsdom
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App } from "antd";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

const psvMocks = vi.hoisted(() => {
    const instances: Array<{
        container: HTMLElement;
        listeners: Map<string, Set<() => void>>;
        rotate: ReturnType<typeof vi.fn>;
        needsUpdate: ReturnType<typeof vi.fn>;
        getPosition: ReturnType<typeof vi.fn>;
        destroy: ReturnType<typeof vi.fn>;
    }> = [];
    let toBlobBehavior: "ok" | "cors" = "ok";

    class MockViewer {
        container: HTMLElement;
        listeners = new Map<string, Set<() => void>>();
        rotate = vi.fn();
        needsUpdate = vi.fn();
        getPosition = vi.fn(() => ({ yaw: 0.25, pitch: 0.1 }));
        destroy = vi.fn();
        renderer = {};

        constructor(options: { container: HTMLElement }) {
            this.container = options.container;
            const canvas = document.createElement("canvas");
            canvas.className = "psv-canvas";
            canvas.toBlob = (cb: BlobCallback) => {
                if (toBlobBehavior === "cors") {
                    throw new DOMException("Tainted canvases may not be exported.", "SecurityError");
                }
                cb(new Blob(["png"], { type: "image/png" }));
            };
            this.container.appendChild(canvas);
            instances.push(this);
            queueMicrotask(() => {
                this.listeners.get("ready")?.forEach((fn) => fn());
            });
        }

        addEventListener(event: string, listener: () => void) {
            const set = this.listeners.get(event) ?? new Set();
            set.add(listener);
            this.listeners.set(event, set);
        }

        removeEventListener(event: string, listener: () => void) {
            this.listeners.get(event)?.delete(listener);
        }
    }

    return {
        instances,
        setToBlobBehavior(mode: "ok" | "cors") {
            toBlobBehavior = mode;
        },
        MockViewer,
    };
});

vi.mock("@photo-sphere-viewer/core", () => ({
    SYSTEM: { load: vi.fn() },
    Viewer: psvMocks.MockViewer,
}));

vi.mock("@photo-sphere-viewer/core/index.css", () => ({}));

import CanvasPanoramaViewer from "./canvas-panorama-viewer";

describe("CanvasPanoramaViewer 导出容错与卸载守卫", () => {
    beforeEach(() => {
        psvMocks.instances.length = 0;
        psvMocks.setToBlobBehavior("ok");
        vi.spyOn(window, "requestAnimationFrame").mockImplementation((cb) => {
            return window.setTimeout(() => cb(16), 0) as unknown as number;
        });
    });

    afterEach(() => {
        vi.restoreAllMocks();
    });

    test("S3 缺少 CORS 抛出 SecurityError 时给出清晰中文提示且不触发 Unhandled Rejection", async () => {
        psvMocks.setToBlobBehavior("cors");
        const onCaptureCurrentView = vi.fn();
        const unhandled = vi.fn();
        window.addEventListener("unhandledrejection", unhandled);

        try {
            render(
                <App>
                    <CanvasPanoramaViewer
                        src="https://s3.example/pano.jpg"
                        alt="全景"
                        immersive
                        onCaptureCurrentView={onCaptureCurrentView}
                    />
                </App>,
            );

            const button = await screen.findByRole("button", { name: "截取当前视角" });
            fireEvent.click(button);

            expect(await screen.findByText(/缺少跨域配置.*CORS/)).toBeInTheDocument();
            expect(onCaptureCurrentView).not.toHaveBeenCalled();
            expect(unhandled).not.toHaveBeenCalled();
        } finally {
            window.removeEventListener("unhandledrejection", unhandled);
        }
    });

    test("四向导出过程中组件卸载时安全中止且不对已销毁 Viewer 调用 rotate 崩溃", async () => {
        const pendingFrames: Array<() => void> = [];
        vi.spyOn(window, "requestAnimationFrame").mockImplementation((cb) => {
            pendingFrames.push(() => cb(16));
            return pendingFrames.length;
        });
        const onExportFourViews = vi.fn();

        const { unmount } = render(
            <App>
                <CanvasPanoramaViewer
                    src="https://cdn.example/pano.jpg"
                    alt="全景"
                    immersive
                    onExportFourViews={onExportFourViews}
                />
            </App>,
        );

        const button = await screen.findByRole("button", { name: "导出四向视图" });
        const viewer = psvMocks.instances[0]!;
        fireEvent.click(button);
        expect(viewer.rotate).toHaveBeenCalledTimes(1);

        // 卸载后销毁 viewer 再推进帧，绝不崩溃或调用 onExportFourViews
        unmount();
        viewer.rotate.mockClear();
        pendingFrames.forEach((run) => run());
        await waitFor(() => {
            expect(onExportFourViews).not.toHaveBeenCalled();
            expect(viewer.rotate).not.toHaveBeenCalled();
        });
    });
});
