import { channelProtocolForConfig, type AiConfig } from "@/shared/lib/model-config-pure";

const GEMINI_PROTOCOL = "gemini" as const;


export function isGeminiConfig(config: AiConfig, model = config.model) {
    return channelProtocolForConfig({ ...config, model }) === GEMINI_PROTOCOL;
}





export function dataUrlToGeminiInlineData(dataUrl: string) {
    const match = dataUrl.match(/^data:([^;,]+);base64,([\s\S]+)$/);
    if (!match) throw new Error("Gemini 素材必须是 Base64 图片数据");
    return { inlineData: { mimeType: match[1], data: match[2] } };
}




