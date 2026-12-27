import type {
    AdminBasicSettingsPayload,
    AdminModelChannel,
    AdminPrivateStorageSettings,
    AdminPublicSettings,
    AdminRuntimePolicy,
} from "@/features/admin";
import { emptyS3StorageProvider } from "@/features/admin/lib/storage-vendor";

export { emptyS3StorageProvider };

export const emptyPublicSettings: AdminPublicSettings = {
    modelChannel: {
        channels: [],
        systemPrompt: "",
        systemPrompts: { image: "", video: "", text: "", workflow: "", workflowAgent: "" },
    },
    auth: {
        allowRegister: true,
        sms: { enabled: false },
        legal: { termsUrl: "", privacyUrl: "" },
    },
};

export const emptyBasicSettings: AdminBasicSettingsPayload = {
    auth: {
        allowRegister: true,
        sms: { enabled: false },
        legal: { termsUrl: "", privacyUrl: "" },
    },
    apiLog: {
        cleanup: { enabled: false, retentionDays: 14, cron: "0 3 * * *" },
    },
};

export const emptyStorageSettings: AdminPrivateStorageSettings = {
    mode: "server_local",
    serverPublicBaseUrl: "",
    allowPrivateProxy: false,
    localOffloadBudgetBytes: 10 * 1024 * 1024 * 1024,
    offloadEnabled: true,
    providers: [],
    capacityCheck: { enabled: false, cron: "0 */6 * * *" },
    capacityLimitBytes: 0,
};

export const emptyRuntimePolicy: AdminRuntimePolicy = {
    resource: {
        resourceUploadMB: 50,
        generatedFileMB: 64,
        dailyUploadMB: 2048,
        storedFileGB: 20,
        structuredDataMB: 256,
        taskDataGB: 1,
        assetCount: 2000,
        canvasCount: 1000,
        taskCount: 20000,
        apiCallLogCount: 100000,
        recycleBinRetentionDays: 30,
        agentHistoryMB: 256,
        agentHistoryGlobalMB: 8192,
        agentStepMaxOutputTokens: 0,
        agentStepTimeoutSeconds: 0,
    },
    storage: {
        transferTimeoutSeconds: 120,
        accessURLTTLSeconds: 14400,
        providerAccessURLTTLSeconds: 14400,
        nonSeekableBufferMB: 64,
        errorBodyKB: 1,
    },
};

const defaultMediaTransport = { image: "protocol", video: "protocol", audio: "protocol" };

export const emptyChannel: AdminModelChannel = {
    id: "",
    apiFormat: "openai",
    name: "",
    baseUrl: "https://api.openai.com",
    apiKey: "",
    uploadApiKey: "",
    models: [],
    timeout: 600,
    enabled: true,
    remark: "",
    mediaTransport: { ...defaultMediaTransport },
};

export type EditorMode = "visual" | "json";
