import { useState, type ReactNode } from "react";
import { App, ConfigProvider } from "antd";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import type { CameraControlOptions } from "@/shared/types/canvas";
import {
    APERTURES,
    APERTURE_META,
    CAMERA_PROFILES,
    DEFAULT_CAMERA_CONTROL,
    FOCAL_LENGTHS,
    LENS_PROFILES,
    buildCameraPrompt,
} from "../utils/canvas-camera";
import { CanvasCameraControl } from "./canvas-camera-control";

const originalClipboardDescriptor = Object.getOwnPropertyDescriptor(navigator, "clipboard");

function mockClipboard(writeText: ReturnType<typeof vi.fn>) {
    Object.defineProperty(navigator, "clipboard", {
        configurable: true,
        value: { writeText },
    });
}

function renderWithAntd(ui: ReactNode) {
    return render(
        <ConfigProvider theme={{ token: { motion: false } }}>
            <App>{ui}</App>
        </ConfigProvider>,
    );
}

beforeEach(() => {
    mockClipboard(vi.fn().mockResolvedValue(undefined));
});

afterEach(() => {
    if (originalClipboardDescriptor) {
        Object.defineProperty(navigator, "clipboard", originalClipboardDescriptor);
    } else {
        Reflect.deleteProperty(navigator, "clipboard");
    }
});

describe("CanvasCameraControl", () => {
    test("触发按钮不在 [data-node-id] 子树内时点击仍可正常弹出居中 Modal（含 iconOnly 入口）", async () => {
        const onChange = vi.fn();
        renderWithAntd(
            <div data-testid="floating-panel-outside-node">
                <CanvasCameraControl iconOnly onChange={onChange} />
            </div>,
        );

        const trigger = screen.getByRole("button", { name: "摄像机" });
        expect(trigger.closest("[data-node-id]")).toBeNull();

        fireEvent.click(trigger);

        expect(await screen.findByText("摄像机控制")).toBeInTheDocument();
        expect(screen.getByText("为当前图片生成设置镜头、焦距与光圈")).toBeInTheDocument();
        expect(document.querySelector(".ant-modal-centered")).not.toBeNull();
        expect(document.querySelector("[data-canvas-no-zoom]")).not.toBeNull();
        expect(onChange).not.toHaveBeenCalled();
    });

    test("修改四项参数与开关后点击关闭或按 Esc 直接丢弃草稿，绝不触发 onChange", async () => {
        const onChange = vi.fn();
        const initial: CameraControlOptions = {
            enabled: false,
            camera: CAMERA_PROFILES[0].id,
            lens: LENS_PROFILES[0].id,
            focalLength: 50,
            aperture: 4,
        };

        renderWithAntd(<CanvasCameraControl value={initial} onChange={onChange} />);

        fireEvent.click(screen.getByRole("button", { name: "摄像机" }));
        await screen.findByText("摄像机控制");

        fireEvent.click(screen.getByRole("button", { name: "下一项相机" }));
        fireEvent.click(screen.getByRole("button", { name: "下一项镜头" }));
        fireEvent.click(screen.getByRole("button", { name: "下一项焦距" }));
        fireEvent.click(screen.getByRole("button", { name: "下一项光圈" }));
        fireEvent.click(screen.getByRole("switch", { name: "摄像机控制" }));

        expect(screen.getByTestId("camera-control-summary")).toHaveTextContent(
            `${CAMERA_PROFILES[1].zhName} · ${LENS_PROFILES[1].zhName} · 65mm · f/5.6`,
        );

        // 点击关闭按钮丢弃草稿
        fireEvent.click(screen.getByRole("button", { name: "关闭" }));
        await waitFor(() => {
            expect(screen.queryByText("摄像机控制")).not.toBeInTheDocument();
        });
        expect(screen.getByRole("button", { name: "摄像机" })).toHaveAttribute("aria-expanded", "false");
        expect(onChange).not.toHaveBeenCalled();

        // 再次打开确认已恢复为初始值，未被草稿污染
        fireEvent.click(screen.getByRole("button", { name: "摄像机" }));
        expect(await screen.findByTestId("camera-control-summary")).toHaveTextContent(
            `${CAMERA_PROFILES[0].zhName} · ${LENS_PROFILES[0].zhName} · 50mm · f/4`,
        );

        // 再次修改后按 Escape 取消同样不触发 onChange
        fireEvent.click(screen.getByRole("button", { name: "下一项相机" }));
        fireEvent.keyDown(document.querySelector(".ant-modal-wrap") as Element, {
            key: "Escape",
            code: "Escape",
            keyCode: 27,
        });
        await waitFor(() => {
            expect(screen.queryByText("摄像机控制")).not.toBeInTheDocument();
        });
        expect(onChange).not.toHaveBeenCalled();
    });

    test("摘要栏实时更新、四列支持首尾循环切换、展示细化光圈文案且「重置参数」恢复默认值", async () => {
        const onChange = vi.fn();
        const edgeInitial: CameraControlOptions = {
            enabled: true,
            camera: CAMERA_PROFILES[0].id,
            lens: LENS_PROFILES[LENS_PROFILES.length - 1].id,
            focalLength: FOCAL_LENGTHS[0],
            aperture: APERTURES[0],
        };

        renderWithAntd(<CanvasCameraControl value={edgeInitial} onChange={onChange} />);

        fireEvent.click(screen.getByRole("button", { name: "摄像机" }));
        await screen.findByText("摄像机控制");

        // 初始状态展示了细化后的 f/1.2 极大光圈说明
        expect(screen.getAllByText(APERTURE_META[1.2].zhName).length).toBeGreaterThan(0);

        // 首项点「上一项」回绕到末项；末项点「下一项」回绕到首项
        fireEvent.click(screen.getByRole("button", { name: "上一项相机" }));
        fireEvent.click(screen.getByRole("button", { name: "下一项镜头" }));
        fireEvent.click(screen.getByRole("button", { name: "上一项焦距" }));
        fireEvent.click(screen.getByRole("button", { name: "上一项光圈" }));

        const lastCamera = CAMERA_PROFILES[CAMERA_PROFILES.length - 1];
        const firstLens = LENS_PROFILES[0];
        const lastFocal = FOCAL_LENGTHS[FOCAL_LENGTHS.length - 1];
        const lastAperture = APERTURES[APERTURES.length - 1];

        expect(screen.getByTestId("camera-control-summary")).toHaveTextContent(
            `${lastCamera.zhName} · ${firstLens.zhName} · ${lastFocal}mm · f/${lastAperture}`,
        );
        expect(screen.getAllByText(APERTURE_META[lastAperture].zhName).length).toBeGreaterThan(0);

        // 点击「重置参数」恢复默认四项，保持当前开关状态且不触发 onChange
        fireEvent.click(screen.getByRole("button", { name: /重置参数/ }));

        const defaultCamera = CAMERA_PROFILES.find((item) => item.id === DEFAULT_CAMERA_CONTROL.camera)!;
        const defaultLens = LENS_PROFILES.find((item) => item.id === DEFAULT_CAMERA_CONTROL.lens)!;
        expect(screen.getByTestId("camera-control-summary")).toHaveTextContent(
            `${defaultCamera.zhName} · ${defaultLens.zhName} · ${DEFAULT_CAMERA_CONTROL.focalLength}mm · f/${DEFAULT_CAMERA_CONTROL.aperture}`,
        );
        expect(screen.getByRole("switch", { name: "摄像机控制" })).toBeChecked();
        expect(onChange).not.toHaveBeenCalled();
    });

    test("点击「复制提示词」严格复制 buildCameraPrompt(draft) 并通过 message 提示；失败时友好提示", async () => {
        const writeText = vi.fn().mockResolvedValue(undefined);
        mockClipboard(writeText);

        renderWithAntd(
            <CanvasCameraControl
                value={{
                    enabled: false,
                    camera: "arri_alexa_mini_lf",
                    lens: "cooke_s7i",
                    focalLength: 35,
                    aperture: 2.8,
                }}
                onChange={vi.fn()}
            />,
        );

        fireEvent.click(screen.getByRole("button", { name: "摄像机" }));
        await screen.findByText("摄像机控制");

        // 修改一次光圈，验证复制的是最新草稿编译结果
        fireEvent.click(screen.getByRole("button", { name: "下一项光圈" }));

        const expectedDraft: CameraControlOptions = {
            enabled: false,
            camera: "arri_alexa_mini_lf",
            lens: "cooke_s7i",
            focalLength: 35,
            aperture: 4,
        };

        fireEvent.click(screen.getByRole("button", { name: /复制提示词/ }));

        await waitFor(() => {
            expect(writeText).toHaveBeenCalledTimes(1);
        });
        expect(writeText).toHaveBeenCalledWith(buildCameraPrompt(expectedDraft));
        expect(await screen.findByText("已复制摄影提示词")).toBeInTheDocument();

        // 模拟剪贴板权限拒绝，验证友好提示且不抛错
        writeText.mockRejectedValueOnce(new Error("permission denied"));
        fireEvent.click(screen.getByRole("button", { name: /复制提示词/ }));
        expect(await screen.findByText("复制失败，请检查剪贴板权限")).toBeInTheDocument();
    });

    test("关闭开关再点「应用」，onChange 收到 enabled=false 且四项参数完整保留，重新打开无损恢复", async () => {
        const onChangeSpy = vi.fn();

        function Harness() {
            const [value, setValue] = useState<CameraControlOptions>({
                enabled: true,
                camera: "sony_venice_2",
                lens: "anamorphic_cooke",
                focalLength: 85,
                aperture: 1.4,
            });
            return (
                <CanvasCameraControl
                    value={value}
                    onChange={(next) => {
                        onChangeSpy(next);
                        setValue(next);
                    }}
                />
            );
        }

        renderWithAntd(<Harness />);

        fireEvent.click(screen.getByRole("button", { name: "摄像机" }));
        await screen.findByText("摄像机控制");

        const toggle = screen.getByRole("switch", { name: "摄像机控制" });
        expect(toggle).toBeChecked();
        fireEvent.click(toggle);
        expect(toggle).not.toBeChecked();

        fireEvent.click(screen.getByRole("button", { name: /应\s*用/ }));

        await waitFor(() => {
            expect(screen.queryByText("摄像机控制")).not.toBeInTheDocument();
        });

        expect(onChangeSpy).toHaveBeenCalledTimes(1);
        expect(onChangeSpy).toHaveBeenCalledWith({
            enabled: false,
            camera: "sony_venice_2",
            lens: "anamorphic_cooke",
            focalLength: 85,
            aperture: 1.4,
        });

        // 再次打开确认四项参数无损恢复且处于关闭态
        fireEvent.click(screen.getByRole("button", { name: "摄像机" }));
        const sony = CAMERA_PROFILES.find((item) => item.id === "sony_venice_2")!;
        const anamorphic = LENS_PROFILES.find((item) => item.id === "anamorphic_cooke")!;
        expect(await screen.findByTestId("camera-control-summary")).toHaveTextContent(
            `${sony.zhName} · ${anamorphic.zhName} · 85mm · f/1.4`,
        );
        expect(screen.getByRole("switch", { name: "摄像机控制" })).not.toBeChecked();
    });

    test("弹窗根容器阻止 mouseDown / pointerDown / wheel 冒泡至外层画布", async () => {
        const onMouseDown = vi.fn();
        const onPointerDown = vi.fn();
        const onWheel = vi.fn();

        renderWithAntd(
            <div onMouseDown={onMouseDown} onPointerDown={onPointerDown} onWheel={onWheel}>
                <CanvasCameraControl onChange={vi.fn()} />
            </div>,
        );

        fireEvent.click(screen.getByRole("button", { name: "摄像机" }));
        await screen.findByText("摄像机控制");

        const panel = document.querySelector("[data-canvas-no-zoom]") as HTMLElement;
        expect(panel).not.toBeNull();

        fireEvent.mouseDown(panel);
        fireEvent.pointerDown(panel);
        fireEvent.wheel(panel, { deltaY: -120 });

        expect(onMouseDown).not.toHaveBeenCalled();
        expect(onPointerDown).not.toHaveBeenCalled();
        expect(onWheel).not.toHaveBeenCalled();
    });
});
