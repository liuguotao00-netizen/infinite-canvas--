import "fake-indexeddb/auto";
import "@testing-library/jest-dom/vitest";
import { cleanup } from "@testing-library/react";
import { afterEach } from "vitest";

import { bindAccountSessionCoordinator } from "@/shared/stores/use-user-store";
import { resetClientRuntimeForTests } from "@/shared/runtime-bridge";

// p-queue v10 在 Node 测试环境会尝试用 node:events.setMaxListeners 绑定 jsdom EventTarget；
// 不同 EventTarget 实现不兼容会导致构造失败，这里在测试环境屏蔽该可选优化（浏览器无此分支）。
import nodeProcess from "node:process";

// jsdom 的 EventTarget 与 Node 内置 EventTarget 不是同一构造器，导致 p-queue 可选监听器优化抛错；
// 测试环境直接关闭 process.getBuiltinModule 分支（浏览器环境本就没有该 API）。
type ProcessWithBuiltin = { getBuiltinModule?: (id: string) => unknown };
function disableBuiltinModule(proc: ProcessWithBuiltin | undefined) {
    if (!proc) return;
    try {
        proc.getBuiltinModule = () => undefined;
    } catch {
        // 属性不可写时忽略，由具体测试环境处理。
    }
}
disableBuiltinModule(nodeProcess as ProcessWithBuiltin);
disableBuiltinModule((globalThis as { process?: ProcessWithBuiltin }).process);

class ResizeObserverStub {
    observe() {}
    unobserve() {}
    disconnect() {}
}
if (typeof globalThis.ResizeObserver === "undefined") {
    (globalThis as unknown as { ResizeObserver?: typeof ResizeObserverStub }).ResizeObserver = ResizeObserverStub;
}

bindAccountSessionCoordinator(() => undefined);

afterEach(() => {
    cleanup();
    bindAccountSessionCoordinator(() => undefined);
    resetClientRuntimeForTests();
});
