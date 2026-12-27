import { expect, test } from "vitest";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import {
    effectiveInputCandidateFromNode,
    effectiveInputFingerprint,
    resolveGenerationInputs,
    type EffectiveInputCandidate,
} from "./effective-inputs";

function node(id: string, type: CanvasNodeType, metadata: CanvasNodeData["metadata"]): CanvasNodeData {
    return { id, title: id, type, position: { x: 0, y: 0 }, width: 100, height: 100, metadata };
}

function candidate(value: Partial<EffectiveInputCandidate> & Pick<EffectiveInputCandidate, "kind">): EffectiveInputCandidate {
    const nodeId = value.nodeId ?? `node-${value.kind}`;
    return {
        nodeId,
        ...(value.kind === "text" ? {} : { resourceId: value.kind === "image" ? `resource:${nodeId}` : undefined, url: `/api/resources/${nodeId}/file` }),
        ...value,
    };
}

test("节点候选使用稳定资源身份，临时预览地址不构成身份", () => {
    const imageNode = node("a", CanvasNodeType.Image, { content: "/api/resources/abc/file", storageKey: "resource:abc", naturalWidth: 800, naturalHeight: 600 });
    expect(effectiveInputCandidateFromNode(imageNode)).toMatchObject({
        nodeId: "a",
        kind: "image",
        resourceId: "resource:abc",
        storageKey: "resource:abc",
        naturalWidth: 800,
        naturalHeight: 600,
    });
    const ephemeral = node("b", CanvasNodeType.Image, { content: "https://cdn.example/signed.png?token=1" });
    expect(effectiveInputCandidateFromNode(ephemeral)).toMatchObject({ nodeId: "b", kind: "image" });
    expect(effectiveInputCandidateFromNode(node("c", CanvasNodeType.Image, {}))).toBeUndefined();
    expect(effectiveInputCandidateFromNode(node("t", CanvasNodeType.Text, { content: "  说明文字  " }))).toMatchObject({ nodeId: "t", kind: "text", text: "说明文字" });
});

test("同一资源的连线与 @ 引用只算一次，标签与临时地址不影响结果", () => {
    const candidates = [
        candidate({ nodeId: "a", kind: "image", resourceId: "resource:abc", url: "https://cdn.example/a.png", label: "图片1" }),
        candidate({ nodeId: "a", kind: "image", resourceId: "resource:abc", url: "https://cdn.example/a-preview.png", label: "图片1" }),
        candidate({ nodeId: "b", kind: "image", resourceId: "resource:def", url: "https://cdn.example/b.png", label: "图片2" }),
        candidate({ nodeId: "t", kind: "text", text: "原始要求", label: "文本1" }),
    ];
    const resolved = resolveGenerationInputs({ prompt: "一只猫", candidates });
    expect(resolved.references.map((item) => item.nodeId || item.resourceId)).toEqual(["a", "b", "t"]);
    expect(resolved.counts).toEqual({ image: 2, video: 0, audio: 0, text: 1 });
    expect(resolved.issues).toEqual([]);
    const sameFingerprint = resolveGenerationInputs({
        prompt: "一只猫",
        candidates: [{ ...candidates[0], url: "https://cdn.example/a-new-signed.png" }, candidates[1], candidates[2], candidates[3]],
    });
    expect(effectiveInputFingerprint(sameFingerprint)).toBe(effectiveInputFingerprint(resolved));
});

test("首尾帧不与普通参考合并，同一图片可同时承担首帧与尾帧", () => {
    const same = candidate({ nodeId: "a", kind: "image", resourceId: "resource:abc" });
    const resolved = resolveGenerationInputs({
        prompt: "",
        candidates: [{ ...same, role: "first-frame" }, { ...same, role: "last-frame" }],
        firstFrameNodeId: "a",
        lastFrameNodeId: "a",
    });
    expect(resolved.firstFrame?.role).toBe("first-frame");
    expect(resolved.lastFrame?.role).toBe("last-frame");
    expect(resolved.references.filter((item) => item.role === "reference")).toHaveLength(0);
    expect(resolved.counts.image).toBe(2);
    expect(resolved.issues).toEqual([]);
});

test("存在显式 @ 引用时只消费被引用资源，未匹配令牌和缺失原件给出原因", () => {
    const candidates = [
        candidate({ nodeId: "a", kind: "image", resourceId: "resource:abc", label: "图片1" }),
        candidate({ nodeId: "b", kind: "image", resourceId: "resource:def", label: "图片2" }),
        candidate({ nodeId: "c", kind: "image", resourceId: "resource:ghi", label: "图片3", url: undefined, storageKey: undefined }),
    ];
    const resolved = resolveGenerationInputs({ prompt: "@图片2 请改为夜景", candidates });
    expect(resolved.references.map((item) => item.nodeId)).toEqual(["b"]);
    expect(resolved.references[0].origin).toBe("mention");
    expect(resolved.counts.image).toBe(1);

    const missing = resolveGenerationInputs({ prompt: "@图片3", candidates });
    expect(missing.references).toEqual([]);
    expect(missing.issues.map((issue) => issue.code)).toEqual(["missing-media"]);

    const unknown = resolveGenerationInputs({ prompt: "参考 @图片9 和 @[node:ghost]", candidates });
    expect(unknown.issues.map((issue) => issue.code)).toEqual(["unresolved-mention", "unresolved-mention"]);
});

test("已确认生成合同的绑定优先，缺源、角色冲突与重复顺序不静默回退", () => {
    const candidates = [
        candidate({ nodeId: "a", kind: "image", resourceId: "resource:abc" }),
        candidate({ nodeId: "t", kind: "text", text: "描述" }),
    ];
    const resolved = resolveGenerationInputs({
        prompt: "@图片1",
        candidates,
        spec: {
            version: 1,
            mode: "image",
            prompt: "按文本",
            options: {},
            textInputMode: "append-sources",
            referenceBindings: [
                { id: "b1", nodeId: "t", mediaType: "text", role: "source-text", order: 1, resolution: "snapshot" },
                { id: "b2", resourceId: "abc", mediaType: "image", role: "reference", order: 0, resolution: "latest" },
                { id: "b3", nodeId: "ghost", mediaType: "image", role: "reference", order: 2, resolution: "latest" },
                { id: "b4", nodeId: "a", mediaType: "image", role: "mask", order: 2, resolution: "latest" },
                { id: "b5", nodeId: "a", mediaType: "image", role: "source-text", order: 3, resolution: "latest" },
            ],
        },
    });
    expect(resolved.references.map((item) => [item.bindingId, item.role])).toEqual([
        ["b2", "reference"],
        ["b1", "source-text"],
    ]);
    expect(resolved.references[1].resolution).toBe("snapshot");
    expect(resolved.issues.map((issue) => issue.code)).toEqual(["missing-binding-source", "duplicate-binding-order", "invalid-role"]);
});

test("视频输入模式按生效模式过滤媒体，角色顺序进入有效输入", () => {
    const image = candidate({ nodeId: "a", kind: "image", resourceId: "resource:abc" });
    const video = candidate({ nodeId: "v", kind: "video", resourceId: "resource:vid" });
    const text = candidate({ nodeId: "t", kind: "text", text: "镜头推进" });
    const frames = resolveGenerationInputs({ prompt: "", candidates: [image, video, text], firstFrameNodeId: "a", videoReferenceMode: "frames" });
    expect(frames.references.map((item) => item.role)).toEqual(["first-frame", "source-text"]);
    expect(frames.issues.map((issue) => issue.code)).toEqual(["input-not-allowed"]);
    const textMode = resolveGenerationInputs({ prompt: "", candidates: [image, video, text], videoReferenceMode: "text" });
    expect(textMode.references.map((item) => item.kind)).toEqual(["text"]);

    const order = resolveGenerationInputs({
        prompt: "",
        candidates: [candidate({ nodeId: "a", kind: "image", resourceId: "resource:abc", order: 2 }), candidate({ nodeId: "b", kind: "image", resourceId: "resource:def", order: 1 })],
    });
    expect(order.references.map((item) => item.nodeId)).toEqual(["b", "a"]);
});
