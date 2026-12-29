import { expect, test } from "vitest";
import { resolveGenerationInputs, type EffectiveInputCandidate } from "./effective-inputs";
import {
    analyzeDependencyImpact,
    createGenerationInputSnapshot,
    diffGenerationInputSnapshots,
    type DependencyNodeState,
} from "./input-dependencies";

function input(nodeId: string, resourceId: string): EffectiveInputCandidate {
    return { nodeId, kind: "image", resourceId, url: `/api/resources/${resourceId}/file` };
}

function currentFor(upstreams: EffectiveInputCandidate[]) {
    return resolveGenerationInputs({ prompt: "", candidates: upstreams });
}

function generated(nodeId: string, consumedFrom: EffectiveInputCandidate[], currentFrom: EffectiveInputCandidate[] = consumedFrom): DependencyNodeState {
    return {
        nodeId,
        hasResult: true,
        consumed: createGenerationInputSnapshot(currentFor(consumedFrom)),
        current: currentFor(currentFrom),
    };
}

test("快照比较给出新增、移除与来源变化；临时地址与标签不触发变化", () => {
    const consumed = createGenerationInputSnapshot(currentFor([input("a", "resource:a1")]));
    const replaced = currentFor([{ ...input("a", "resource:a1"), url: "https://cdn.example/a1-signed.png", label: "改名" }]);
    expect(diffGenerationInputSnapshots(consumed, replaced)).toEqual([]);
    const changed = currentFor([input("a", "resource:a2")]);
    expect(diffGenerationInputSnapshots(consumed, changed)).toEqual([{ kind: "changed", slot: "reference:0", role: "reference", order: 0, message: "参考（image #1）的来源或版本已变化" }]);
    const removed = currentFor([]);
    expect(diffGenerationInputSnapshots(consumed, removed).map((change) => change.kind)).toEqual(["removed"]);
    const added = diffGenerationInputSnapshots(createGenerationInputSnapshot(currentFor([])), currentFor([input("a", "resource:a1")]));
    expect(added.map((change) => change.kind)).toEqual(["added"]);
});

test("链式 A→B→C：B 直接失效，C 仅可能受影响；布局和候选变化不影响结果", () => {
    const a1 = input("a", "resource:a1");
    const a2 = input("a", "resource:a2");
    const b = input("b", "resource:b1");
    const states: DependencyNodeState[] = [
        { nodeId: "a", hasResult: true, consumed: createGenerationInputSnapshot(currentFor([input("src", "resource:src1")])), current: currentFor([input("src", "resource:src1")]) },
        generated("b", [a1], [a2]),
        generated("c", [b]),
    ];
    const result = analyzeDependencyImpact(states);
    const status = Object.fromEntries(result.impacts.map((impact) => [impact.nodeId, impact.status]));
    expect(status).toEqual({ a: "current", b: "input-changed", c: "potentially-affected" });
    expect(result.impacts.find((impact) => impact.nodeId === "b")?.changes.map((change) => change.kind)).toEqual(["changed"]);
    expect(result.impacts.find((impact) => impact.nodeId === "c")?.paths).toEqual([["b", "c"]]);
    expect(result.changedNodeIds).toEqual(["b"]);
    expect(result.affectedNodeIds).toEqual(["c"]);
});

test("菱形依赖只计算一次影响，全部链路都指向同一路径集合", () => {
    const a1 = input("a", "resource:a1");
    const a2 = input("a", "resource:a2");
    const states: DependencyNodeState[] = [
        { nodeId: "a", hasResult: true, consumed: createGenerationInputSnapshot(currentFor([])), current: currentFor([]) },
        generated("b", [a1], [a2]),
        generated("c", [a1], [a2]),
        generated("d", [input("b", "resource:b1"), input("c", "resource:c1")]),
    ];
    const result = analyzeDependencyImpact(states);
    expect(result.impacts.map((impact) => impact.nodeId)).toEqual(["a", "b", "c", "d"]);
    const d = result.impacts.find((impact) => impact.nodeId === "d")!;
    expect(d.status).toBe("potentially-affected");
    expect(d.paths.sort()).toEqual([
        ["b", "d"],
        ["c", "d"],
    ]);
    expect(result.affectedNodeIds.filter((id) => id === "d")).toHaveLength(1);
});

test("固定版本引用阻断上游变化传播，未生成结果的节点不提示过期", () => {
    const a1 = input("a", "resource:a1");
    const a2 = input("a", "resource:a2");
    const u1 = input("u", "resource:u1");
    const u2 = input("u", "resource:u2");
    const pinned = resolveGenerationInputs({ prompt: "", candidates: [a1], spec: bindingSpec("a", "resource:a1", "snapshot") });
    const states: DependencyNodeState[] = [
        generated("a", [u1], [u2]),
        { nodeId: "b", hasResult: true, consumed: createGenerationInputSnapshot(pinned), current: pinned },
        generated("c", [a1], [a2]),
        { nodeId: "d", hasResult: false, current: currentFor([a2]) },
    ];
    const result = analyzeDependencyImpact(states);
    const statuses = Object.fromEntries(result.impacts.map((impact) => [impact.nodeId, impact.status]));
    expect(statuses).toEqual({ a: "input-changed", b: "current", c: "input-changed", d: "current" });
    expect(result.impacts.find((impact) => impact.nodeId === "c")?.paths).not.toContainEqual(["a", "b", "c", "d"]);
});

function bindingSpec(nodeId: string, resourceId: string, resolution: "latest" | "snapshot") {
    return {
        version: 1,
        mode: "image" as const,
        prompt: "",
        options: {},
        textInputMode: "prompt-only" as const,
        referenceBindings: [{ id: "r", nodeId, resourceId, mediaType: "image" as const, role: "reference" as const, order: 0, resolution }],
    };
}

test("环路标记为 cyclic，不会无限传播；缺少消费快照标记 blocked 且不伪造失效", () => {
    const a = input("a", "resource:a1");
    const b = input("b", "resource:b1");
    const cyclic = analyzeDependencyImpact([
        { nodeId: "a", hasResult: true, consumed: createGenerationInputSnapshot(currentFor([b])), current: currentFor([b]) },
        { nodeId: "b", hasResult: true, consumed: createGenerationInputSnapshot(currentFor([a])), current: currentFor([a]) },
    ]);
    expect(cyclic.cyclicNodeIds).toEqual(["a", "b"]);
    expect(cyclic.impacts.every((impact) => impact.status === "cyclic")).toBe(true);

    const blocked = analyzeDependencyImpact([{ nodeId: "x", hasResult: true, current: currentFor([a]) }]);
    expect(blocked.impacts[0]).toMatchObject({ status: "blocked" });
    expect(blocked.changedNodeIds).toEqual([]);
});

test("对象键经后端或数据库重排顺序后不误报生成参数已变化，真实参数修改仍准确检出", () => {
    const refs = currentFor([input("a", "resource:a1")]);
    // 模拟历史旧快照中未排序的对象键（如前端重试写入）与重读后的字典序对象键对比
    const legacyConsumed = {
        entries: createGenerationInputSnapshot(refs).entries,
        prompt: "主图",
        model: "qwen-image-3.0@ch-1",
        parameters: JSON.stringify([
            "1024x1024",
            "auto",
            "{\"b\":\"2\",\"a\":\"1\"}",
            { size: "1024x1024", imageParameters: "{\"b\":\"2\",\"a\":\"1\"}", quality: "auto", count: 1 },
        ]),
    };
    const reorderedCurrent = {
        prompt: "主图",
        model: "qwen-image-3.0@ch-1",
        parameters: JSON.stringify([
            "1024x1024",
            "auto",
            "{\"a\":\"1\",\"b\":\"2\"}",
            { count: 1, imageParameters: "{\"a\":\"1\",\"b\":\"2\"}", quality: "auto", size: "1024x1024" },
        ]),
    };
    expect(diffGenerationInputSnapshots(legacyConsumed, refs, reorderedCurrent)).toEqual([]);

    const actuallyChanged = {
        ...reorderedCurrent,
        parameters: JSON.stringify([
            "2048x2048",
            "auto",
            "{\"a\":\"1\",\"b\":\"2\"}",
            { count: 1, imageParameters: "{\"a\":\"1\",\"b\":\"2\"}", quality: "auto", size: "2048x2048" },
        ]),
    };
    expect(diffGenerationInputSnapshots(legacyConsumed, refs, actuallyChanged)).toEqual([
        { kind: "changed", slot: "config", message: "生成参数已变化" },
    ]);
});
