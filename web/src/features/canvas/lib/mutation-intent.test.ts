import assert from "node:assert/strict";
import { describe, test } from "vitest";

import { classifyMutationField, intentKindForField, resolveFieldConflictPolicy } from "./mutation-intent";

describe("mutation-intent 冲突分类守卫", () => {
    test("metadata.mask 与 metadata.references 同级归类为 selection 并强制冲突保护", () => {
        for (const path of ["metadata.mask", "metadata.references"]) {
            assert.equal(classifyMutationField(path), "selection");
            assert.equal(intentKindForField(path), "version-switch");
            const policy = resolveFieldConflictPolicy(path, { policy: "document", preference: "durable" });
            assert.equal(policy.fieldClass, "selection");
            assert.equal(policy.strategy, "conflict");
            assert.equal(policy.requiresConflict, true);
        }
    });
});
