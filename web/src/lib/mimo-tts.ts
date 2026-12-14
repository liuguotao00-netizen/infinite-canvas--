export const mimoTextModels = ["mimo-v2.5", "mimo-v2.5-pro"] as const;

export const mimoTtsModels = ["mimo-v2.5-tts", "mimo-v2.5-tts-voicedesign", "mimo-v2.5-tts-voiceclone"] as const;

export const mimoModels = [...mimoTextModels, ...mimoTtsModels] as const;

export function isMimoVoiceDesignModel(model: string) {
    return model.trim().toLowerCase() === "mimo-v2.5-tts-voicedesign";
}

export function isMimoVoiceCloneModel(model: string) {
    return model.trim().toLowerCase() === "mimo-v2.5-tts-voiceclone";
}

export function isMimoChannel(channel?: { protocol?: string; baseUrl?: string } | null) {
    const baseUrl = channel?.baseUrl?.trim().toLowerCase() || "";
    return baseUrl.includes("xiaomimimo.com");
}
