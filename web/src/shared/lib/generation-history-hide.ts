/** 任务从历史隐藏与历史记录删除是两个独立确认结果；隐藏不取消运行、不停止计费。 */

export const HIDE_TASK_FROM_HISTORY_TITLE = "从历史移除任务";
export const HIDE_TASK_FROM_HISTORY_CONTENT =
    "将从历史中移除。运行中的任务不会停止，仍可能继续计费。如需停止请使用取消。";
const DELETE_GENERATION_HISTORY_TITLE = "删除生成历史";
const DELETE_GENERATION_HISTORY_CONTENT = "将删除选中的生成历史记录。此确认与任务隐藏分开，删除历史不会取消仍在运行的任务。";

type ConfirmFn = (config: Record<string, unknown>) => void;

function confirmModal(modal: { confirm: ConfirmFn }, title: string, content: string, okText: string) {
    return new Promise<boolean>((resolve) => {
        modal.confirm({
            title,
            content,
            okText,
            cancelText: "取消",
            okButtonProps: { danger: true },
            onOk: () => resolve(true),
            onCancel: () => resolve(false),
        });
    });
}

/** 先确认任务隐藏，再独立确认历史删除；任一步取消则中止。 */
export async function confirmHideTasksAndDeleteHistory(
    modal: { confirm: ConfirmFn },
    options: { hasBackendTasks: boolean; historyCount: number },
) {
    if (options.hasBackendTasks) {
        const hideOk = await confirmModal(modal, HIDE_TASK_FROM_HISTORY_TITLE, HIDE_TASK_FROM_HISTORY_CONTENT, "从历史移除");
        if (!hideOk) return false;
    }
    const historyLabel = options.historyCount > 1 ? `删除 ${options.historyCount} 条生成历史` : "删除生成历史";
    return confirmModal(modal, DELETE_GENERATION_HISTORY_TITLE, `${DELETE_GENERATION_HISTORY_CONTENT}${options.historyCount > 1 ? ` 共 ${options.historyCount} 条。` : ""}`, historyLabel);
}
