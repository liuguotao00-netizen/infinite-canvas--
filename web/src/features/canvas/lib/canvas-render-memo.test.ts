import { describe, expect, test } from "vitest";

import {
    reuseCanvasReferenceList,
    reuseStableMapValues,
    sameBatchMotion,
    sameMentionReferences,
    sameNodeGenerationInputs,
    sameNodesGeometryLayout,
    sameVideoFrameOptions,
    sameVideoResourceOptions,
} from "@/features/canvas/lib/canvas-render-memo";
import type { NodeGenerationInput } from "@/features/canvas/workspace/components/canvas-node-generation";
import type { CanvasVideoFrameOption, CanvasVideoResourceOption } from "@/features/canvas/workspace/components/canvas-video-settings-popover";
import type { CanvasResourceReference } from "@/features/canvas/workspace/utils/canvas-resource-references";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

function makeNode(id: string, overrides: Partial<CanvasNodeData> = {}): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Image,
        title: `节点 ${id}`,
        position: { x: 100, y: 200 },
        width: 420,
        height: 236,
        metadata: {
            status: "idle",
            content: `https://cdn.example/${id}.png`,
        },
        ...overrides,
    };
}

describe("reuseStableMapValues", () => {
    test("50 节点中仅 1 个节点变动时，其余 49 个节点的 Map 值引用完全恒等", () => {
        const prev = new Map<string, { x: number; y: number; index: number }>();
        for (let i = 0; i < 50; i += 1) {
            prev.set(`n-${i}`, { x: i * 10, y: i * 5, index: i });
        }

        const next = new Map<string, { x: number; y: number; index: number }>();
        for (let i = 0; i < 50; i += 1) {
            next.set(`n-${i}`, i === 23 ? { x: 999, y: 888, index: i } : { x: i * 10, y: i * 5, index: i });
        }

        const stabilized = reuseStableMapValues(next, prev, sameBatchMotion);
        expect(stabilized).not.toBe(prev);
        expect(stabilized.size).toBe(50);

        for (let i = 0; i < 50; i += 1) {
            const key = `n-${i}`;
            if (i === 23) {
                expect(stabilized.get(key)).toEqual({ x: 999, y: 888, index: 23 });
                expect(stabilized.get(key)).not.toBe(prev.get(key));
            } else {
                expect(stabilized.get(key)).toBe(prev.get(key));
            }
        }
    });

    test("全部节点值均结构等价时，连 Map 容器引用本身也完全恒等", () => {
        const prev = new Map<string, { x: number; y: number; index: number }>();
        const next = new Map<string, { x: number; y: number; index: number }>();
        for (let i = 0; i < 50; i += 1) {
            prev.set(`n-${i}`, { x: i, y: i * 2, index: i });
            next.set(`n-${i}`, { x: i, y: i * 2, index: i });
        }

        const stabilized = reuseStableMapValues(next, prev, sameBatchMotion);
        expect(stabilized).toBe(prev);
    });

    test("新增或删除键时返回新 Map 且未变键仍复用旧值引用，不污染 prev", () => {
        const prev = new Map<string, { x: number; y: number; index: number }>([
            ["n-1", { x: 1, y: 2, index: 0 }],
            ["n-2", { x: 3, y: 4, index: 1 }],
        ]);
        const prevN1 = prev.get("n-1");

        const afterRemove = reuseStableMapValues(
            new Map([["n-1", { x: 1, y: 2, index: 0 }]]),
            prev,
            sameBatchMotion,
        );
        expect(afterRemove).not.toBe(prev);
        expect(afterRemove.get("n-1")).toBe(prevN1);
        expect(prev.size).toBe(2);

        const afterAdd = reuseStableMapValues(
            new Map([
                ["n-1", { x: 1, y: 2, index: 0 }],
                ["n-2", { x: 3, y: 4, index: 1 }],
                ["n-3", { x: 5, y: 6, index: 2 }],
            ]),
            prev,
            sameBatchMotion,
        );
        expect(afterAdd).not.toBe(prev);
        expect(afterAdd.get("n-1")).toBe(prevN1);
        expect(afterAdd.get("n-2")).toBe(prev.get("n-2"));
        expect(afterAdd.get("n-3")).toEqual({ x: 5, y: 6, index: 2 });
    });

    test("空 Map 与空 Map 对比保持原引用恒等", () => {
        const prev = new Map<string, { x: number; y: number; index: number }>();
        expect(reuseStableMapValues(new Map(), prev, sameBatchMotion)).toBe(prev);
    });
});

describe("sameNodesGeometryLayout", () => {
    test("仅更新非几何字段（progress/status/title/content/prompt/durationMs）返回 true", () => {
        const prev = [makeNode("n1"), makeNode("n2", { type: CanvasNodeType.Video, metadata: { status: "loading", durationMs: 1000 } })];
        const next: CanvasNodeData[] = [
            {
                ...prev[0]!,
                title: "新标题",
                metadata: {
                    ...prev[0]!.metadata,
                    status: "loading",
                    content: "https://cdn.example/updated.png",
                    prompt: "修改后的提示词",
                    errorDetails: "重试中",
                    primaryImageId: "img-2",
                    ...({ progress: 68 } as Record<string, unknown>),
                },
            },
            {
                ...prev[1]!,
                title: "新视频标题",
                metadata: {
                    ...prev[1]!.metadata,
                    status: "success",
                    durationMs: 5200,
                    content: "https://cdn.example/video.mp4",
                    ...({ progress: 100 } as Record<string, unknown>),
                },
            },
        ];

        expect(sameNodesGeometryLayout(prev, prev)).toBe(true);
        expect(sameNodesGeometryLayout(prev, next)).toBe(true);
    });

    test("batchChildIds 等价（含 undefined 与空数组、相同元素新数组）返回 true", () => {
        const a = [makeNode("root", { metadata: { isBatchRoot: true, batchChildIds: undefined } })];
        const b = [makeNode("root", { metadata: { isBatchRoot: true, batchChildIds: [] } })];
        expect(sameNodesGeometryLayout(a, b)).toBe(true);

        const c = [makeNode("root", { metadata: { isBatchRoot: true, batchChildIds: ["c1", "c2"] } })];
        const d = [makeNode("root", { metadata: { isBatchRoot: true, batchChildIds: ["c1", "c2"] } })];
        expect(sameNodesGeometryLayout(c, d)).toBe(true);
    });

    test("修改任一几何或拓扑字段均返回 false", () => {
        const base = makeNode("n1", {
            metadata: {
                collapsed: false,
                groupId: "g1",
                batchRootId: "r1",
                isBatchRoot: false,
                imageBatchExpanded: false,
                batchChildIds: ["c1", "c2"],
            },
        });
        const prev = [base];

        expect(sameNodesGeometryLayout(prev, [])).toBe(false);
        expect(sameNodesGeometryLayout(prev, [{ ...base, id: "n2" }])).toBe(false);
        expect(sameNodesGeometryLayout(prev, [{ ...base, type: CanvasNodeType.Video }])).toBe(false);
        expect(sameNodesGeometryLayout(prev, [{ ...base, position: { ...base.position, x: 101 } }])).toBe(false);
        expect(sameNodesGeometryLayout(prev, [{ ...base, position: { ...base.position, y: 201 } }])).toBe(false);
        expect(sameNodesGeometryLayout(prev, [{ ...base, width: 500 }])).toBe(false);
        expect(sameNodesGeometryLayout(prev, [{ ...base, height: 300 }])).toBe(false);
        expect(sameNodesGeometryLayout(prev, [{ ...base, metadata: { ...base.metadata, collapsed: true } }])).toBe(false);
        expect(sameNodesGeometryLayout(prev, [{ ...base, metadata: { ...base.metadata, groupId: "g2" } }])).toBe(false);
        expect(sameNodesGeometryLayout(prev, [{ ...base, metadata: { ...base.metadata, batchRootId: "r2" } }])).toBe(false);
        expect(sameNodesGeometryLayout(prev, [{ ...base, metadata: { ...base.metadata, isBatchRoot: true } }])).toBe(false);
        expect(sameNodesGeometryLayout(prev, [{ ...base, metadata: { ...base.metadata, imageBatchExpanded: true } }])).toBe(false);
        expect(sameNodesGeometryLayout(prev, [{ ...base, metadata: { ...base.metadata, batchChildIds: ["c2", "c1"] } }])).toBe(false);
        expect(sameNodesGeometryLayout(prev, [{ ...base, metadata: { ...base.metadata, batchChildIds: ["c1"] } }])).toBe(false);
    });
});

describe("5 个结构比较器相等/不等分支全覆盖", () => {
    test("sameBatchMotion", () => {
        const base = { x: 10, y: 20, index: 1 };
        expect(sameBatchMotion(base, base)).toBe(true);
        expect(sameBatchMotion(undefined, undefined)).toBe(true);
        expect(sameBatchMotion(base, undefined)).toBe(false);
        expect(sameBatchMotion(undefined, base)).toBe(false);
        expect(sameBatchMotion(base, { x: 10, y: 20, index: 1 })).toBe(true);
        expect(sameBatchMotion(base, { ...base, x: 11 })).toBe(false);
        expect(sameBatchMotion(base, { ...base, y: 21 })).toBe(false);
        expect(sameBatchMotion(base, { ...base, index: 2 })).toBe(false);
    });

    test("sameMentionReferences", () => {
        const base: CanvasResourceReference = {
            id: "n1",
            nodeId: "n1",
            kind: "image",
            label: "图片1",
            title: "主图",
            previewUrl: "https://cdn.example/1.png",
            previewSource: "p1:t1:k1",
            storageKey: "k1",
            mimeType: "image/png",
            text: undefined,
            active: true,
        };
        const list = [base];
        expect(sameMentionReferences(list, list)).toBe(true);
        expect(sameMentionReferences(list, [{ ...base }])).toBe(true);
        expect(sameMentionReferences(list, [])).toBe(false);
        expect(sameMentionReferences(list, [{ ...base, id: "n2" }])).toBe(false);
        expect(sameMentionReferences(list, [{ ...base, nodeId: "n2" }])).toBe(false);
        expect(sameMentionReferences(list, [{ ...base, kind: "video" }])).toBe(false);
        expect(sameMentionReferences(list, [{ ...base, label: "图片2" }])).toBe(false);
        expect(sameMentionReferences(list, [{ ...base, title: "副图" }])).toBe(false);
        expect(sameMentionReferences(list, [{ ...base, previewUrl: "https://cdn.example/2.png" }])).toBe(false);
        expect(sameMentionReferences(list, [{ ...base, previewSource: "p1:t2:k1" }])).toBe(false);
        expect(sameMentionReferences(list, [{ ...base, storageKey: "k2" }])).toBe(false);
        expect(sameMentionReferences(list, [{ ...base, mimeType: "image/webp" }])).toBe(false);
        expect(sameMentionReferences(list, [{ ...base, mentionToken: "@区域1" }])).toBe(false);
        expect(sameMentionReferences(list, [{ ...base, text: "说明" }])).toBe(false);
        expect(sameMentionReferences(list, [{ ...base, active: false }])).toBe(false);
    });

    test("reuseCanvasReferenceList 支持空单例、整表复用、元素级结构共享与重排保引用", () => {
        const ref1: CanvasResourceReference = {
            id: "n1",
            nodeId: "n1",
            kind: "image",
            label: "图片1",
            title: "主图",
            previewUrl: "https://cdn.example/1.png",
            previewSource: "p1:t1:k1",
            storageKey: "k1",
            mimeType: "image/png",
            active: true,
        };
        const ref2: CanvasResourceReference = {
            id: "n2",
            nodeId: "n2",
            kind: "video",
            label: "视频1",
            title: "镜头A",
            previewUrl: "https://cdn.example/2.mp4",
            previewSource: "p2:t2:k2",
            storageKey: "k2",
            mimeType: "video/mp4",
            active: true,
        };

        // 空列表统一复用冻结单例
        const emptyA = reuseCanvasReferenceList(undefined, []);
        const emptyB = reuseCanvasReferenceList(undefined, []);
        expect(emptyA).toBe(emptyB);
        expect(emptyA).toHaveLength(0);
        expect(reuseCanvasReferenceList([ref1], [])).toBe(emptyA);

        // 内容全等时直接返回原数组与原元素引用
        const initial = reuseCanvasReferenceList(undefined, [ref1, ref2]);
        const same = reuseCanvasReferenceList(initial, [{ ...ref1 }, { ...ref2 }]);
        expect(same).toBe(initial);
        expect(same[0]).toBe(ref1);
        expect(same[1]).toBe(ref2);

        // 新增元素时未变元素保持原对象引用，且不污染 previous
        const ref3: CanvasResourceReference = { ...ref1, id: "n3", nodeId: "n3", label: "图片2", title: "副图" };
        const appended = reuseCanvasReferenceList(initial, [{ ...ref1 }, { ...ref2 }, ref3]);
        expect(appended).not.toBe(initial);
        expect(appended).toHaveLength(3);
        expect(appended[0]).toBe(ref1);
        expect(appended[1]).toBe(ref2);
        expect(appended[2]).toBe(ref3);
        expect(initial).toHaveLength(2);

        // 仅修改单项字段时，其余项保持原引用，修改项更新为新对象
        const modified = reuseCanvasReferenceList(appended, [{ ...ref1 }, { ...ref2, title: "镜头B" }, { ...ref3 }]);
        expect(modified).not.toBe(appended);
        expect(modified[0]).toBe(ref1);
        expect(modified[1]).not.toBe(ref2);
        expect(modified[1].title).toBe("镜头B");
        expect(modified[2]).toBe(ref3);

        // 顺序重排时通过 id 索引回退复用原元素引用
        const reordered = reuseCanvasReferenceList(initial, [{ ...ref2 }, { ...ref1 }]);
        expect(reordered).not.toBe(initial);
        expect(reordered[0]).toBe(ref2);
        expect(reordered[1]).toBe(ref1);
    });

    test("sameNodeGenerationInputs", () => {
        const imageInput: NodeGenerationInput = {
            nodeId: "img-1",
            type: "image",
            title: "图1",
            image: {
                id: "img-1",
                name: "image-img-1.png",
                type: "image/png",
                dataUrl: "https://cdn.example/1.png",
                url: "https://cdn.example/1.png",
                storageKey: "sk-1",
                role: "reference",
                source: "result",
                temporary: false,
                assetId: "asset-1",
                width: 1024,
                height: 768,
                bytes: 4096,
            },
        };
        const videoInput: NodeGenerationInput = {
            nodeId: "vid-1",
            type: "video",
            title: "视频1",
            video: {
                id: "vid-1",
                name: "video-vid-1.mp4",
                type: "video/mp4",
                url: "https://cdn.example/1.mp4",
                storageKey: "sk-v1",
                bytes: 99999,
                width: 1280,
                height: 720,
                durationMs: 5000,
            },
        };
        const audioInput: NodeGenerationInput = {
            nodeId: "aud-1",
            type: "audio",
            title: "音频1",
            audio: {
                id: "aud-1",
                name: "audio-aud-1.mp3",
                type: "audio/mpeg",
                url: "https://cdn.example/1.mp3",
                storageKey: "sk-a1",
                bytes: 2048,
                durationMs: 3000,
            },
        };
        const textInput: NodeGenerationInput = {
            nodeId: "txt-1",
            type: "text",
            title: "脚本文本",
            text: "第一幕",
        };
        const list = [imageInput, videoInput, audioInput, textInput];
        const cloned = [
            { ...imageInput, image: { ...imageInput.image! } },
            { ...videoInput, video: { ...videoInput.video! } },
            { ...audioInput, audio: { ...audioInput.audio! } },
            { ...textInput },
        ];

        expect(sameNodeGenerationInputs(list, list)).toBe(true);
        expect(sameNodeGenerationInputs(list, cloned)).toBe(true);
        expect(sameNodeGenerationInputs(list, list.slice(0, 3))).toBe(false);
        expect(sameNodeGenerationInputs([textInput], [{ ...textInput, nodeId: "txt-2" }])).toBe(false);
        expect(sameNodeGenerationInputs([textInput], [{ ...textInput, type: "image" }])).toBe(false);
        expect(sameNodeGenerationInputs([textInput], [{ ...textInput, title: "新标题" }])).toBe(false);
        expect(sameNodeGenerationInputs([textInput], [{ ...textInput, text: "第二幕" }])).toBe(false);
        expect(sameNodeGenerationInputs([imageInput], [{ ...imageInput, image: undefined }])).toBe(false);
        expect(sameNodeGenerationInputs([imageInput], [{ ...imageInput, image: { ...imageInput.image!, dataUrl: "https://cdn.example/2.png" } }])).toBe(false);
        expect(sameNodeGenerationInputs([imageInput], [{ ...imageInput, image: { ...imageInput.image!, role: "mask" } }])).toBe(false);
        expect(sameNodeGenerationInputs([videoInput], [{ ...videoInput, video: undefined }])).toBe(false);
        expect(sameNodeGenerationInputs([videoInput], [{ ...videoInput, video: { ...videoInput.video!, durationMs: 8000 } }])).toBe(false);
        expect(sameNodeGenerationInputs([audioInput], [{ ...audioInput, audio: undefined }])).toBe(false);
        expect(sameNodeGenerationInputs([audioInput], [{ ...audioInput, audio: { ...audioInput.audio!, storageKey: "sk-a2" } }])).toBe(false);
    });

    test("sameVideoFrameOptions", () => {
        const base: CanvasVideoFrameOption = {
            nodeId: "img-1",
            label: "首帧图片",
            previewUrl: "https://cdn.example/f1.png",
            storageKey: "sk-f1",
        };
        const list = [base];
        expect(sameVideoFrameOptions(list, list)).toBe(true);
        expect(sameVideoFrameOptions(list, [{ ...base }])).toBe(true);
        expect(sameVideoFrameOptions(list, [])).toBe(false);
        expect(sameVideoFrameOptions(list, [{ ...base, nodeId: "img-2" }])).toBe(false);
        expect(sameVideoFrameOptions(list, [{ ...base, label: "尾帧图片" }])).toBe(false);
        expect(sameVideoFrameOptions(list, [{ ...base, previewUrl: "https://cdn.example/f2.png" }])).toBe(false);
        expect(sameVideoFrameOptions(list, [{ ...base, storageKey: "sk-f2" }])).toBe(false);
    });

    test("sameVideoResourceOptions", () => {
        const base: CanvasVideoResourceOption = {
            nodeId: "res-1",
            kind: "image",
            label: "参考图",
            previewUrl: "https://cdn.example/r1.png",
            storageKey: "sk-r1",
            text: undefined,
        };
        const list = [base];
        expect(sameVideoResourceOptions(list, list)).toBe(true);
        expect(sameVideoResourceOptions(list, [{ ...base }])).toBe(true);
        expect(sameVideoResourceOptions(list, [])).toBe(false);
        expect(sameVideoResourceOptions(list, [{ ...base, nodeId: "res-2" }])).toBe(false);
        expect(sameVideoResourceOptions(list, [{ ...base, kind: "video" }])).toBe(false);
        expect(sameVideoResourceOptions(list, [{ ...base, label: "参考视频" }])).toBe(false);
        expect(sameVideoResourceOptions(list, [{ ...base, previewUrl: "https://cdn.example/r2.png" }])).toBe(false);
        expect(sameVideoResourceOptions(list, [{ ...base, storageKey: "sk-r2" }])).toBe(false);
        expect(sameVideoResourceOptions(list, [{ ...base, text: "台词" }])).toBe(false);
    });
});
