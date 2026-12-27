import assert from "node:assert/strict";
import { test } from "vitest";

import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "../../../../shared/types/canvas";
import { composePromptWithSkillMentions, copyIncomingResourceConnections, generationResultReferenceConnections } from "./canvas-resource-references";

function image(id: string): CanvasNodeData {
    return { id, type: CanvasNodeType.Image, title: id, position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { content: `/${id}`, storageKey: `resource:${id}` } };
}

test("new result copies incoming references without appending the source", () => {
    const nodes = [image("logo"), image("person"), image("source")];
    const connections: CanvasConnection[] = [
        { id: "1", fromNodeId: "logo", toNodeId: "source" },
        { id: "2", fromNodeId: "person", toNodeId: "source" },
    ];
    const next = generationResultReferenceConnections("source", "result", nodes, connections, () => "new");
    assert.deepEqual(next.map((connection) => connection.fromNodeId), ["logo", "person"]);
    assert.deepEqual(next.map((connection) => connection.referenceOrder), [0, 1]);
    assert.equal(next.every((connection) => connection.toNodeId === "result"), true);
});

test("includeSource appends the source after upstream references", () => {
    const nodes = [image("logo"), image("person"), image("source")];
    const connections: CanvasConnection[] = [
        { id: "1", fromNodeId: "logo", toNodeId: "source" },
        { id: "2", fromNodeId: "person", toNodeId: "source" },
    ];
    const next = generationResultReferenceConnections("source", "result", nodes, connections, () => "new", { includeSource: true });
    assert.deepEqual(next.map((connection) => connection.fromNodeId), ["logo", "person", "source"]);
    assert.deepEqual(next.map((connection) => connection.referenceOrder), [0, 1, 2]);
});

test("copyIncomingResourceConnections clones incoming edges onto the new node", () => {
    const connections: CanvasConnection[] = [
        { id: "1", fromNodeId: "logo", toNodeId: "source", referenceOrder: 0 },
        { id: "2", fromNodeId: "person", toNodeId: "source", referenceOrder: 1 },
        { id: "3", fromNodeId: "source", toNodeId: "other" },
    ];
    const next = copyIncomingResourceConnections("source", "result", connections, () => "copied");
    assert.deepEqual(next, [
        { id: "copied", fromNodeId: "logo", toNodeId: "result", referenceOrder: 0 },
        { id: "copied", fromNodeId: "person", toNodeId: "result", referenceOrder: 1 },
    ]);
});

test("composePromptWithSkillMentions 幂等，重试或重复调用不叠加重复 skill token", () => {
    const first = composePromptWithSkillMentions("帮我拆解分镜", [{ id: "skill-a" }, { id: "skill-b" }]);
    assert.equal(first, "@[skill:skill-a] @[skill:skill-b] 帮我拆解分镜");
    const second = composePromptWithSkillMentions(first, [{ id: "skill-a" }, { id: "skill-b" }]);
    assert.equal(second, first);
    const partial = composePromptWithSkillMentions("@[skill:skill-a] 帮我拆解分镜", [{ id: "skill-a" }, { id: "skill-c" }, { id: "skill-c" }]);
    assert.equal(partial, "@[skill:skill-c] @[skill:skill-a] 帮我拆解分镜");
    assert.equal(composePromptWithSkillMentions("@[skill:skill-a]", [{ id: "skill-a" }]), "@[skill:skill-a]");
});
