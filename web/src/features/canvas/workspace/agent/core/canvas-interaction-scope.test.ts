import { describe, expect, it } from "vitest";

import { ScopedActionRunner } from "./canvas-interaction-scope";

describe("ScopedActionRunner", () => {
    it("同一 actionKey 并发调用时防重入锁阻止重复提交", async () => {
        const runner = new ScopedActionRunner("acc:p1:c1");
        let release!: () => void;
        let runs = 0;

        const first = runner.run("submit", async () => {
            runs += 1;
            await new Promise<void>((resolve) => { release = resolve; });
            return "ok";
        });
        const second = await runner.run("submit", async () => {
            runs += 1;
            return "duplicate";
        });

        expect(second).toBeUndefined();
        expect(runs).toBe(1);

        release();
        expect(await first).toBe("ok");
        expect(runner.isInFlight("submit")).toBe(false);
    });

    it("切换画布或会话作用域时自动中止旧请求并令 isCurrent 返回 false", async () => {
        const runner = new ScopedActionRunner("acc:p1:c1");
        let capturedIsCurrent!: () => boolean;
        let capturedSignal!: AbortSignal;
        let release!: () => void;

        const pending = runner.run("answer", async ({ isCurrent, signal }) => {
            capturedIsCurrent = isCurrent;
            capturedSignal = signal;
            await new Promise<void>((resolve) => { release = resolve; });
            return isCurrent();
        });

        expect(capturedIsCurrent()).toBe(true);
        expect(capturedSignal.aborted).toBe(false);

        runner.setScope("acc:p2:c2");
        expect(capturedSignal.aborted).toBe(true);
        expect(capturedIsCurrent()).toBe(false);

        release();
        expect(await pending).toBe(false);
    });

    it("dispose 是永久不可逆终态，销毁后拒绝任何后续执行", async () => {
        const runner = new ScopedActionRunner("acc:p1:c1");
        expect(runner.isDisposed()).toBe(false);
        runner.dispose();
        expect(runner.isDisposed()).toBe(true);
        expect(await runner.run("approval", async () => "blocked")).toBeUndefined();
    });
});
