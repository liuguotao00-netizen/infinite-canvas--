import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { expect, test } from "vitest";
import { parseGenerationSpec } from "./generation-contract";

type GenerationCase = {
    name: string;
    valid: boolean;
    input: Record<string, unknown>;
    expectedMetadata?: Record<string, unknown>;
    errorPath?: string;
};

const cases = JSON.parse(
    readFileSync(resolve(process.cwd(), "../internal/modules/canvas/contract/testdata/generation_spec_cases.json"), "utf8"),
) as GenerationCase[];

test("跨端生成合同样例在 Go 与 TS 得到一致的合法性与错误路径", () => {
    expect(cases.length).toBeGreaterThan(0);
    for (const item of cases) {
        if (item.valid) {
            const result = parseGenerationSpec(item.input);
            expect(result.ok, item.name).toBe(true);
            if (!result.ok) continue;
            for (const [key, value] of Object.entries(item.expectedMetadata || {})) {
                expect((result.metadata as Record<string, unknown>)[key], `${item.name} metadata.${key}`).toEqual(value);
            }
        } else {
            const result = parseGenerationSpec(item.input);
            expect(result.ok, item.name).toBe(false);
            if (!result.ok) expect(result.path, item.name).toBe(item.errorPath);
        }
    }
});
