import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";

import { CanvasNodeOutpaintDialog } from "./canvas-node-outpaint-dialog";

describe("CanvasNodeOutpaintDialog", () => {
    test("切换 16:9 画幅预设并提交正确的扩图参数", () => {
        const onConfirm = vi.fn();
        const onClose = vi.fn();

        render(
            <CanvasNodeOutpaintDialog
                open
                imageUrl="https://cdn.example/photo.png"
                sourceWidth={1000}
                sourceHeight={1000}
                onClose={onClose}
                onConfirm={onConfirm}
            />,
        );

        fireEvent.click(screen.getByRole("button", { name: "16:9" }));
        fireEvent.click(screen.getByRole("button", { name: /生成扩图/ }));

        expect(onConfirm).toHaveBeenCalledTimes(1);
        const payload = onConfirm.mock.calls[0]?.[0];
        expect(payload.preset).toBe("16:9");
        expect(payload.leftPct).toBeGreaterThan(0);
        expect(payload.rightPct).toBeGreaterThan(0);
    });
});
