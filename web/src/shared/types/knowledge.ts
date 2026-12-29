/**
 * 通用画布知识库共享类型定义（供画布用户侧与管理后台统一消费，严禁跨 feature 互导）。
 */

export type KnowledgeScope = "system" | "user";

export type KnowledgePreset = "auto" | "ecommerce_main" | "ecommerce_detail" | "short_drama";

export type KnowledgeReviewStatus = "approved" | "pending" | "rejected";

export type KnowledgeSourceItem = {
    id: string;
    scope: KnowledgeScope;
    ownerUserId?: string;
    name: string;
    description: string;
    domain: string;
    sourceType: "builtin" | "manual";
    repoUrl?: string;
    repository?: string;
    commitRef?: string;
    license?: string;
    licenseText?: string;
    version?: string;
    status: "active" | "disabled";
    errorMessage?: string;
    lastSyncedAt?: string;
    duplicateCount: number;
    entryCount: number;
    createdAt: string;
    updatedAt: string;
};

export type KnowledgeEntryItem = {
    id: string;
    sourceId: string;
    sourceName?: string;
    scope: KnowledgeScope;
    knowledgeDomain: string;
    entryType: string;
    title: string;
    summary: string;
    guidance: string;
    contentJson?: string;
    category: string;
    platforms: string[];
    tags: string[];
    languages: string[];
    sourceUrl?: string;
    sourceCommit?: string;
    license?: string;
    version?: string;
    verifiedAt?: string;
    validUntil?: string;
    trustLevel: string;
    reviewStatus: KnowledgeReviewStatus;
    createdAt: string;
    updatedAt: string;
};

export type UserKnowledgeSourcesResponse = {
    systemAvailable: boolean;
    systemCount: number;
    items: KnowledgeSourceItem[];
};

export type KnowledgeRunConfig = {
    autoSystem?: boolean;
    preset?: KnowledgePreset;
    pinnedSourceIds?: string[];
    mentionedSourceIds?: string[];
};

export type KnowledgeEvidenceItem = {
    id: string;
    title: string;
    scope: KnowledgeScope;
    sourceName: string;
    knowledgeDomain?: string;
    domainLabel: string;
    entryType: string;
    summary: string;
    trustLevel: string;
};

export type KnowledgeProjectMountPref = {
    autoSystem: boolean;
    preset: KnowledgePreset;
    pinnedSourceIds: string[];
};

export type KnowledgeStylePreset = {
    key: string;
    group: string;
    label: string;
    palette: string[];
    summary: string;
    entryId: string;
};
