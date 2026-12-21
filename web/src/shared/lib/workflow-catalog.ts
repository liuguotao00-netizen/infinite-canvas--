export type WorkflowCatalog = "official" | "community" | "personal";

export type WorkflowPublishStatus = "none" | "pending" | "approved" | "rejected";

export const workflowCatalogLabels: Record<WorkflowCatalog, string> = {
    official: "官方工作流",
    community: "社区工作流",
    personal: "我的工作流",
};

/** inspiration-browse：创作灵感里逛官方/社区；personal：生图抽屉里只管理自己的 */
export type WorkflowCatalogScope = "inspiration-browse" | "personal";