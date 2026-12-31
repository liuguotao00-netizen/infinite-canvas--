import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";

import type { CapabilitySpec } from "@/shared/api/logical-models";
import { LogicalModelDefaultOptionsEditor } from "./logical-model-default-options";

describe("LogicalModelDefaultOptionsEditor 友好标签映射", () => {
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
    });

    test("fpsBand 下拉展示友好中文帧率标签且写回规范档位值", async () => {
        const onChange = vi.fn();
        const spec: CapabilitySpec = {
            version: 1,
            capability: "video",
            options: {
                fpsBand: { values: ["le30", "le60", "le120"] },
            },
        };

        render(<LogicalModelDefaultOptionsEditor spec={spec} value={{}} onChange={onChange} />);

        const select = screen.getByRole("combobox");
        fireEvent.mouseDown(select);
        expect(await screen.findByText("≤30fps")).toBeTruthy();
        expect(screen.getByText("≤60fps")).toBeTruthy();
        expect(screen.getByText("≤120fps")).toBeTruthy();

        fireEvent.click(screen.getByText("≤60fps"));
        expect(onChange).toHaveBeenCalledWith({ fpsBand: "le60" });
    });

    test("视频 4 项扩展参数展示中文标签并支持布尔选项开启/关闭选择", async () => {
        const onChange = vi.fn();
        const spec: CapabilitySpec = {
            version: 1,
            capability: "video",
            options: {
                videoPromptExtend: { values: [true, false] },
                videoOutputFormat: { values: ["mp4", "mov"] },
                videoCameraFixed: { values: [true, false] },
                videoReturnLastFrame: { values: [true, false] },
            },
        };

        render(<LogicalModelDefaultOptionsEditor spec={spec} value={{}} onChange={onChange} />);

        expect(screen.getByText("智能优化提示词")).toBeTruthy();
        expect(screen.getByText("输出格式")).toBeTruthy();
        expect(screen.getByText("固定镜头")).toBeTruthy();
        expect(screen.getByText("返回尾帧")).toBeTruthy();

        const comboboxes = screen.getAllByRole("combobox");
        fireEvent.mouseDown(comboboxes[0]!);
        expect(await screen.findByText("开启")).toBeTruthy();
        expect(screen.getByText("关闭")).toBeTruthy();
        fireEvent.click(screen.getByText("开启"));
        expect(onChange).toHaveBeenCalledWith({ videoPromptExtend: "true" });
    });
});
