// @vitest-environment jsdom
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App } from "antd";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

const threeMocks = vi.hoisted(() => {
    const renderers: Array<{
        domElement: HTMLCanvasElement;
        render: ReturnType<typeof vi.fn>;
        setSize: ReturnType<typeof vi.fn>;
        setPixelRatio: ReturnType<typeof vi.fn>;
        forceContextLoss: ReturnType<typeof vi.fn>;
        dispose: ReturnType<typeof vi.fn>;
    }> = [];
    const geometries: Array<{
        kind: "sphere" | "cylinder";
        args: unknown[];
        scale: ReturnType<typeof vi.fn>;
        rotateY: ReturnType<typeof vi.fn>;
        dispose: ReturnType<typeof vi.fn>;
    }> = [];
    const materials: Array<{ dispose: ReturnType<typeof vi.fn> }> = [];
    const textures: Array<{ colorSpace: string; needsUpdate: boolean; dispose: ReturnType<typeof vi.fn> }> = [];
    const cameras: Array<{
        fov: number;
        aspect: number;
        lookAt: ReturnType<typeof vi.fn>;
        updateProjectionMatrix: ReturnType<typeof vi.fn>;
    }> = [];
    let toBlobBehavior: "ok" | "cors" = "ok";

    class MockWebGLRenderer {
        domElement: HTMLCanvasElement;
        render = vi.fn();
        setSize = vi.fn();
        setPixelRatio = vi.fn();
        forceContextLoss = vi.fn();
        dispose = vi.fn();

        constructor() {
            this.domElement = document.createElement("canvas");
            this.domElement.toBlob = (cb: BlobCallback) => {
                if (toBlobBehavior === "cors") {
                    throw new DOMException("Tainted canvases may not be exported.", "SecurityError");
                }
                cb(new Blob(["png"], { type: "image/png" }));
            };
            renderers.push(this);
        }
    }

    class MockScene {
        children: unknown[] = [];
        add(obj: unknown) {
            this.children.push(obj);
        }
    }

    class MockPerspectiveCamera {
        fov: number;
        aspect: number;
        lookAt = vi.fn();
        updateProjectionMatrix = vi.fn();

        constructor(fov: number, aspect: number) {
            this.fov = fov;
            this.aspect = aspect;
            cameras.push(this);
        }
    }

    class MockSphereGeometry {
        kind = "sphere" as const;
        args: unknown[];
        scale = vi.fn();
        rotateY = vi.fn();
        dispose = vi.fn();

        constructor(...args: unknown[]) {
            this.args = args;
            geometries.push(this);
        }
    }

    class MockCylinderGeometry {
        kind = "cylinder" as const;
        args: unknown[];
        scale = vi.fn();
        rotateY = vi.fn();
        dispose = vi.fn();

        constructor(...args: unknown[]) {
            this.args = args;
            geometries.push(this);
        }
    }

    class MockTexture {
        colorSpace = "";
        needsUpdate = false;
        dispose = vi.fn();

        constructor() {
            textures.push(this);
        }
    }

    class MockMeshBasicMaterial {
        dispose = vi.fn();

        constructor() {
            materials.push(this);
        }
    }

    class MockMesh {
        constructor(public geometry: unknown, public material: unknown) {}
    }

    return {
        renderers,
        geometries,
        materials,
        textures,
        cameras,
        setToBlobBehavior(mode: "ok" | "cors") {
            toBlobBehavior = mode;
        },
        reset() {
            renderers.length = 0;
            geometries.length = 0;
            materials.length = 0;
            textures.length = 0;
            cameras.length = 0;
            toBlobBehavior = "ok";
        },
        module: {
            WebGLRenderer: MockWebGLRenderer,
            Scene: MockScene,
            PerspectiveCamera: MockPerspectiveCamera,
            SphereGeometry: MockSphereGeometry,
            CylinderGeometry: MockCylinderGeometry,
            Texture: MockTexture,
            MeshBasicMaterial: MockMeshBasicMaterial,
            Mesh: MockMesh,
            SRGBColorSpace: "srgb",
            MathUtils: {
                degToRad: (deg: number) => (deg * Math.PI) / 180,
            },
        },
    };
});

const imageStorageMocks = vi.hoisted(() => ({
    loadCorsSafeImageElement: vi.fn(),
}));

vi.mock("three", () => threeMocks.module);
vi.mock("@/shared/media/image-storage", async (importOriginal) => {
    const actual = await importOriginal<typeof import("@/shared/media/image-storage")>();
    return {
        ...actual,
        loadCorsSafeImageElement: imageStorageMocks.loadCorsSafeImageElement,
    };
});

import CanvasPanoramaViewer, { buildPanoramaGeometrySpec } from "./canvas-panorama-viewer";

describe("CanvasPanoramaViewer（原生 Three.js 轻量全景查看器）", () => {
    beforeEach(() => {
        threeMocks.reset();
        imageStorageMocks.loadCorsSafeImageElement.mockReset();
        imageStorageMocks.loadCorsSafeImageElement.mockResolvedValue({
            naturalWidth: 1024,
            naturalHeight: 1024,
            width: 1024,
            height: 1024,
        } as HTMLImageElement);
        vi.spyOn(window, "requestAnimationFrame").mockImplementation(() => 1);
        vi.spyOn(window, "cancelAnimationFrame").mockImplementation(() => undefined);
    });

    afterEach(() => {
        vi.restoreAllMocks();
    });

    test("节点内默认展示平面预览零 WebGL 占用，点击进入环视加载 Three.js，退出时彻底释放上下文", async () => {
        render(
            <App>
                <CanvasPanoramaViewer src="/api/resources/r1/file?proxy=1" alt="全景节点" projection="sphere" />
            </App>,
        );

        // 初始态只渲染静态预览，不建 WebGLRenderer
        expect(screen.getByRole("button", { name: "进入环视" })).toBeInTheDocument();
        expect(threeMocks.renderers).toHaveLength(0);

        // 点击「进入环视」后经共享媒体适配器拉取同源代理图并创建球面内壁
        fireEvent.click(screen.getByRole("button", { name: "进入环视" }));
        await waitFor(() => expect(threeMocks.renderers).toHaveLength(1));
        expect(imageStorageMocks.loadCorsSafeImageElement).toHaveBeenCalledWith(
            "/api/resources/r1/file?proxy=1",
            expect.any(AbortSignal),
        );
        expect(threeMocks.geometries[0]?.kind).toBe("sphere");
        expect(threeMocks.geometries[0]?.scale).toHaveBeenCalledWith(-1, 1, 1);

        // 节点内环视不挂 data-canvas-no-zoom，滚轮留给画布缩放
        expect(document.querySelector("[data-canvas-no-zoom]")).toBeNull();

        // 退出环视后显式 dispose 几何体/材质/纹理并 forceContextLoss
        fireEvent.click(screen.getByRole("button", { name: "退出环视" }));
        expect(threeMocks.geometries[0]?.dispose).toHaveBeenCalledTimes(1);
        expect(threeMocks.materials[0]?.dispose).toHaveBeenCalledTimes(1);
        expect(threeMocks.textures[0]?.dispose).toHaveBeenCalledTimes(1);
        expect(threeMocks.renderers[0]?.forceContextLoss).toHaveBeenCalledTimes(1);
        expect(threeMocks.renderers[0]?.dispose).toHaveBeenCalledTimes(1);
        expect(screen.getByRole("button", { name: "进入环视" })).toBeInTheDocument();
    });

    test("360° 柱面真正构建开放式柱面几何，兼容 1:1 与 4:1 图片并限幅仰俯角", async () => {
        const squareSpec = buildPanoramaGeometrySpec("cylinder", 1024, 1024);
        expect(squareSpec.kind).toBe("cylinder");
        if (squareSpec.kind === "cylinder") {
            expect(squareSpec.height).toBe(1800);
            expect(squareSpec.maxLat).toBe(45);
        }
        const stripSpec = buildPanoramaGeometrySpec("cylinder", 4096, 1024);
        expect(stripSpec.kind).toBe("cylinder");
        if (stripSpec.kind === "cylinder") {
            expect(stripSpec.height).toBe(785);
            expect(stripSpec.maxLat).toBeGreaterThanOrEqual(5);
            expect(stripSpec.maxLat).toBeLessThan(45);
        }

        const onProjectionChange = vi.fn();
        render(
            <App>
                <CanvasPanoramaViewer
                    src="/api/resources/r2/file?proxy=1"
                    alt="柱面节点"
                    projection="cylinder"
                    onProjectionChange={onProjectionChange}
                />
            </App>,
        );

        fireEvent.click(screen.getByRole("button", { name: "进入环视" }));
        await waitFor(() => expect(threeMocks.geometries[0]?.kind).toBe("cylinder"));

        fireEvent.click(screen.getByRole("button", { name: /当前 360° 柱面/ }));
        expect(onProjectionChange).toHaveBeenCalledWith("sphere");
    });

    test("拉图失败时立刻退出环视退回静态预览并展示明确错误提示，绝不卡死加载中", async () => {
        imageStorageMocks.loadCorsSafeImageElement.mockRejectedValue(new Error("全景图加载失败（HTTP 403）"));

        render(
            <App>
                <CanvasPanoramaViewer src="/api/resources/r3/file?proxy=1" alt="失败节点" />
            </App>,
        );

        fireEvent.click(screen.getByRole("button", { name: "进入环视" }));
        expect(await screen.findByText("全景图加载失败（HTTP 403）")).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "重试环视" })).toBeInTheDocument();
        expect(screen.queryByText("全景加载中...")).toBeNull();
    });

    test("全屏环视自动激活、支持滚轮调 FOV、方向键旋转、四向同步导出及 CORS SecurityError 清晰提示", async () => {
        const onCaptureCurrentView = vi.fn();
        const onExportFourViews = vi.fn();

        render(
            <App>
                <CanvasPanoramaViewer
                    src="https://cdn.example/pano.jpg"
                    alt="全屏全景"
                    immersive
                    onCaptureCurrentView={onCaptureCurrentView}
                    onExportFourViews={onExportFourViews}
                />
            </App>,
        );

        const exportFourBtn = await screen.findByRole("button", { name: "导出四向视图" });
        // 全屏自动挂 data-canvas-no-zoom 且外部域名经同源代理拉取
        const container = document.querySelector("[data-canvas-no-zoom]")!;
        expect(container).not.toBeNull();
        expect(imageStorageMocks.loadCorsSafeImageElement).toHaveBeenCalledWith(
            expect.stringContaining("/api/proxy"),
            expect.any(AbortSignal),
        );

        // 全屏滚轮调 FOV 与方向键旋转生效
        const canvas = threeMocks.renderers[0]!.domElement;
        const initialFov = threeMocks.cameras[0]!.fov;
        fireEvent.wheel(canvas, { deltaY: 200 });
        expect(threeMocks.cameras[0]!.fov).toBeGreaterThan(initialFov);

        const lookAtCallsBefore = threeMocks.cameras[0]!.lookAt.mock.calls.length;
        fireEvent.keyDown(container, { key: "ArrowRight" });
        expect(threeMocks.cameras[0]!.lookAt.mock.calls.length).toBeGreaterThan(lookAtCallsBefore);

        // 四向导出同步产出前/右/后/左 4 张 PNG Blob
        fireEvent.click(exportFourBtn);
        await waitFor(() => expect(onExportFourViews).toHaveBeenCalledTimes(1));
        const views = onExportFourViews.mock.calls[0]![0] as Array<{ label: string; yawDeg: number; blob: Blob }>;
        expect(views.map((v) => v.yawDeg)).toEqual([0, 90, 180, 270]);

        // 遇到 SecurityError 时给出清晰中文 CORS 提示
        threeMocks.setToBlobBehavior("cors");
        fireEvent.click(screen.getByRole("button", { name: "截取当前视角" }));
        expect(await screen.findByText(/缺少跨域配置.*CORS/)).toBeInTheDocument();
        expect(onCaptureCurrentView).not.toHaveBeenCalled();
    });

    test("静止时 0 requestAnimationFrame 空转，双指捏合缩放调整 FOV，拖拽释放后阻尼惯性自动停帧", async () => {
        const rafQueue = new Map<number, FrameRequestCallback>();
        let nextRafId = 1;
        let nowMs = 1000;
        vi.spyOn(performance, "now").mockImplementation(() => nowMs);
        const rafSpy = vi.spyOn(window, "requestAnimationFrame").mockImplementation((cb) => {
            const id = nextRafId++;
            rafQueue.set(id, cb);
            return id;
        });
        vi.spyOn(window, "cancelAnimationFrame").mockImplementation((id) => {
            rafQueue.delete(id);
        });
        const flushOneRafFrame = (advanceMs = 16.67) => {
            nowMs += advanceMs;
            const entries = [...rafQueue.entries()];
            rafQueue.clear();
            entries.forEach(([, cb]) => cb(nowMs));
        };

        render(
            <App>
                <CanvasPanoramaViewer src="/api/resources/r4/file?proxy=1" alt="按需渲染节点" immersive />
            </App>,
        );

        await waitFor(() => expect(threeMocks.renderers).toHaveLength(1));
        const renderer = threeMocks.renderers[0]!;
        const camera = threeMocks.cameras[0]!;
        const canvas = renderer.domElement;

        // 首帧同步绘制 1 次后，静止期不注册任何 rAF，彻底 0 GPU 空转
        expect(renderer.render).toHaveBeenCalledTimes(1);
        expect(rafSpy).not.toHaveBeenCalled();

        // 双指外扩捏合：间距由 100 扩到 200 -> FOV 减小（放大视角）并按需排 1 帧
        const fovBeforePinch = camera.fov;
        fireEvent.pointerDown(canvas, { pointerId: 1, pointerType: "touch", clientX: 100, clientY: 100 });
        fireEvent.pointerDown(canvas, { pointerId: 2, pointerType: "touch", clientX: 200, clientY: 100 });
        fireEvent.pointerMove(canvas, { pointerId: 2, pointerType: "touch", clientX: 300, clientY: 100 });
        expect(camera.fov).toBeLessThan(fovBeforePinch);
        expect(rafQueue.size).toBe(1);
        flushOneRafFrame();
        expect(renderer.render).toHaveBeenCalledTimes(2);
        expect(rafQueue.size).toBe(0);
        fireEvent.pointerUp(canvas, { pointerId: 2, pointerType: "touch", clientX: 300, clientY: 100 });
        fireEvent.pointerUp(canvas, { pointerId: 1, pointerType: "touch", clientX: 100, clientY: 100 });

        // 单指拖拽释放触发阻尼惯性滑行，速度衰减后自动停帧（队列归零）
        nowMs += 20;
        fireEvent.pointerDown(canvas, { pointerId: 3, pointerType: "mouse", button: 0, clientX: 100, clientY: 100 });
        nowMs += 16;
        fireEvent.pointerMove(canvas, { pointerId: 3, pointerType: "mouse", button: 0, clientX: 160, clientY: 100 });
        flushOneRafFrame(0);
        nowMs += 16;
        fireEvent.pointerUp(canvas, { pointerId: 3, pointerType: "mouse", button: 0, clientX: 160, clientY: 100 });

        expect(rafQueue.size).toBe(1);
        const rendersBeforeInertia = renderer.render.mock.calls.length;
        let frames = 0;
        while (rafQueue.size > 0 && frames < 160) {
            flushOneRafFrame(16.67);
            frames += 1;
        }
        expect(frames).toBeGreaterThan(2);
        expect(frames).toBeLessThan(160);
        expect(rafQueue.size).toBe(0);
        expect(renderer.render.mock.calls.length).toBeGreaterThan(rendersBeforeInertia);
    });
});
