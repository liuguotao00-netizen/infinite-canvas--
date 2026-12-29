import { describe, expect, test } from "vitest";

import type { CanvasAgentActionCard, CanvasAgentWork } from "@/features/canvas/types/canvas-agent-work";
import {
    AGENT_IDLE_POLL_MS,
    agentPollInterval,
    hasActiveAgentActions,
    hasActiveAgentWork,
} from "./canvas-agent-polling";

function card(approval: string, attempt: string): CanvasAgentActionCard {
    return { approval: { state: approval }, attempt: { state: attempt } } as unknown as CanvasAgentActionCard;
}

describe("canvas-agent-polling", () => {
    test("空闲或终态历史不触发活动轮询", () => {
        expect(hasActiveAgentWork(undefined)).toBe(false);
        expect(hasActiveAgentWork({ version: 1 } as CanvasAgentWork)).toBe(false);
        expect(hasActiveAgentActions([])).toBe(false);
        expect(hasActiveAgentActions([card("approved", "completed"), card("rejected", "closed"), card("approved", "failed")])).toBe(false);
    });

    test("待批准、待核对、等待调用与待答表单保持短间隔", () => {
        expect(hasActiveAgentActions([card("pending", "waiting")])).toBe(true);
        expect(hasActiveAgentActions([card("approved", "unconfirmed")])).toBe(true);
        expect(hasActiveAgentActions([card("approved", "claimed")])).toBe(true);
        expect(hasActiveAgentWork({ version: 2, waiting: { status: "waiting" } } as unknown as CanvasAgentWork)).toBe(true);
        expect(hasActiveAgentWork({ version: 2, form: { state: "waiting_input" } } as unknown as CanvasAgentWork)).toBe(true);
        expect(hasActiveAgentWork({ version: 2, waiting: { status: "resumed" } } as unknown as CanvasAgentWork)).toBe(false);
    });

    test("轮询间隔：空闲退到兜底间隔，活动保持短间隔", () => {
        expect(agentPollInterval(false, 4000)).toBe(AGENT_IDLE_POLL_MS);
        expect(agentPollInterval(true, 4000)).toBe(4000);
    });
});
