import { expect, test, vi } from "vitest";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { createImageTextEditService, type ImageTextEditPorts } from "./image-text-edit";

function imageNode(metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return {
        id: "source",
        type: CanvasNodeType.Image,
        title: "源图",
        position: { x: 0, y: 0 },
        width: 300,
        height: 200,
        metadata: { content: "https://cdn.example/a.png", storageKey: "resource:a", ...metadata },
    };
}

function fixture(overrides: Partial<ImageTextEditPorts> = {}) {
    let latest: CanvasNodeData | undefined = imageNode();
    const child: CanvasNodeData = {
        id: "child-1",
        type: CanvasNodeType.Image,
        title: "文字编辑结果",
        position: { x: 400, y: 0 },
        width: 300,
        height: 200,
        metadata: { status: "loading", clientTaskId: "task-1", taskId: "task-1", prompt: "编辑提示词" },
    };
    const ports: ImageTextEditPorts = {
        capability: vi.fn(() => ({ available: true })),
        detectText: vi.fn(async () => JSON.stringify([{ original: "旧标题", location: "顶部", text: "旧标题" }])),
        readCurrentNode: vi.fn(() => latest),
        newTaskId: vi.fn(() => "task-1"),
        createResultNode: vi.fn(() => ({ ...child, metadata: { ...child.metadata } })),
        commitDerived: vi.fn(() => true),
        submitEdit: vi.fn(async () => ({ status: "loading" as const })),
        fail: vi.fn(),
        cancelled: vi.fn(),
        ...overrides,
    };
    const service = createImageTextEditService(ports);
    return { ports, service, child, setLatest: (node: CanvasNodeData | undefined) => { latest = node; } };
}

test("识图结果解析为可编辑行，失败/取消/能力不足不伪造文本", async () => {
    const ctx = fixture();
    const controller = new AbortController();
    await expect(ctx.service.detect("source", controller.signal)).resolves.toEqual([{ original: "旧标题", location: "顶部", text: "旧标题" }]);
    expect(ctx.ports.detectText).toHaveBeenCalledWith(expect.objectContaining({ id: "source" }), controller.signal);

    const badJson = fixture({ detectText: vi.fn(async () => "不是 JSON") });
    await expect(badJson.service.detect("source", new AbortController().signal)).rejects.toThrow("解析失败");

    const noCapability = fixture({ capability: vi.fn(() => ({ available: false, reason: "所选文字模型未配置识图能力" })) });
    await expect(noCapability.service.detect("source", new AbortController().signal)).rejects.toThrow("未配置识图");

    const locked = fixture();
    locked.setLatest(imageNode({ locked: true }));
    await expect(locked.service.detect("source", new AbortController().signal)).rejects.toThrow("锁定");
    expect(locked.ports.detectText).not.toHaveBeenCalled();

    const aborted = new AbortController();
    aborted.abort(new DOMException("取消", "AbortError"));
    await expect(fixture().service.detect("source", aborted.signal)).rejects.toHaveProperty("name", "AbortError");
});

test("文字编辑提交派生节点、调用图片 edit 任务并返回真实状态", async () => {
    const ctx = fixture();
    const created: string[] = [];
    const result = await ctx.service.run(
        imageNode(),
        { lines: [{ original: "旧标题", text: "新标题", location: "顶部" }, { original: "说明", text: "说明", location: "底部" }] },
        { signal: new AbortController().signal, onNodeCreated: (id) => created.push(id) },
    );
    expect(result).toEqual({ nodeId: "child-1", clientTaskId: "task-1", status: "loading" });
    expect(created).toEqual(["child-1"]);
    expect(ctx.ports.commitDerived).toHaveBeenCalledOnce();
    expect(ctx.ports.commitDerived).toHaveBeenCalledWith(expect.objectContaining({ id: "source" }), [expect.objectContaining({ id: "child-1" })]);
    expect(ctx.ports.submitEdit).toHaveBeenCalledWith(
        expect.objectContaining({
            node: expect.objectContaining({ id: "child-1" }),
            source: expect.objectContaining({ id: "source" }),
            prompt: expect.stringContaining("将“旧标题”改为“新标题”"),
            clientTaskId: "task-1",
        }),
    );
    expect(ctx.ports.fail).not.toHaveBeenCalled();
    expect(ctx.ports.cancelled).not.toHaveBeenCalled();
});

test("未修改、能力不足、锁定/空媒体/换源或提交失败均不写入成功结果", async () => {
    const unchanged = fixture();
    await expect(unchanged.service.run(imageNode(), { lines: [{ original: "旧", text: "旧", location: "中" }] }, { signal: new AbortController().signal })).rejects.toThrow("至少修改一行");
    expect(unchanged.ports.commitDerived).not.toHaveBeenCalled();

    const noCapability = fixture({ capability: vi.fn(() => ({ available: false, reason: "未配置识图" })) });
    await expect(noCapability.service.run(imageNode(), { lines: [{ original: "旧", text: "新", location: "中" }] }, { signal: new AbortController().signal })).rejects.toThrow("未配置识图");

    const locked = fixture();
    locked.setLatest(imageNode({ locked: true }));
    await expect(locked.service.run(imageNode(), { lines: [{ original: "旧", text: "新", location: "中" }] }, { signal: new AbortController().signal })).rejects.toThrow("锁定");
    expect(locked.ports.createResultNode).not.toHaveBeenCalled();

    const empty = fixture();
    empty.setLatest(imageNode({ content: "", storageKey: "" }));
    await expect(empty.service.run(imageNode({ content: "", storageKey: "" }), { lines: [{ original: "旧", text: "新", location: "中" }] }, { signal: new AbortController().signal })).rejects.toThrow("没有可用原件");

    const changed = fixture();
    changed.setLatest(imageNode({ content: "https://cdn.example/other.png" }));
    await expect(changed.service.run(imageNode(), { lines: [{ original: "旧", text: "新", location: "中" }] }, { signal: new AbortController().signal })).rejects.toThrow("原图已变化");
    expect(changed.ports.commitDerived).not.toHaveBeenCalled();

    const failedCommit = fixture({ commitDerived: vi.fn(() => false) });
    await expect(failedCommit.service.run(imageNode(), { lines: [{ original: "旧", text: "新", location: "中" }] }, { signal: new AbortController().signal })).rejects.toThrow("无法写入");
    expect(failedCommit.ports.submitEdit).not.toHaveBeenCalled();
});

test("并发重复提交被拒绝，提交异常落回节点错误，取消不伪造成功", async () => {
    let release!: () => void;
    const pending = new Promise<{ status: "loading" }>((resolve) => {
        release = () => resolve({ status: "loading" });
    });
    const ctx = fixture({ submitEdit: vi.fn(() => pending) });
    const payload = { lines: [{ original: "旧", text: "新", location: "中" }] };
    const first = ctx.service.run(imageNode(), payload, { signal: new AbortController().signal });
    await vi.waitFor(() => expect(ctx.ports.submitEdit).toHaveBeenCalledTimes(1));
    await expect(ctx.service.run(imageNode(), payload, { signal: new AbortController().signal })).rejects.toThrow("正在生成文字编辑结果");
    release();
    await expect(first).resolves.toMatchObject({ status: "loading" });

    const failing = fixture({ submitEdit: vi.fn(async () => { throw new Error("积分不足"); }) });
    await expect(failing.service.run(imageNode(), payload, { signal: new AbortController().signal })).rejects.toThrow("积分不足");
    expect(failing.ports.fail).toHaveBeenCalledWith("child-1", "task-1", expect.objectContaining({ message: "积分不足" }));
    expect(failing.ports.cancelled).not.toHaveBeenCalled();

    const rejectedResult = fixture({ submitEdit: vi.fn(async () => ({ status: "error" as const, detail: "审核失败" })) });
    await expect(rejectedResult.service.run(imageNode(), payload, { signal: new AbortController().signal })).rejects.toThrow("审核失败");
    expect(rejectedResult.ports.fail).toHaveBeenCalledOnce();

    const controller = new AbortController();
    const cancelled = fixture({
        submitEdit: vi.fn(async () => {
            controller.abort(new DOMException("已取消", "AbortError"));
            throw controller.signal.reason;
        }),
    });
    await expect(cancelled.service.run(imageNode(), payload, { signal: controller.signal })).rejects.toHaveProperty("name", "AbortError");
    expect(cancelled.ports.cancelled).toHaveBeenCalledWith("child-1", "task-1");
    expect(cancelled.ports.fail).not.toHaveBeenCalled();

    const preAborted = new AbortController();
    preAborted.abort(new DOMException("取消", "AbortError"));
    const cancelledBefore = fixture();
    await expect(cancelledBefore.service.run(imageNode(), payload, { signal: preAborted.signal })).rejects.toHaveProperty("name", "AbortError");
    expect(cancelledBefore.ports.commitDerived).not.toHaveBeenCalled();
});
