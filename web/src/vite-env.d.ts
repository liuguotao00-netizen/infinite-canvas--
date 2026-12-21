/// <reference types="vite/client" />

interface ImportMetaEnv {
    readonly VITE_APP_VERSION: string;
    readonly VITE_APP_RELEASES: string;
    readonly VITE_COMFY_BRIDGE_URL?: string;
}

interface ImportMeta {
    readonly env: ImportMetaEnv;
}
