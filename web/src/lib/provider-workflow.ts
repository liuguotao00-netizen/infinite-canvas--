import type { WorkflowRef } from "@/lib/workflow-channel";

export function clearProviderWorkflowRef<T extends { workflowRef?: WorkflowRef | null }>(value: T): T {
    return value;
}