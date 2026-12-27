import { describe, expect, test } from "vitest";

import { emptyStorageSettings } from "@/features/admin/components/admin-settings/settings-constants";
import type { AdminPrivateStorageSettings } from "@/features/admin";

import { hasStorageChanges, storageResponseMatches } from "./storage-settings-view";

describe("storageResponseMatches 规范化对账", () => {
    test("从 server_local 首次切换并保存阿里云 OSS 时，服务端推导 mode=server_s3 与补全默认值视为一致", () => {
        const draft: AdminPrivateStorageSettings = {
            ...emptyStorageSettings,
            mode: "server_local",
            localOffloadBudgetBytes: 0,
            providers: [
                {
                    id: "",
                    name: "阿里云 OSS",
                    vendor: "aliyun",
                    type: "s3",
                    endpoint: "",
                    region: "oss-cn-hangzhou",
                    bucket: "demo-bucket",
                    bucketInHost: false,
                    accessKeyId: "ak-demo",
                    secretAccessKey: "sk-demo",
                    sessionToken: "",
                    s3Preset: "custom",
                    pathStyle: false,
                    pathPrefix: "mfncanvas",
                    enabled: true,
                    ownerUserId: "",
                    capacityBytes: 0,
                    capacityCheckedAt: "",
                    capacityExceeded: false,
                    testTicket: "v1.ticket",
                },
            ],
        };
        const serverSaved: AdminPrivateStorageSettings = {
            ...emptyStorageSettings,
            mode: "server_s3",
            localOffloadBudgetBytes: 10 * 1024 * 1024 * 1024,
            providers: [
                {
                    id: "storage-1234",
                    name: "阿里云 OSS",
                    vendor: "aliyun",
                    type: "s3",
                    endpoint: "https://oss-cn-hangzhou.aliyuncs.com",
                    region: "oss-cn-hangzhou",
                    bucket: "demo-bucket",
                    bucketInHost: true,
                    accessKeyId: "ak-demo",
                    secretAccessKey: "",
                    hasSecretAccessKey: true,
                    sessionToken: "",
                    s3Preset: "custom",
                    pathStyle: false,
                    pathPrefix: "mfncanvas",
                    enabled: true,
                    ownerUserId: "",
                    capacityBytes: 0,
                    capacityCheckedAt: "",
                    capacityExceeded: false,
                },
            ],
        };

        expect(storageResponseMatches(draft, serverSaved)).toBe(true);
    });

    test("从云存储切回本地盘时，mode=server_local 与空 providers 一致", () => {
        const draft: AdminPrivateStorageSettings = {
            ...emptyStorageSettings,
            mode: "server_s3",
            providers: [],
        };
        const serverSaved: AdminPrivateStorageSettings = {
            ...emptyStorageSettings,
            mode: "server_local",
            providers: [],
        };

        expect(storageResponseMatches(draft, serverSaved)).toBe(true);
    });

    test("服务端真正返回不同 bucket 或未保存新密钥时返回 false", () => {
        const draft: AdminPrivateStorageSettings = {
            ...emptyStorageSettings,
            mode: "server_s3",
            providers: [
                {
                    id: "",
                    name: "阿里云 OSS",
                    vendor: "aliyun",
                    type: "s3",
                    endpoint: "https://oss-cn-hangzhou.aliyuncs.com",
                    region: "oss-cn-hangzhou",
                    bucket: "bucket-a",
                    bucketInHost: true,
                    accessKeyId: "ak-demo",
                    secretAccessKey: "sk-demo",
                    s3Preset: "custom",
                    pathStyle: false,
                    pathPrefix: "mfncanvas",
                    enabled: true,
                    ownerUserId: "",
                    capacityBytes: 0,
                    capacityCheckedAt: "",
                    capacityExceeded: false,
                },
            ],
        };
        const wrongBucket: AdminPrivateStorageSettings = {
            ...draft,
            providers: [{ ...draft.providers[0], bucket: "bucket-b", secretAccessKey: "", hasSecretAccessKey: true }],
        };
        const missingSecret: AdminPrivateStorageSettings = {
            ...draft,
            providers: [{ ...draft.providers[0], secretAccessKey: "", hasSecretAccessKey: false }],
        };

        expect(storageResponseMatches(draft, wrongBucket)).toBe(false);
        expect(storageResponseMatches(draft, missingSecret)).toBe(false);
    });

    test("火山引擎 TOS 省略 endpoint 或填无协议头/带 bucket 域名时，与后端 NormalizeVolcengineTOSLocation 结果一致", () => {
        const draftByRegionOnly: AdminPrivateStorageSettings = {
            ...emptyStorageSettings,
            mode: "server_local",
            providers: [
                {
                    id: "",
                    name: "火山引擎 TOS",
                    vendor: "volcengine",
                    type: "s3",
                    endpoint: "",
                    region: "CN-BEIJING",
                    bucket: "demo-tos",
                    bucketInHost: true,
                    accessKeyId: "ak-tos",
                    secretAccessKey: "sk-tos",
                    sessionToken: "",
                    s3Preset: "custom",
                    pathStyle: true,
                    pathPrefix: "mfncanvas",
                    enabled: true,
                    ownerUserId: "",
                    capacityBytes: 0,
                    capacityCheckedAt: "",
                    capacityExceeded: false,
                    testTicket: "v1.ticket",
                },
            ],
        };
        const draftByBucketHost: AdminPrivateStorageSettings = {
            ...draftByRegionOnly,
            providers: [
                {
                    ...draftByRegionOnly.providers[0],
                    region: "",
                    endpoint: "demo-tos.tos-cn-beijing.volces.com/",
                },
            ],
        };
        const serverSaved: AdminPrivateStorageSettings = {
            ...emptyStorageSettings,
            mode: "server_s3",
            capacityLimitBytes: 0,
            localOffloadBudgetBytes: 10 * 1024 * 1024 * 1024,
            providers: [
                {
                    id: "storage-tos-1",
                    name: "火山引擎 TOS",
                    vendor: "volcengine",
                    type: "s3",
                    endpoint: "https://tos-cn-beijing.volces.com",
                    region: "cn-beijing",
                    bucket: "demo-tos",
                    bucketInHost: false,
                    accessKeyId: "ak-tos",
                    secretAccessKey: "",
                    hasSecretAccessKey: true,
                    sessionToken: "",
                    s3Preset: "custom",
                    pathStyle: false,
                    pathPrefix: "mfncanvas",
                    enabled: true,
                    ownerUserId: "",
                    capacityBytes: 0,
                    capacityCheckedAt: "",
                    capacityExceeded: false,
                },
            ],
        };

        expect(storageResponseMatches(draftByRegionOnly, serverSaved)).toBe(true);
        expect(storageResponseMatches(draftByBucketHost, serverSaved)).toBe(true);
    });

    test("七牛云 Kodo 使用 S3 兼容区域别名 z0 与服务端 cn-east-1 默认 S3 Endpoint 对齐", () => {
        const draft: AdminPrivateStorageSettings = {
            ...emptyStorageSettings,
            mode: "server_local",
            providers: [
                {
                    id: "",
                    name: "七牛云 Kodo",
                    vendor: "qiniu",
                    type: "s3",
                    endpoint: "",
                    region: "z0",
                    bucket: "kodo-bucket",
                    bucketInHost: false,
                    accessKeyId: "ak-qiniu",
                    secretAccessKey: "sk-qiniu",
                    sessionToken: "",
                    s3Preset: "custom",
                    pathStyle: false,
                    pathPrefix: "mfncanvas",
                    enabled: true,
                    ownerUserId: "",
                    capacityBytes: 0,
                    capacityCheckedAt: "",
                    capacityExceeded: false,
                },
            ],
        };
        const serverSaved: AdminPrivateStorageSettings = {
            ...emptyStorageSettings,
            mode: "server_s3",
            providers: [
                {
                    ...draft.providers[0],
                    id: "storage-qiniu-1",
                    region: "cn-east-1",
                    endpoint: "https://s3.cn-east-1.qiniucs.com",
                    secretAccessKey: "",
                    hasSecretAccessKey: true,
                },
            ],
        };

        expect(storageResponseMatches(draft, serverSaved)).toBe(true);
    });

    test("[B-D1] 仅勾选 clearSessionToken 时 hasStorageChanges 返回 true，且 storageResponseMatches 校验 hasSessionToken=false", () => {
        const saved: AdminPrivateStorageSettings = {
            ...emptyStorageSettings,
            mode: "server_s3",
            providers: [
                {
                    id: "storage-sts-1",
                    name: "阿里云 OSS",
                    vendor: "aliyun",
                    type: "s3",
                    endpoint: "https://oss-cn-hangzhou.aliyuncs.com",
                    region: "oss-cn-hangzhou",
                    bucket: "sts-bucket",
                    bucketInHost: true,
                    accessKeyId: "ak-sts",
                    secretAccessKey: "",
                    hasSecretAccessKey: true,
                    sessionToken: "",
                    hasSessionToken: true,
                    s3Preset: "custom",
                    pathStyle: false,
                    pathPrefix: "mfncanvas",
                    enabled: true,
                    ownerUserId: "",
                    capacityBytes: 0,
                    capacityCheckedAt: "",
                    capacityExceeded: false,
                },
            ],
        };
        const untouchedDraft: AdminPrivateStorageSettings = {
            ...saved,
            providers: [{ ...saved.providers[0], clearSessionToken: false }],
        };
        expect(hasStorageChanges(untouchedDraft, saved)).toBe(false);

        const clearOnlyDraft: AdminPrivateStorageSettings = {
            ...saved,
            providers: [{ ...saved.providers[0], clearSessionToken: true }],
        };
        expect(hasStorageChanges(clearOnlyDraft, saved)).toBe(true);

        const clearedServerSaved: AdminPrivateStorageSettings = {
            ...saved,
            providers: [{ ...saved.providers[0], hasSessionToken: false, clearSessionToken: undefined }],
        };
        expect(storageResponseMatches(clearOnlyDraft, clearedServerSaved)).toBe(true);
        expect(storageResponseMatches(clearOnlyDraft, saved)).toBe(false);
    });
});
