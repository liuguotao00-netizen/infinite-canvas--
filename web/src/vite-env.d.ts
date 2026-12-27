/// <reference types="vite/client" />

interface ImportMetaEnv {
    readonly VITE_APP_VERSION: string;
    readonly VITE_APP_RELEASES: string;
    readonly VITE_COMFY_BRIDGE_URL?: string;
    /** 人声/伴奏分离模型下载源，必须是 HTTPS；未配置时使用 hf-mirror。 */
    readonly VITE_AUDIO_STEM_MODEL_BASE_URL?: string;
}

interface ImportMeta {
    readonly env: ImportMetaEnv;
}
