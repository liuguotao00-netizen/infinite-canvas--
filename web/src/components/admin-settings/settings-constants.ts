import { modelChannelDefaultBaseUrls } from "@/lib/model-channel";
import type { AdminModelChannel, AdminSettings, AdminStorageProvider } from "@/services/api/admin";

import { emptySmsAuth } from "./sms-auth-defaults";

export const emptySettings: AdminSettings = {
    public: {
        modelChannel: {
            availableModels: [],
            availableWorkflows: [],
            modelCosts: [],
            channels: [],
            defaultModel: "",
            defaultImageModel: "",
            defaultVideoModel: "",
            defaultTextModel: "",
            defaultAudioModel: "",
            streamImages: false,
            responseFormatB64Json: false,
            codexCli: false,
            videoGenerateAudio: true,
            canvasImageCount: "1",
            nodeRegenerateBehavior: "new-node",
            systemPrompt: "",
            systemPrompts: { image: "", video: "", text: "", workflow: "", workflowAgent: "" },
        },
        auth: { allowRegister: true, sms: { enabled: false }, legal: { termsUrl: "", privacyUrl: "" } },
        storage: { mode: "local_indexeddb" },
    },
    private: {
        channels: [],
        aiLog: { localDirectReportEnabled: false, cleanup: { enabled: false, retentionDays: 14, cron: "0 3 * * *" } },
        auth: { sms: emptySmsAuth() },
        storage: {
            mode: "local_indexeddb",
            allowUserGlobalProvider: false,
            serverPublicBaseUrl: "",
            userStorageQuotaBytes: 0,
            autoSyncAllAssets: false,
            providers: [],
            legacyProviders: [],
            roundRobinCursor: 0,
            capacityCheck: { enabled: false, cron: "0 */6 * * *" },
            capacityLimitBytes: 9 * 1024 * 1024 * 1024,
        },
        payment: {
            siteOrigin: "",
            alipay: { enabled: false, sandbox: true, appId: "", privateKey: "", alipayPublicKey: "", returnUrl: "/recharge" },
        },
    },
};

export const emptyChannel: AdminModelChannel = {
    id: "",
    protocol: "openai",
    name: "",
    baseUrl: modelChannelDefaultBaseUrls.openai,
    apiKey: "",
    models: [],
    weight: 1,
    timeout: 600,
    enabled: true,
    remark: "",
};

export const emptyS3StorageProvider: AdminStorageProvider = {
    id: "",
    name: "",
    type: "s3",
    endpoint: "",
    region: "auto",
    bucket: "",
    bucketInHost: false,
    accessKeyId: "",
    secretAccessKey: "",
    sessionToken: "",
    s3Preset: "custom",
    pathStyle: false,
    publicBaseUrl: "",
    pathPrefix: "canvas",
    username: "",
    password: "",
    weight: 1,
    enabled: true,
    ownerUserId: "",
    capacityBytes: 0,
    capacityCheckedAt: "",
    capacityExceeded: false,
    testedAt: "",
    testedDigest: "",
};

export const emptyWebDAVStorageProvider: AdminStorageProvider = { ...emptyS3StorageProvider, name: "", type: "webdav", region: "", allowPrivateNetwork: false };

export type EditorMode = "visual" | "json";
