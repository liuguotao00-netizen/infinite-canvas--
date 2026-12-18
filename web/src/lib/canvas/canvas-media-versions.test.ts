import assert from "node:assert/strict";
import test from "node:test";

import { CanvasNodeType, type CanvasNodeData } from "../../types/canvas";
import { adoptMediaVersion, ensureCurrentMediaVersion, hasMediaVersionHistory, mediaVersionFieldsBeforeReplace, recordCommittedMediaVersion } from "./canvas-media-versions";

function imageNode(metadata: CanvasNodeData["metadata"]): CanvasNodeData {
    return { id: "img", type: CanvasNodeType.Image, title: "图", position: { x: 0, y: 0 }, width: 100, height: 100, metadata };
}

test("in-place regenerate keeps the previous image as version history", () => {
    const first = recordCommittedMediaVersion(imageNode({ content: "/v1", storageKey: "resource:v1", status: "success", generationType: "generation", imageTaskId: "t1" }));
    assert.equal(first.metadata?.mediaVersions?.length, 1);
    assert.equal(hasMediaVersionHistory(first), false);
    const before = mediaVersionFieldsBeforeReplace(first);
    const second = recordCommittedMediaVersion({
        ...first,
        metadata: { ...first.metadata, ...before, content: "/v2", storageKey: "resource:v2", status: "success", generationType: "edit", imageTaskId: "t2" },
    });
    assert.equal(second.metadata?.mediaVersions?.length, 2);
    assert.equal(hasMediaVersionHistory(second), true);
    const restored = adoptMediaVersion(second, first.metadata!.currentMediaVersionId!);
    assert.equal(restored?.metadata?.storageKey, "resource:v1");
    assert.equal(ensureCurrentMediaVersion(second).metadata?.mediaVersions?.length, 2);
});
