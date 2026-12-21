"use client";

import { useRef } from "react";

import { createGenerationRuntime, type GenerationRuntimeRegistry } from "@/shared/generation-runtime";

/** 页面级 shared/generation-runtime 稳定实例：画布/工作台共用同一创建与持有方式。 */
export function useGenerationRuntime(): GenerationRuntimeRegistry {
    const ref = useRef<GenerationRuntimeRegistry | null>(null);
    if (!ref.current) ref.current = createGenerationRuntime();
    return ref.current;
}
