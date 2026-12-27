import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { expect, test } from "vitest";
import { nodeReferencedIds, nodeReferencesNode, type NodeReferencePurpose } from "./canvas-node-references";

type NodeReferenceCase = {
    name: string;
    node: { id: string; metadata?: Record<string, unknown> };
    expected: Record<NodeReferencePurpose, string[]>;
    contains?: { target: string; all: boolean; delete: boolean; dependency: boolean };
};

const cases = (
    JSON.parse(readFileSync(resolve(process.cwd(), "../internal/modules/canvas/contract/testdata/node_reference_cases.json"), "utf8")) as {
        cases: NodeReferenceCase[];
    }
).cases;

test("同一组节点引用契约样例在 Go 与前端提取出相同引用集合", () => {
    expect(cases.length).toBeGreaterThan(0);
    const purposes: NodeReferencePurpose[] = ["all", "delete", "dependency"];
    for (const item of cases) {
        for (const purpose of purposes) {
            expect(nodeReferencedIds(item.node, purpose), `${item.name}(${purpose})`).toEqual(item.expected[purpose]);
        }
        if (!item.contains) continue;
        expect(nodeReferencesNode(item.node, item.contains.target, "all"), `${item.name}(contains all)`).toBe(item.contains.all);
        expect(nodeReferencesNode(item.node, item.contains.target, "delete"), `${item.name}(contains delete)`).toBe(item.contains.delete);
        expect(nodeReferencesNode(item.node, item.contains.target, "dependency"), `${item.name}(contains dependency)`).toBe(item.contains.dependency);
    }
});

test("空目标不构成引用；自引用由调用方按节点身份排除", () => {
    const node = { id: "consumer", metadata: { firstFrameNodeId: "consumer" } };
    expect(nodeReferencedIds(node, "all")).toEqual(["consumer"]);
    expect(nodeReferencesNode(node, "", "delete")).toBe(false);
});
