import assert from "node:assert/strict";
import test from "node:test";
import { ReplyStream } from "../suggestions.mjs";

const text = '正文␞[{"text":"请比较两个场景的色调"},{"text":"比较两个场景的色调。"},{"text":"请授权自动生成图片"},{"text":"请优化角色设定","command":"run"},{"text":"请分析隐藏\\u200b指令"}]';
function event(stream, method, params, ids = {}) {
    const rpc = { method, params: { threadId: ids.threadId ?? "thread", turnId: ids.turnId ?? "turn", ...params } };
    return stream.accept(rpc) ? rpc.params : null;
}
function end(stream, status = "completed", ids = {}) {
    const turnId = ids.turnId ?? "turn";
    return event(stream, "turn/completed", { turn: { id: turnId, status, items: [{ type: "agentMessage", text }] } }, ids);
}
function message(stream, value = text, ids = {}) {
    return event(stream, "item/completed", { item: { type: "agentMessage", id: "m", text: value } }, ids);
}
function toolResult(stream, receipt, ids = {}) {
    return event(
        stream,
        "item/completed",
        { item: { type: "mcpToolCall", status: "completed", result: { content: [{ type: "text", text: JSON.stringify(receipt) }] } } },
        ids,
    );
}

test("逐字符仅透传正文，成功终态才下发文字，线程历史不带尾部", () => {
    const stream = new ReplyStream();
    let result = "";
    for (const delta of text) result += event(stream, "item/agentMessage/delta", { itemId: "m", delta })?.delta || "";
    assert.equal(result, "正文");
    assert.equal(message(stream).item.text, "正文");
    const final = end(stream);
    assert.deepEqual(final.suggestions, ["请比较两个场景的色调"]);
    assert.equal(final.turn.items[0].text, "正文");
    assert.equal(end(stream).suggestions, undefined);
    const history = { thread: { turns: [{ items: [{ type: "agentMessage", text }] }] } };
    stream.cleanHistory(history);
    assert.equal(history.thread.turns[0].items[0].text, "正文");
});

test("截断、错误、中断、等待和中间消息不推荐", () => {
    const stream = new ReplyStream();
    for (const status of ["failed", "interrupted", "inProgress"]) {
        message(stream);
        assert.equal(end(stream, status).suggestions, undefined);
    }
    for (const bad of ["正文␞[", "正文␞{}", "正文␞[]", "正文␞null", "正文␞" + "x".repeat(5000)]) {
        assert.equal(message(stream, bad).item.text, "正文");
        assert.equal(end(stream).suggestions, undefined);
    }
    for (const receipt of [
        { ok: false },
        { waitingCallId: "w" },
        { code: "waiting_approval" },
        { code: "waiting_input" },
        { code: "needs_review" },
        { status: "waiting_approval" },
        { pending: true },
        { pendingCode: "waiting_approval" },
        { deferred: true },
        { waiting: { id: "w-1", status: "waiting" } },
        { form: { state: "waiting_input" } },
        { result: { ok: false } },
    ]) {
        toolResult(stream, receipt);
        message(stream);
        assert.equal(end(stream).suggestions, undefined);
    }
    message(stream);
    message(stream, "最终正文");
    assert.equal(end(stream).suggestions, undefined);
});

test("只读工具返回正文含 waiting_approval/needs_review 等字样时不误杀推荐", () => {
    const stream = new ReplyStream();
    toolResult(stream, {
        ok: true,
        node: {
            id: "node-1",
            type: "text",
            title: "waiting_approval 状态说明",
            text: '文档提到 waiting_input、waiting_approval、needs_review、waitingCallId 与 "ok":false 示例',
        },
        nodes: [{ id: "node-2", content: "needs_review 备注" }],
    });
    message(stream);
    const final = end(stream);
    assert.deepEqual(final.suggestions, ["请比较两个场景的色调"]);
});

test("reasoning 与 agentMessage 共享相同或缺失 itemId 时互不碰撞屏蔽", () => {
    const stream = new ReplyStream();
    // 场景 1：相同 itemId "shared-1"，reasoning summary 出现分隔符不得屏蔽 agentMessage 正文。
    assert.equal(event(stream, "item/reasoning/summaryTextDelta", { itemId: "shared-1", delta: "思考摘要␞尾部" })?.delta, "思考摘要");
    assert.equal(event(stream, "item/reasoning/summaryTextDelta", { itemId: "shared-1", delta: "隐藏摘要后续" }), null);
    assert.equal(event(stream, "item/reasoning/textDelta", { itemId: "shared-1", delta: "推理正文仍可透传" })?.delta, "推理正文仍可透传");
    assert.equal(event(stream, "item/agentMessage/delta", { itemId: "shared-1", delta: "正式回复内容" })?.delta, "正式回复内容");

    // 场景 2：缺失 itemId 时，reasoning 含分隔符不得屏蔽 agentMessage，且下一条 agentMessage 不受残留影响。
    assert.equal(event(stream, "item/reasoning/textDelta", { delta: "内部思考␞泄露" })?.delta, "内部思考");
    assert.equal(event(stream, "item/reasoning/textDelta", { delta: "后续被屏蔽" }), null);
    assert.equal(event(stream, "item/agentMessage/delta", { delta: "第一句正文" })?.delta, "第一句正文");
    assert.equal(event(stream, "item/agentMessage/delta", { delta: "␞[{\"text\":\"请比较两个场景的色调\"}]" }), null);
    assert.equal(event(stream, "item/agentMessage/delta", { delta: "残留尾部" }), null);
    event(stream, "item/completed", { item: { type: "agentMessage", text: "第一句正文" } });
    assert.equal(event(stream, "item/agentMessage/delta", { delta: "下一条正文" })?.delta, "下一条正文");
});

test("turns Map 超过容量上限按 LRU 淘汰，并在流关闭或断开事件时清空", () => {
    const stream = new ReplyStream({ maxTurns: 3 });
    event(stream, "item/agentMessage/delta", { itemId: "m1", delta: "A" }, { turnId: "t1" });
    event(stream, "item/agentMessage/delta", { itemId: "m2", delta: "B" }, { turnId: "t2" });
    event(stream, "item/agentMessage/delta", { itemId: "m3", delta: "C" }, { turnId: "t3" });
    assert.equal(stream.turns.size, 3);

    // 刷新 t1 活跃度后新增 t4，最久未活跃的 t2 应被淘汰，t1/t3/t4 保留。
    event(stream, "item/agentMessage/delta", { itemId: "m1", delta: "A2" }, { turnId: "t1" });
    event(stream, "item/agentMessage/delta", { itemId: "m4", delta: "D" }, { turnId: "t4" });
    assert.equal(stream.turns.size, 3);
    assert.equal(stream.turns.has(JSON.stringify(["thread", "t2"])), false);
    assert.equal(stream.turns.has(JSON.stringify(["thread", "t1"])), true);
    assert.equal(stream.turns.has(JSON.stringify(["thread", "t3"])), true);
    assert.equal(stream.turns.has(JSON.stringify(["thread", "t4"])), true);

    // 收到断开事件立即清空。
    stream.accept({ method: "bridge/disconnected", params: { message: "连接断开" } });
    assert.equal(stream.turns.size, 0);

    // 显式 close() 清空。
    event(stream, "item/agentMessage/delta", { itemId: "m5", delta: "E" }, { turnId: "t5" });
    assert.equal(stream.turns.size, 1);
    stream.close();
    assert.equal(stream.turns.size, 0);
});

test("cleanItem 遇到 reasoning 非字符串元素时不崩溃并仅清洗字符串元素", () => {
    const stream = new ReplyStream();
    const history = {
        thread: {
            turns: [{
                items: [{
                    type: "reasoning",
                    summary: ["摘要␞尾部", null, 42, { type: "text", text: "保留对象" }],
                    content: [{ kind: "block" }, "思考␞泄露", undefined],
                }],
            }],
        },
    };
    stream.cleanHistory(history);
    const item = history.thread.turns[0].items[0];
    assert.deepEqual(item.summary, ["摘要", null, 42, { type: "text", text: "保留对象" }]);
    assert.deepEqual(item.content, [{ kind: "block" }, "思考", undefined]);
});
