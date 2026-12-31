import { ConfigProvider } from "antd";
import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { beforeEach, describe, expect, test, vi } from "vitest";

import { emptyAdminImageCapability } from "@/shared/lib/image-capability-defaults";
import type { ImageCapabilityConfig } from "@/shared/types/image-capability";

import { ImageSizeMatrixEditor } from "./image-size-matrix-editor";

function buildProfile(): ImageCapabilityConfig {
    return {
        ...emptyAdminImageCapability(),
        parameters: [
            { name: "imageResolution", label: "分辨率", type: "string", values: ["1k", "2k"], default: "2k", enabled: true },
            { name: "size", label: "尺寸", type: "string", values: ["1024x1024", "2048x2048"], default: "2048x2048", enabled: true },
        ],
        resolution: {
            supported: true,
            values: ["1k", "2k"],
            default: "2k",
        },
        size: {
            parameter: "size",
            values: ["1024x1024", "2048x2048"],
            default: "2048x2048",
            allowCustom: false,
            presets: [
                { tier: "1k", ratio: "1:1", width: 1024, height: 1024, size: "1024x1024" },
                { tier: "2k", ratio: "1:1", width: 2048, height: 2048, size: "2048x2048" },
            ],
        },
    };
}

describe("ImageSizeMatrixEditor 横纵像素直改矩阵", () => {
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

    test("禁用态展示跨档位横纵像素且隐藏编辑操作", () => {
        render(
            <ConfigProvider>
                <ImageSizeMatrixEditor profile={buildProfile()} disabled />
            </ConfigProvider>,
        );

        expect(screen.getByText("1K")).toBeTruthy();
        expect(screen.getByText("2K")).toBeTruthy();
        expect(screen.getByText("1024 × 1024")).toBeTruthy();
        expect(screen.getByText("2048 × 2048")).toBeTruthy();
        expect(screen.queryByText(/添加比例/)).toBeNull();
    });

    test("编辑态可直接修改单格宽高并写回 size.presets", () => {
        const onChangeSize = vi.fn();

        function Harness() {
            const [profile, setProfile] = useState<ImageCapabilityConfig>(buildProfile);
            return (
                <ConfigProvider>
                    <ImageSizeMatrixEditor
                        profile={profile}
                        onChangeSize={(nextSize) => {
                            onChangeSize(nextSize);
                            setProfile((prev) => ({ ...prev, size: nextSize }));
                        }}
                    />
                </ConfigProvider>
            );
        }

        render(<Harness />);
        const widthInput = screen.getByLabelText("2K 1:1 宽") as HTMLInputElement;
        fireEvent.change(widthInput, { target: { value: "2160" } });

        expect(onChangeSize).toHaveBeenCalled();
        const latest = onChangeSize.mock.calls[onChangeSize.mock.calls.length - 1]![0] as ImageCapabilityConfig["size"];
        expect(latest.presets?.find((p) => p.tier === "2k" && p.ratio === "1:1")?.size).toBe("2160x2048");
    });

    test("支持单个 K 档位独立禁用与重新启用某比例（如 1K 保留、2K 禁用再启用）", () => {
        const onChangeSize = vi.fn();

        function Harness() {
            const [profile, setProfile] = useState<ImageCapabilityConfig>(buildProfile);
            return (
                <ConfigProvider>
                    <ImageSizeMatrixEditor
                        profile={profile}
                        onChangeSize={(nextSize) => {
                            onChangeSize(nextSize);
                            setProfile((prev) => ({ ...prev, size: nextSize }));
                        }}
                    />
                </ConfigProvider>
            );
        }

        render(<Harness />);
        fireEvent.click(screen.getByLabelText("禁用 2K 1:1"));
        expect(screen.queryByLabelText("2K 1:1 宽")).toBeNull();
        expect(screen.getByLabelText("1K 1:1 宽")).toBeTruthy();

        const enableBtn = screen.getByLabelText("为 2K 启用 1:1");
        fireEvent.click(enableBtn);
        expect(screen.getByLabelText("2K 1:1 宽")).toBeTruthy();
    });

    test("编辑态可通过表头启用新分辨率档位并单次原子触发 onChangeTiers（不与 onChangeSize 并发覆盖）", () => {
        const onChangeTiers = vi.fn();
        const onChangeSize = vi.fn();
        render(
            <ConfigProvider>
                <ImageSizeMatrixEditor
                    profile={buildProfile()}
                    onChangeTiers={onChangeTiers}
                    onChangeSize={onChangeSize}
                />
            </ConfigProvider>,
        );

        fireEvent.click(screen.getByText("+4K"));
        expect(onChangeTiers).toHaveBeenCalledWith(["1k", "2k", "4k"], "2k");
        expect(onChangeSize).not.toHaveBeenCalled();
    });

    test("自由协议模式（无 parameters）自动展开 1K/2K/4K 横纵矩阵", () => {
        const freeProfile: ImageCapabilityConfig = {
            ...emptyAdminImageCapability(),
            size: {
                parameter: "size",
                values: ["1024x1024", "2048x2048", "2880x2880"],
                default: "2048x2048",
                allowCustom: false,
                presets: [
                    { tier: "1k", ratio: "1:1", width: 1024, height: 1024, size: "1024x1024" },
                    { tier: "2k", ratio: "1:1", width: 2048, height: 2048, size: "2048x2048" },
                    { tier: "4k", ratio: "1:1", width: 2880, height: 2880, size: "2880x2880" },
                ],
            },
        };
        render(
            <ConfigProvider>
                <ImageSizeMatrixEditor profile={freeProfile} onChangeSize={vi.fn()} />
            </ConfigProvider>,
        );
        expect(screen.getByText("1K")).toBeTruthy();
        expect(screen.getByText("2K")).toBeTruthy();
        expect(screen.getByText("4K")).toBeTruthy();
        expect((screen.getByLabelText("4K 1:1 宽") as HTMLInputElement).value).toBe("2880");
    });
});
