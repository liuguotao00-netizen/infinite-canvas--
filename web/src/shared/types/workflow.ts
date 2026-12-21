import type { WorkflowCatalog, WorkflowPublishStatus } from "@/shared/lib/workflow-catalog";
// 工作流记录跨 feature 共享类型。

export type CreativeWorkflowRecord<T = unknown> = {
    id: string;
    ownerUserId?: string;
    ownerDisplayName?: string;
    catalog?: WorkflowCatalog;
    publishStatus?: WorkflowPublishStatus;
    publishNote?: string;
    submittedAt?: string;
    reviewedAt?: string;
    publishedWorkflowId?: string;
    sourceWorkflowId?: string;
    sourcePersonalWorkflowId?: string;
    enabled?: boolean;
    sort?: number;
    name: string;
    category: string;
    description: string;
    data: T;
    createdAt: string;
    updatedAt: string;
    lastRunAt?: string;
    editable: boolean;
};
