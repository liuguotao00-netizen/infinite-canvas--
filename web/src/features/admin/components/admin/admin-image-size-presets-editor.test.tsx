import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it } from "vitest";

import { emptyAdminImageCapability } from "@/shared/lib/image-capability-defaults";
import { imagePresetForRatio } from "@/shared/lib/image-size-presets";
import type { ImageCapabilityConfig } from "@/shared/types/image-capability";

import { AdminImageSizePresetsEditor } from "./admin-image-size-presets-editor";

function StatefulPresetsEditor({ initialProfile, tiers }: { initialProfile?: ImageCapabilityConfig; tiers?: string[] }) {
    const [profile, setProfile] = useState<ImageCapabilityConfig>(() => initialProfile ?? { ...emptyAdminImageCapability(), size: { ...emptyAdminImageCapability().size, parameter: "size" } });
    return (
        <AdminImageSizePresetsEditor
            profile={profile}
            tiers={tiers}
            onChange={(size) => setProfile((current) => ({ ...current, size: { ...current.size, ...size } }))}
        />
    );
}

describe("AdminImageSizePresetsEditor (方案 A：K 档位切换 + 融合卡片网格)", () => {
    it("选择常用比例后保留其他 K 档位与未启用卡片，支持卡片内联改像素、设默认与一键同步到其他 K", () => {
        render(<StatefulPresetsEditor />);

        expect(screen.getByRole("tab", { name: /1K/ }).getAttribute("aria-selected")).toBe("true");
        expect(screen.getByRole("tab", { name: /2K/ }).getAttribute("aria-selected")).toBe("false");
        expect(screen.getByRole("tab", { name: /4K/ }).getAttribute("aria-selected")).toBe("false");

        // 点击 1K「选择常用比例」
        fireEvent.click(screen.getByRole("button", { name: "选择常用比例" }));

        // 1K 应已启用 6 个常用比例，2K / 4K 标签页依然保留
        expect(screen.getByRole("tab", { name: /1K.*6 项/ })).toBeTruthy();
        expect(screen.getByRole("tab", { name: /2K.*未启用/ })).toBeTruthy();
        expect(screen.getByRole("tab", { name: /4K.*未启用/ })).toBeTruthy();

        // 未启用比例（3:2）以预览卡片展示，点击整卡即启用并展开内联宽高框
        const card32 = screen.getByRole("button", { name: /3:2.*1536 × 1024/ });
        fireEvent.click(card32);
        expect(screen.getByRole("tab", { name: /1K.*7 项/ })).toBeTruthy();
        expect(screen.getByLabelText("1K 3:2 宽度像素")).toBeTruthy();
        expect(screen.getByLabelText("1K 3:2 高度像素")).toBeTruthy();

        // 点击星标将 16:9 设为默认输出
        fireEvent.click(screen.getByRole("button", { name: "将 16:9 设为默认输出" }));
        expect(screen.getByRole("button", { name: "16:9 已是默认输出" }).getAttribute("aria-pressed")).toBe("true");

        // 一键同步 1K 的 7 个比例到 2K 与 4K
        fireEvent.click(screen.getByRole("button", { name: /同步到其他 K/ }));
        expect(screen.getByRole("tab", { name: /2K.*7 项/ })).toBeTruthy();
        expect(screen.getByRole("tab", { name: /4K.*7 项/ })).toBeTruthy();

        // 切换到 2K 验证推荐像素已自动换算且可清空本档不影响 1K/4K
        fireEvent.click(screen.getByRole("tab", { name: /2K/ }));
        expect((screen.getByLabelText("2K 1:1 宽度像素") as HTMLInputElement).value).toBe("2048");
        fireEvent.click(screen.getByRole("button", { name: /清空本档/ }));
        expect(screen.getByRole("tab", { name: /2K.*未启用/ })).toBeTruthy();
        expect(screen.getByRole("tab", { name: /1K.*7 项/ })).toBeTruthy();
        expect(screen.getByRole("tab", { name: /4K.*7 项/ })).toBeTruthy();
    });

    it("[M-D2] 宽/高像素支持删空与逐位输入草稿态，onBlur 时才执行校验提交，且支持 1.5k 档位预设", () => {
        const preset15k = imagePresetForRatio("1.5k", "1:1");
        expect(preset15k).toEqual({ tier: "1.5k", ratio: "1:1", width: 1536, height: 1536, size: "1536x1536" });

        render(<StatefulPresetsEditor tiers={["1k", "1.5k", "2k"]} />);
        fireEvent.click(screen.getByRole("button", { name: "选择常用比例" }));

        const widthInput = screen.getByLabelText("1K 1:1 宽度像素") as HTMLInputElement;
        expect(widthInput.value).toBe("1024");

        // 删空与逐位输入中间态 "1" -> "12" -> "1280" 不触发报错也不回弹
        fireEvent.change(widthInput, { target: { value: "" } });
        expect(screen.queryByRole("alert")).toBeNull();
        fireEvent.change(widthInput, { target: { value: "12" } });
        expect(screen.queryByRole("alert")).toBeNull();
        fireEvent.change(widthInput, { target: { value: "1280" } });
        expect(screen.queryByRole("alert")).toBeNull();

        // onBlur 时提交合法像素
        fireEvent.blur(widthInput);
        expect(screen.queryByRole("alert")).toBeNull();
        expect(widthInput.value).toBe("1280");

        // 输入非法像素（过小如 12）后 onBlur 才触发校验报错
        fireEvent.change(widthInput, { target: { value: "12" } });
        expect(screen.queryByRole("alert")).toBeNull();
        fireEvent.blur(widthInput);
        expect(screen.getByRole("alert")).toBeTruthy();
    });
});
