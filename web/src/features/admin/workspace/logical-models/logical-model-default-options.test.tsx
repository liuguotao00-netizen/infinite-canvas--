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
});
