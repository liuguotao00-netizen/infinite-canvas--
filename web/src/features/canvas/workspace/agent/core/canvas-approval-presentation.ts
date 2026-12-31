import { formatCredits } from "@/shared/lib/credit-ledger";
import type {
    CanvasApprovalBatchMeta,
    CanvasApprovalCardModel,
    CanvasApprovalCommand,
} from "./canvas-approval-policy";

const MEDIA_TOOLS = new Set(["generate_image", "edit_image", "generate_audio", "generate_video", "generate_media_batch"]);
const MEDIA_VERBS: Record<string, string> = {
    generate_image: "生成图片",
    edit_image: "编辑图片",
    generate_audio: "生成音频",
    generate_video: "生成视频",
    generate_media_batch: "批量生成媒体",
};
const BATCH_MODE_VERBS: Record<CanvasApprovalBatchMeta["mode"], string> = {
    image: "批量生成图片",
    video: "批量生成视频",
    audio: "批量生成音频",
};
const DRAFT_VERBS: Record<string, string> = {
    generate_image: "创建图片草稿",
    edit_image: "创建图片草稿",
    generate_audio: "创建音频草稿",
    generate_video: "创建视频草稿",
    generate_media_batch: "创建批量媒体草稿",
};
const CANVAS_VERBS: Record<string, string> = {
    create_text_node: "创建文本节点",
    create_primary_script_node: "创建脚本节点",
    place_anchor_card: "放置资产卡",
    upsert_character_card_node: "保存角色卡",
    upsert_product_card_node: "保存商品卡",
    update_text_node: "修改文本节点",
    update_node: "修改节点",
    delete_node: "删除节点",
    create_connection: "创建连线",
    delete_connection: "删除连线",
    create_group: "创建分组",
    arrange_nodes: "整理画布",
    apply_canvas_batch: "修改画布",
};

export function toApprovalError(value: unknown, fallback: string) {
    return value instanceof Error ? value : new Error(fallback);
}

export function shortApprovalText(value: string | undefined, max = 26) {
    const first = (value || "").trim().split(/\r?\n/)[0]?.trim() || "";
    return first.length > max ? `${first.slice(0, max - 1)}…` : first;
}

/** 批量审批元信息短标签（总项数、并发数、试跑策略与封顶预算提示）。 */
export function approvalBatchHints(batch: CanvasApprovalBatchMeta | undefined): string[] {
    if (!batch) return [];
    const hints = [`共 ${batch.totalItems} 项`];
    if (batch.concurrency > 0) hints.push(`并发 ${batch.concurrency}`);
    if (batch.canary) hints.push("先试跑第 1 项");
    hints.push(
        batch.capMicrocredits === 0
            ? "免单（0 积分）"
            : `总额封顶 ${formatCredits(batch.capMicrocredits)} 积分`,
    );
    return hints;
}

/** 派生审批卡标题、副标题与主操作按钮文案。 */
export function resolveApprovalHeading(
    model: CanvasApprovalCardModel,
    command: CanvasApprovalCommand | undefined,
    objectTitle: string,
    batch?: CanvasApprovalBatchMeta,
) {
    if (model.kind !== "pending") {
        const stage = model.card.intent.stage;
        return {
            title: model.kind === "resumable"
                ? "已批准，等待继续执行"
                : (stage === "media"
                    ? "原任务交付待核对"
                    : stage === "bridge"
                        ? "本机设备任务状态待核对"
                        : "画布操作结果待核对"),
            note: model.kind === "resumable"
                ? "继续原授权，不会新建第二次授权。"
                : "核对不会新建付费任务，也不会重复提交。",
            primary: model.kind === "resumable" ? "继续已批准操作" : "核对原操作",
            danger: false,
        };
    }

    const tool = model.card.intent.tool;
    const isBridge = model.card.intent.stage === "bridge" || tool === "bridge_submit_job" || tool === "bridge_cancel_job";
    if (isBridge) {
        const isCancel = tool === "bridge_cancel_job" || command?.action === "cancel";
        const previewTitle = command?.preview?.title?.trim() || "";
        const previewDesc = command?.preview?.description?.trim();
        if (isCancel) {
            return {
                title: previewTitle || (objectTitle ? `取消本机任务 · ${objectTitle}` : "取消本机设备任务"),
                note: previewDesc || "已启动的外部进程将按进程组尽力终止，已发生的本机副作用无法自动撤回。",
                primary: "确认取消任务",
                danger: true,
            };
        }
        return {
            title: previewTitle || (objectTitle ? `本机执行 · ${objectTitle}` : "派发本机设备任务"),
            note: previewDesc || "将在已绑定的本地电脑上执行；越出本机信任范围的操作仍需在桌面端弹窗二次确认。",
            primary: "批准本机执行",
            danger: command?.jobInput?.command === "shell.exec",
        };
    }
    const isMedia = model.card.intent.stage === "media";
    if (isMedia) {
        const isBatch = tool === "generate_media_batch" || Boolean(batch);
        const batchCount = batch?.totalItems
            || (isBatch ? Math.max(model.previews.length, Array.isArray(command?.args?.items) ? command.args.items.length : 0) : 0);
        const verb = batch ? BATCH_MODE_VERBS[batch.mode] : (MEDIA_VERBS[tool] || "生成内容");
        const isFreeBatch = Boolean(batch && batch.capMicrocredits === 0);
        return {
            title: isBatch
                ? (batchCount > 0 ? `${verb}（共 ${batchCount} 项）` : verb)
                : (objectTitle ? `${verb} · ${objectTitle}` : verb),
            note: undefined,
            primary: isBatch ? (isFreeBatch ? "确认并批量生成" : "确认并批量付费") : "确认并付费",
            danger: false,
        };
    }
    if (MEDIA_TOOLS.has(tool)) {
        const verb = DRAFT_VERBS[tool] || "创建草稿";
        return { title: objectTitle ? `${verb} · ${objectTitle}` : verb, note: undefined, primary: "创建草稿", danger: false };
    }
    if (tool === "delete_node" || tool === "delete_connection") {
        const verb = tool === "delete_node" ? "删除节点" : "删除连线";
        return {
            title: objectTitle ? `${verb} · ${objectTitle}` : verb,
            note: tool === "delete_node" ? "将删除该节点及关联连线，不能撤销到操作前以外的状态" : "将删除这条连线",
            primary: "确认删除",
            danger: true,
        };
    }
    const verb = CANVAS_VERBS[tool] || "修改画布";
    return {
        title: objectTitle ? `${verb} · ${objectTitle}` : verb,
        note: undefined,
        primary: "同意执行",
        danger: false,
    };
}
