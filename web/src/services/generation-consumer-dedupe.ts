export type GenerationEffectStamped = {
    generationEffectKeys?: string[];
};

export function generationEffectApplied(target: GenerationEffectStamped, effectKey: string | undefined): boolean {
    return Boolean(effectKey && target.generationEffectKeys?.includes(effectKey));
}

export function stampGenerationEffectKeys(current: string[] | undefined, effectKey: string) {
    return [...new Set([...(current || []), effectKey])];
}
