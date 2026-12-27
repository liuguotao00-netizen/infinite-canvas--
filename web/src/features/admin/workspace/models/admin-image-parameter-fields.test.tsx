import { App } from "antd";
import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";

vi.mock("./admin-capability-workspace", () => ({
    AdminCapabilityWorkspace: ({ main }: { main: React.ReactNode }) => <div>{main}</div>,
}));
vi.mock("./admin-image-protocol-fields", () => ({
    AdminImageProtocolPanel: () => null,
}));
vi.mock("./admin-model-capability-preview", () => ({
    AdminModelCapabilityPreview: ({ children }: { children: (theme: unknown) => React.ReactNode }) => <div>{children({})}</div>,
}));
vi.mock("./admin-image-parameter-editors", () => ({
    ImageParameterSchemaEditor: () => null,
    ImageParameterSizeEditor: () => null,
}));
vi.mock("@/shared/components/workbench/image-profile-controls", () => ({
    ImageProfileControls: () => null,
}));

import { emptyAdminImageCapability } from "@/shared/lib/image-capability-defaults";
import { AdminImageParametersPanel } from "./admin-image-parameter-fields";

function PanelHarness({ initial, onRoot }: { initial: Record<string, unknown>; onRoot: (next: Record<string, unknown>) => void }) {
    const [config, setConfig] = useState(initial);
    return (
        <App>
            <AdminImageParametersPanel
                config={config}
                protocol="openai-image"
                modelKey="gpt-image-1"
                onPatchRoot={(next) => {
                    setConfig(next);
                    onRoot(next);
                }}
            />
        </App>
    );
}

const imageConfig = (responseFormat: unknown) => ({
    version: 1,
    image: {
        ...emptyAdminImageCapability(),
        parameters: [{ name: "size", label: "尺寸", type: "string", values: ["1024x1024"], enabled: true, pricing: true }],
        responseFormat,
    },
});

describe("AdminImageParametersPanel responseFormat", () => {
    it("按 { supported, default } 对象回读并按对象写回，二次切换保持对象合同", () => {
        const onRoot = vi.fn();
        const { container } = render(<PanelHarness initial={imageConfig({ supported: true, default: "b64_json" })} onRoot={onRoot} />);

        // 回读对象默认值而不是把对象强转为字符串。
        expect(container.textContent).toContain("Base64（b64_json）");

        const combobox = screen.getByRole("combobox");
        fireEvent.mouseDown(combobox);
        fireEvent.click(screen.getByText("URL（url）"));
        const first = onRoot.mock.calls[0][0] as Record<string, unknown>;
        expect((first.image as Record<string, unknown>).responseFormat).toEqual({ supported: true, default: "url" });
        expect(container.textContent).toContain("URL（url）");

        fireEvent.mouseDown(screen.getByRole("combobox"));
        fireEvent.click(screen.getByText("Base64（b64_json）"));
        const second = onRoot.mock.calls[1][0] as Record<string, unknown>;
        expect((second.image as Record<string, unknown>).responseFormat).toEqual({ supported: true, default: "b64_json" });
    });

    it("选择具体格式时启用 supported 并写回对象合同", () => {
        const onRoot = vi.fn();
        render(<PanelHarness initial={imageConfig({ supported: false, default: "auto" })} onRoot={onRoot} />);
        fireEvent.mouseDown(screen.getByRole("combobox"));
        fireEvent.click(screen.getByText("URL（url）"));
        const first = onRoot.mock.calls[0][0] as Record<string, unknown>;
        expect((first.image as Record<string, unknown>).responseFormat).toEqual({ supported: true, default: "url" });
    });
});
