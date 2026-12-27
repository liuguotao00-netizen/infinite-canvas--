import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { expect, test } from "vitest";
import type { GenerationSpec } from "../../lib/generation-contract.generated";
import { resolveGenerationInputs, type EffectiveInputCandidate } from "./effective-inputs";

type EffectiveCase = {
    name: string;
    prompt: string;
    candidates: EffectiveInputCandidate[];
    spec?: GenerationSpec;
    firstFrameNodeId?: string;
    lastFrameNodeId?: string;
    videoReferenceMode?: "text" | "frames";
    expected: {
        references: Array<{ bindingId?: string; nodeId?: string; role: string; kind: string; order: number; resolution: string; origin: string }>;
        firstFrameNodeId?: string;
        lastFrameNodeId?: string;
        counts: { image: number; video: number; audio: number; text: number };
        issues: string[];
    };
};

const cases = JSON.parse(
    readFileSync(resolve(process.cwd(), "../internal/shared/effectiveinput/testdata/effective_input_cases.json"), "utf8"),
) as EffectiveCase[];

test("同一组有效输入样例在 Go 与 TS 解析出相同角色、顺序、去重、首尾帧与视频模式结果", () => {
    expect(cases.length).toBeGreaterThan(0);
    for (const item of cases) {
        const result = resolveGenerationInputs({
            prompt: item.prompt,
            candidates: item.candidates,
            ...(item.spec ? { spec: item.spec } : {}),
            ...(item.firstFrameNodeId ? { firstFrameNodeId: item.firstFrameNodeId } : {}),
            ...(item.lastFrameNodeId ? { lastFrameNodeId: item.lastFrameNodeId } : {}),
            ...(item.videoReferenceMode ? { videoReferenceMode: item.videoReferenceMode } : {}),
        });
        expect(result.references.length, item.name).toBe(item.expected.references.length);
        result.references.forEach((got, index) => {
            const want = item.expected.references[index]!;
            expect(
                { nodeId: got.nodeId, role: got.role, kind: got.kind, order: got.order, resolution: got.resolution, origin: got.origin },
                `${item.name} reference[${index}]`,
            ).toEqual({ nodeId: want.nodeId, role: want.role, kind: want.kind, order: want.order, resolution: want.resolution, origin: want.origin });
            if (want.bindingId) expect(got.bindingId, item.name).toBe(want.bindingId);
        });
        expect(result.firstFrame?.nodeId, item.name).toBe(item.expected.firstFrameNodeId);
        expect(result.lastFrame?.nodeId, item.name).toBe(item.expected.lastFrameNodeId);
        expect(result.counts, item.name).toEqual(item.expected.counts);
        expect(result.issues.map((issue) => issue.code), item.name).toEqual(item.expected.issues);
    }
});
