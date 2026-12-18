import type { AdminStorageProvider } from "@/services/api/admin";

export type StorageConnectionTestState = {
    ok: boolean;
    message: string;
    testedAt: string;
    testedDigest?: string;
    fingerprint: string;
    saved?: boolean;
};

export function storageConnectionFingerprint(provider: AdminStorageProvider) {
    return JSON.stringify({
        vendor: provider.vendor || "",
        type: provider.type || "",
        endpoint: provider.endpoint?.trim() || "",
        region: provider.region?.trim() || "",
        bucket: provider.bucket?.trim() || "",
        bucketInHost: provider.bucketInHost === true,
        pathStyle: provider.pathStyle === true,
        s3Preset: provider.s3Preset || "",
        accessKeyId: provider.accessKeyId?.trim() || "",
        secretAccessKey: provider.secretAccessKey?.trim() || "",
        sessionToken: provider.sessionToken?.trim() || "",
        pathPrefix: provider.pathPrefix?.trim() || "",
    });
}

export function storageConnectionFieldsDirty(fingerprint: string, provider: AdminStorageProvider) {
    return fingerprint !== storageConnectionFingerprint(provider);
}
