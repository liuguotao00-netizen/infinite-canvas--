import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { AgentMemoryCandidate } from "@/shared/api/agent-memory";

import { CanvasMemoryCandidateCard } from "./canvas-memory-candidate-card";

const sampleCandidates: AgentMemoryCandidate[] = [
    {
        id: "cand-1",
        canvasId: "p1",
        scope: "canvas",
        section: "notes",
        text: "视频一律采用 9:16 竖屏",
        reason: "来自你本轮对画幅的明确指定",
        status: "pending",
        createdAt: "2026-12-31T00:00:00Z",
    },
    {
        id: "cand-2",
        canvasId: "p1",
        scope: "global",
        section: "user",
        text: "口播文案语速控制在每秒 4 字",
        status: "pending",
        createdAt: "2026-12-31T00:00:01Z",
    },
];

describe("CanvasMemoryCandidateCard", () => {
    it("支持逐条勾选、切换作用域并提交确认", () => {
        const onConfirm = vi.fn();
        const onDismiss = vi.fn();
        render(
            <CanvasMemoryCandidateCard
                candidates={sampleCandidates}
                busy={false}
                onConfirm={onConfirm}
                onDismiss={onDismiss}
            />,
        );

        const confirmBtn = screen.getByRole("button", { name: "记住选中的" });
        expect(confirmBtn).toBeDisabled();

        // 勾选第 1 条并将其作用域从「仅本画布」切换为「所有画布」
        fireEvent.click(screen.getByRole("checkbox", { name: /视频一律采用 9:16 竖屏/ }));
        fireEvent.click(screen.getByRole("button", { name: "仅本画布" }));
        expect(screen.getAllByRole("button", { name: "所有画布" })).toHaveLength(2);

        expect(confirmBtn).not.toBeDisabled();
        fireEvent.click(confirmBtn);
        expect(onConfirm).toHaveBeenCalledWith([{ id: "cand-1", scope: "global", section: "notes" }]);

        // 点击「不用了」触发整批忽略
        fireEvent.click(screen.getByRole("button", { name: "不用了" }));
        expect(onDismiss).toHaveBeenCalledWith(["cand-1", "cand-2"]);
    });
});
