import PQueue from "p-queue";

/**
 * 账号数据同步的会话级串行执行器：
 * 保证 initialize / hydrate / 保存按顺序执行，避免同账号并发交错写入；
 * 使用 p-queue（并发 1）替代手写 Promise 尾链；reset 后旧队列丢弃，新链路使用新队列。
 */
export function createSyncExclusiveRunner() {
    let queue = new PQueue({ concurrency: 1 });

    function run<T>(operation: () => Promise<T>): Promise<T> {
        return queue.add(operation) as Promise<T>;
    }

    function reset() {
        queue = new PQueue({ concurrency: 1 });
    }

    return { run, reset };
}
