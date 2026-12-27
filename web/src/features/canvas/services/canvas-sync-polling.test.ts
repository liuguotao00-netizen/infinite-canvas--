import assert from "node:assert/strict";
import { afterEach, beforeEach, test, vi } from "vitest";

import { startCanvasSyncPolling } from "./canvas-sync-polling";

beforeEach(() => {
    vi.useFakeTimers();
});

afterEach(() => {
    vi.useRealTimers();
});

test("polling uses the provided interval and external listen wake", async () => {
    const delays: number[] = [];
    let wake: (() => void) | undefined;
    let polls = 0;
    const stop = startCanvasSyncPolling(
        async () => {
            polls += 1;
        },
        {
            hidden: () => false,
            online: () => true,
            listen: () => () => undefined,
            schedule: (callback, delay) => {
                delays.push(delay);
                return setTimeout(callback, delay) as unknown as ReturnType<typeof setTimeout>;
            },
            clear: (timer) => clearTimeout(timer),
        },
        {
            interval: () => 30000,
            listen: (next) => {
                wake = next;
                return () => undefined;
            },
        },
    );
    await vi.advanceTimersByTimeAsync(30000);
    assert.equal(polls >= 1, true);
    assert.equal(delays.includes(30000), true);
    wake?.();
    await vi.advanceTimersByTimeAsync(30000);
    assert.equal(polls >= 2, true);
    stop();
});
