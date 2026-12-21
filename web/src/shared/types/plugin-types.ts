import type { Asset } from "@/shared/types/asset";

export const PLUGIN_API_VERSION = "yingce.plugin/v2";

type PluginSurface = "node" | "fullscreen" | "hybrid" | "asset-source" | "settings" | "wallet";

export type PluginField = {
    name: string;
    type: "string" | "number" | "boolean" | "secret" | "url" | "select" | "json";
    label?: string;
    required?: boolean;
    default?: string | number | boolean;
    description?: string;
    values?: string[];
};

export type PluginManifest = {
    apiVersion: string;
    id: string;
    name: string;
    version: string;
    publishedAt?: string;
    updatedAt?: string;
    description?: string;
    documentation?: string;
    author?: string;
    trusted?: boolean;
    permissions?: string[];
    surfaces?: PluginSurface[];
    upstreamKind?: string;
    configuration?: { fields?: PluginField[] };
    runtime?: { backend?: string; web?: string };
    contributes?: {
        providers?: unknown[];
        paymentProviders?: unknown[];
        workflows?: unknown[];
        canvasNodes?: unknown[];
        assetSources?: string[];
        aiCapabilities?: string[];
        transforms?: unknown[];
        usageObservers?: string[];
    };
};

export type PluginTextContentPart = { type: "text"; text: string } | { type: "image_url"; image_url: { url: string } };

export type PluginTextMessage = {
    role: "system" | "user" | "assistant";
    content: string | PluginTextContentPart[];
};

export type PluginTextTool = {
    type: "function";
    function: {
        name: string;
        description?: string;
        parameters: Record<string, unknown>;
        strict?: boolean;
    };
};

type PluginTextToolChoice = "auto" | "required" | { type: "function"; name: string };

type PluginTextToolCall = {
    name: string;
    arguments: string;
};

type PluginTextResponse = {
    content: string;
    toolCalls: PluginTextToolCall[];
};

type PluginTextRequest = {
    model?: string;
    messages: PluginTextMessage[];
    tools?: PluginTextTool[];
    toolChoice?: PluginTextToolChoice;
    signal?: AbortSignal;
    onDelta?: (text: string) => void;
};

export type PluginStorage = {
    get<T>(key: string): Promise<T | null>;
    set<T>(key: string, value: T): Promise<void>;
    remove(key: string): Promise<void>;
};

export type PluginHostContext = {
    manifest: PluginManifest;
    permissions?: ReadonlySet<string>;
    storage?: PluginStorage;
    config: Readonly<PluginInstallation["config"]>;
    /** 插件宿主注入的启用状态查询，避免 lib 层直接依赖 store。 */
    isEnabled?: () => boolean;
    services?: {
        ai?: {
            text?: {
                requestToolResponse: (request: PluginTextRequest) => Promise<PluginTextResponse>;
            };
        };
    };
};

export type PromptOptimizationMode = "expand" | "refine" | "style" | "model-adapt" | "reference";

export type PromptOptimizationInput = {
    prompt: string;
    mode: PromptOptimizationMode;
    generationMode: "image" | "video";
    targetModel?: string;
    targetProtocol?: string;
    optimizerModel?: string;
    context?: {
        texts?: Array<{ title: string; text: string }>;
        images?: Array<{ title: string; url: string }>;
    };
};

export type PromptOptimizationVariant = {
    label: string;
    prompt: string;
};

export type PromptOptimizationResult = {
    optimizedPrompt: string;
    negativePrompt: string;
    changes: string[];
    assumptions: string[];
    variants: PromptOptimizationVariant[];
    modelProfile?: { id: string; label: string };
};

export type PromptOptimizerProvider = {
    optimize: (input: PromptOptimizationInput, options?: { signal?: AbortSignal; onDelta?: (text: string) => void }) => Promise<PromptOptimizationResult>;
};

type ExternalAssetKind = Asset["kind"] | "model" | "entity";

export type ExternalAssetItem = {
    id: string;
    title: string;
    kind: ExternalAssetKind;
    thumbnailUrl?: string;
    fileUrl?: string;
    mimeType?: string;
    width?: number;
    height?: number;
    bytes?: number;
    tags?: string[];
    folderId?: string;
    folderIds?: string[];
    folderPath?: string[];
    description?: string;
    metadata?: Record<string, unknown>;
};

type AssetSourceQuery = {
    keyword?: string;
    folderId?: string;
    tags?: string[];
    kind?: ExternalAssetKind;
    limit?: number;
    offset?: number;
    signal?: AbortSignal;
};

export type AssetSourceProvider = {
    listFolders?: (signal?: AbortSignal) => Promise<Array<{ id: string; name: string; parentId?: string }>>;
    list?: (query: AssetSourceQuery) => Promise<ExternalAssetItem[]>;
    importAsset?: (item: ExternalAssetItem, signal?: AbortSignal) => Promise<Asset>;
    uploadAsset?: (asset: Asset, signal?: AbortSignal) => Promise<ExternalAssetItem>;
    uploadAssetToFolder?: (asset: Asset, folderId?: string, signal?: AbortSignal) => Promise<ExternalAssetItem>;
    uploadFile?: (file: File, folderId?: string, signal?: AbortSignal) => Promise<ExternalAssetItem>;
    createFolder?: (name: string, parentId?: string) => Promise<void>;
};

export type RegisteredPlugin = {
    manifest: PluginManifest;
    source?: string;
    agentActions?: unknown[];
    createAssetSource?: (context: PluginHostContext) => AssetSourceProvider;
    createPromptOptimizer?: (context: PluginHostContext) => PromptOptimizerProvider;
};

export type PluginInstallation = {
    manifest: PluginManifest;
    enabled: boolean;
    config: Record<string, string | number | boolean>;
    installedAt: string;
    updatedAt: string;
    lastError?: string;
};

export type UserPluginState = {
    pluginId: string;
    platformAvailable: boolean;
    userEnabled: boolean;
    userConfigured: boolean;
    effectiveEnabled: boolean;
    canToggle: boolean;
    canConfigure: boolean;
    blockedReason?: string;
};
