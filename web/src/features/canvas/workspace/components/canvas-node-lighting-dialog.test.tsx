import { fireEvent, render, screen } from "@testing-library/react";
import { App } from "antd";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { CanvasNodeLightingPanel } from "./canvas-node-lighting-dialog";

beforeEach(() => {
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(null);
});

afterEach(() => {
    vi.restoreAllMocks();
});

function renderPanel(overrides: Partial<Parameters<typeof CanvasNodeLightingPanel>[0]> = {}) {
    const onClose = vi.fn();
    const onConfirm = vi.fn();
    render(
        <App>
            <CanvasNodeLightingPanel
                dataUrl="data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
                onClose={onClose}
                onConfirm={onConfirm}
                {...overrides}
            />
        </App>,
    );
    return { onClose, onConfirm };
}

describe("CanvasNodeLightingPanel (无暗罩悬浮面板与 WebP 真实光影预设硬切)", () => {
    test("展示 3D 光源球、6 方位快捷点与 8 套影视预设，并正确提交参数与编译后的打光提示词", () => {
        const { onConfirm } = renderPanel();

        expect(screen.getByText("AI 打光编辑器")).toBeTruthy();
        expect(screen.getByRole("slider", { name: "拖动调整主光源方向" })).toBeTruthy();

        // 切换到 左侧 主光（270°/0°）
        fireEvent.click(screen.getByRole("button", { name: "左侧" }));
        expect(screen.getByText("方位角 270°")).toBeTruthy();

        // 切换 3D 球视角（透视球 -> 正面网）
        const frontModeBtn = screen.getByRole("button", { name: "正面网" });
        fireEvent.click(frontModeBtn);
        expect(frontModeBtn.getAttribute("aria-pressed")).toBe("true");

        // 开启轮廓光并选择色温快选
        fireEvent.click(screen.getByRole("switch", { name: "轮廓光" }));
        fireEvent.click(screen.getByRole("button", { name: "暖钨丝光" }));

        // 选择影视预设「伦勃朗光」
        const rembrandtBtn = screen.getByRole("button", { name: /伦勃朗光/ });
        fireEvent.click(rembrandtBtn);
        expect(rembrandtBtn.getAttribute("aria-pressed")).toBe("true");

        // 填写智能模式补充描述
        const smartInput = screen.getByPlaceholderText(/简单描述你想实现的打光氛围/);
        fireEvent.change(smartInput, { target: { value: "黄昏柔和窗光" } });

        // 提交生成
        fireEvent.click(screen.getByRole("button", { name: /生成打光效果/ }));
        expect(onConfirm).toHaveBeenCalledTimes(1);
        const [submittedOptions, submittedPrompt] = onConfirm.mock.calls[0]!;
        expect(submittedOptions).toEqual({
            azimuth: 270,
            elevation: 0,
            brightness: 50,
            rimLight: true,
            stylePreset: "rembrandt",
            smartMode: true,
            lightColor: "#ffb86c",
        });
        expect(submittedPrompt).toContain("Rembrandt lighting");
        expect(submittedPrompt).toContain("黄昏柔和窗光");
        expect(submittedPrompt).toContain("left side, pure side-light");
        expect(submittedPrompt).toContain("add clear rim light");
        expect(submittedPrompt).toContain("#ffb86c");
    });

    test("支持键盘方向键微调光源球、重置参数与自定义提示词模板恢复默认", () => {
        const { onConfirm } = renderPanel();

        const sphere = screen.getByRole("slider", { name: "拖动调整主光源方向" });
        fireEvent.keyDown(sphere, { key: "ArrowRight" });
        fireEvent.keyDown(sphere, { key: "ArrowUp" });
        expect(screen.getByText("方位角 15°")).toBeTruthy();
        expect(screen.getByText("俯仰角 10°")).toBeTruthy();

        // 打开提示词模板弹窗修改并保存
        fireEvent.click(screen.getByRole("button", { name: /设置提示词/ }));
        const templateTextarea = screen.getByLabelText("打光提示词模板");
        fireEvent.change(templateTextarea, { target: { value: "custom studio lighting, {{lightDirectionPrompt}}" } });
        fireEvent.click(screen.getByRole("button", { name: "保存模板" }));

        // 重置参数还原角度到 0°/0°
        fireEvent.click(screen.getByRole("button", { name: /重置参数/ }));
        expect(screen.getByText("方位角 0°")).toBeTruthy();
        expect(screen.getByText("俯仰角 0°")).toBeTruthy();

        fireEvent.click(screen.getByRole("button", { name: /生成打光效果/ }));
        const [, prompt] = onConfirm.mock.calls[0]!;
        expect(prompt).toContain("custom studio lighting");
        // 即便自定义模板未写 {{consistencyPrompt}}，也自动前置防灯具穿帮约束
        expect(prompt).toContain("this is a lighting-only edit of the reference image");
    });
});
