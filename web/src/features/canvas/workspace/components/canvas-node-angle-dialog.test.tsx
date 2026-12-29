import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { buildAngleLabel } from "../canvas-image-generation-shared";
import { ANGLE_DEFAULT_PARAMS, CanvasNodeAnglePanel } from "./canvas-node-angle-dialog";

describe("CanvasNodeAnglePanel (3D 视角球与天空盒无暗罩悬浮面板硬切)", () => {
    it("支持摄像头轨道球与天空盒双模式切换、预设角度、方向微调、重置与确认", () => {
        const onConfirm = vi.fn();
        const onClose = vi.fn();
        render(
            <CanvasNodeAnglePanel
                dataUrl="data:image/png;base64,iVBORw0KGgo="
                onClose={onClose}
                onConfirm={onConfirm}
            />,
        );

        // 默认摄像头轨道球模式
        expect(document.querySelector('[data-angle-mode="camera"]')).toBeTruthy();
        expect(screen.getByText("45° / 0° · 4.8 中景")).toBeTruthy();

        // 点击「背面」常用角度预设（180° / 0°）
        fireEvent.click(screen.getAllByRole("button", { name: "背面" })[0]!);
        expect(screen.getByText("180° / 0° · 4.8 中景")).toBeTruthy();

        // 点击「向上俯仰」方向微调按钮（+5°）
        fireEvent.click(screen.getByRole("button", { name: "向上俯仰" }));
        expect(screen.getByText("180° / 5° · 4.8 中景")).toBeTruthy();

        // 切换到天空盒模式并展示六面标签
        fireEvent.click(screen.getByRole("button", { name: "天空盒" }));
        expect(document.querySelector('[data-angle-mode="skybox"]')).toBeTruthy();
        expect(screen.getByText("顶面")).toBeTruthy();
        expect(screen.getByText("底面")).toBeTruthy();

        // 切换广角镜头后确认提交
        fireEvent.click(screen.getByRole("button", { name: "广角" }));
        fireEvent.click(screen.getByRole("button", { name: "生成新角度" }));
        expect(onConfirm).toHaveBeenCalledWith({
            horizontalAngle: 180,
            pitchAngle: 5,
            cameraDistance: 4.8,
            wideAngle: true,
        });

        // 重置恢复默认参数
        fireEvent.click(screen.getByRole("button", { name: "重置" }));
        expect(screen.getByText(`${ANGLE_DEFAULT_PARAMS.horizontalAngle}° / ${ANGLE_DEFAULT_PARAMS.pitchAngle}° · 4.8 中景`)).toBeTruthy();
    });

    it("buildAngleLabel 正确输出背面 180°、俯拍、仰拍与近中全景语义", () => {
        expect(buildAngleLabel({ horizontalAngle: 180, pitchAngle: 60, cameraDistance: 2.5, wideAngle: true }))
            .toContain("背面视角（180 度）");
        expect(buildAngleLabel({ horizontalAngle: 180, pitchAngle: 60, cameraDistance: 2.5, wideAngle: true }))
            .toContain("俯拍 60 度");
        expect(buildAngleLabel({ horizontalAngle: -90, pitchAngle: -45, cameraDistance: 8.5, wideAngle: false }))
            .toContain("向左环绕 90 度");
        expect(buildAngleLabel({ horizontalAngle: -90, pitchAngle: -45, cameraDistance: 8.5, wideAngle: false }))
            .toContain("全景");
    });
});
