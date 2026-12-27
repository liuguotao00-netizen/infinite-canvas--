import assert from "node:assert/strict";
import { test } from "vitest";

import { decideAgentCanvasPatch } from "./canvas-agent-patch";

const operation = { type: "patch_node", id: "n1", patch: { title: "新" }, before: { title: "旧" } };

test("Agent 增量仅在 baseRevision 连续时应用，旧版本跳过，缺口/异项目/非法载荷回读", () => {
    const apply = decideAgentCanvasPatch({ canvasId: "c1", acknowledgedRevision: 4, event: { projectId: "c1", mutationId: "m1", baseRevision: 4, revision: 5, operations: [operation] } });
    assert.equal(apply.kind, "apply");
    if (apply.kind === "apply") {
        assert.equal(apply.revision, 5);
        assert.equal(apply.mutationId, "m1");
    }
    const skip = decideAgentCanvasPatch({ canvasId: "c1", acknowledgedRevision: 5, event: { projectId: "c1", baseRevision: 4, revision: 5, operations: [operation] } });
    assert.deepEqual(skip, { kind: "skip", revision: 5 });
    const gap = decideAgentCanvasPatch({ canvasId: "c1", acknowledgedRevision: 4, event: { projectId: "c1", baseRevision: 4, revision: 6, operations: [operation] } });
    assert.equal(gap.kind, "reload");
    const wrongBase = decideAgentCanvasPatch({ canvasId: "c1", acknowledgedRevision: 5, event: { projectId: "c1", baseRevision: 4, revision: 6, operations: [operation] } });
    assert.equal(wrongBase.kind, "reload");
    const wrongProject = decideAgentCanvasPatch({ canvasId: "c1", acknowledgedRevision: 4, event: { projectId: "c2", baseRevision: 4, revision: 5, operations: [operation] } });
    assert.equal(wrongProject.kind, "reload");
    const invalid = decideAgentCanvasPatch({ canvasId: "c1", acknowledgedRevision: 4, event: { projectId: "c1", baseRevision: 4, revision: 5, operations: [{ type: "unknown" }] } });
    assert.equal(invalid.kind, "reload");
    const onlyInvalidate = decideAgentCanvasPatch({ canvasId: "c1", acknowledgedRevision: 4, event: { projectId: "c1", baseRevision: 4, revision: 5 } });
    assert.equal(onlyInvalidate.kind, "reload");
});
