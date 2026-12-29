import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";

/** 视觉质检场景提示：支持电商商品保真、短剧角色一致性与自动通用复核。 */
export type VisualQaModeHint = "auto" | "ecommerce" | "short_drama";

type VisualQaPromptOptions = {
    /** 待质检的目标成图节点 ID 列表。 */
    targetNodeIds: readonly string[];
    /** 当前画布全部节点（用于解析节点标题、类型与元数据参考来源）。 */
    nodes?: readonly CanvasNodeData[];
    /** 当前画布全部连线（用于追溯上游原参考图节点）。 */
    connections?: readonly CanvasConnection[];
    /** 场景偏好提示，默认 auto 同时覆盖电商商品与短剧角色场景。 */
    modeHint?: VisualQaModeHint;
};

type VisualQaPromptResult = {
    /** 发送给通用画布助手的强约束视觉质检指令。 */
    prompt: string;
    /** 去重后的目标成图节点 ID 列表。 */
    targetNodeIds: string[];
    /** 从连线与输入快照追溯到的上游参考图节点 ID 列表（不含目标节点自身）。 */
    upstreamReferenceNodeIds: string[];
    /** 合并上游参考图与目标成图后的完整引用节点 ID 列表（供助手附带上下文）。 */
    referenceNodeIds: string[];
};

const MAX_LISTED_NODES = 12;

function isImageOrPanoramaType(type: CanvasNodeType): boolean {
    return type === CanvasNodeType.Image || type === CanvasNodeType.Panorama;
}

/**
 * 判断节点是否为可用于像素级视觉质检的已完成图片节点：
 * - 仅图片或全景图节点可作为视觉质检对象；
 * - 必须已具备可读取的媒体内容或 storageKey，且不处于生成中（loading）状态。
 */
export function isInspectableImageNode(node: CanvasNodeData | undefined | null): boolean {
    if (!node || !isImageOrPanoramaType(node.type)) return false;
    if (node.metadata?.status === "loading") return false;
    return Boolean(node.metadata?.content || node.metadata?.storageKey);
}

/**
 * 从画布连线与输入快照中追溯目标成图节点的上游参考图节点 ID：
 * - 优先按连线 `referenceOrder` 升序查找直接连入目标节点的上游图片节点；
 * - 若上游为 `Config` 配置节点，继续向上穿透一层收集连入该配置节点的图片节点；
 * - 若连线缺失，补充读取目标节点 `metadata.inputSnapshot.entries` 与 `metadata.references`；
 * - 自动过滤掉目标节点自身、重复项及不存在/无媒体内容的节点。
 */
export function findUpstreamReferenceNodeIds(
    targetNodeIds: readonly string[],
    nodes: readonly CanvasNodeData[],
    connections: readonly CanvasConnection[],
): string[] {
    const targetSet = new Set(targetNodeIds.map((id) => id.trim()).filter(Boolean));
    if (!targetSet.size || !nodes.length) return [];

    const nodeById = new Map(nodes.map((node) => [node.id, node]));
    const incomingByTarget = new Map<string, CanvasConnection[]>();
    for (const connection of connections) {
        const list = incomingByTarget.get(connection.toNodeId);
        if (list) list.push(connection);
        else incomingByTarget.set(connection.toNodeId, [connection]);
    }
    for (const list of incomingByTarget.values()) {
        list.sort(
            (left, right) =>
                (left.referenceOrder ?? Number.MAX_SAFE_INTEGER)
                - (right.referenceOrder ?? Number.MAX_SAFE_INTEGER),
        );
    }

    const found: string[] = [];
    const seen = new Set<string>();
    const appendCandidate = (candidateId: string | undefined) => {
        const id = candidateId?.trim();
        if (!id || targetSet.has(id) || seen.has(id)) return;
        const node = nodeById.get(id);
        if (!isInspectableImageNode(node)) return;
        seen.add(id);
        found.push(id);
    };

    for (const targetId of targetSet) {
        const directIncoming = incomingByTarget.get(targetId) ?? [];
        for (const edge of directIncoming) {
            const source = nodeById.get(edge.fromNodeId);
            if (!source) continue;
            if (source.type === CanvasNodeType.Config) {
                const configIncoming = incomingByTarget.get(source.id) ?? [];
                for (const configEdge of configIncoming) {
                    appendCandidate(configEdge.fromNodeId);
                }
                continue;
            }
            appendCandidate(source.id);
        }

        // 兜底：若节点存在输入快照或静态引用数组（例如 Agent 创建节点未建显式连线时），补齐上游参考图
        const targetNode = nodeById.get(targetId);
        const snapshotEntries = targetNode?.metadata?.inputSnapshot?.entries ?? [];
        for (const entry of snapshotEntries) {
            if (entry.kind === "image" && entry.nodeId) {
                appendCandidate(entry.nodeId);
            }
        }
        const rawRefs = targetNode?.metadata?.references ?? [];
        for (const refId of rawRefs) {
            appendCandidate(refId);
        }
    }

    return found;
}

function formatNodeDescriptor(nodeId: string, nodeById: Map<string, CanvasNodeData>): string {
    const node = nodeById.get(nodeId);
    const title = node?.title?.trim();
    return title ? `「${title}」（节点 ID: ${nodeId}）` : `节点 ${nodeId}`;
}

function describeFocusLabel(modeHint: VisualQaModeHint): string {
    if (modeHint === "ecommerce") return "电商商品视觉保真质检";
    if (modeHint === "short_drama") return "短剧分镜与角色一致性视觉质检";
    return "成图视觉保真与一致性质检（兼顾电商商品保真与短剧角色一致）";
}

/**
 * 构造强约束「一键视觉质检」指令：
 * - 强制调用 `canvas_inspect_image` 进行真实像素对比，严禁凭空猜测；
 * - 按 5 项核心验收维度逐张输出结论与可执行局部重绘/重生成建议；
 * - 明确约束本轮仅质检与给建议，绝不自动发起扣费生成。
 */
export function buildVisualQaPrompt(options: VisualQaPromptOptions): VisualQaPromptResult {
    const targetNodeIds = Array.from(
        new Set(options.targetNodeIds.map((id) => id.trim()).filter(Boolean)),
    );
    const nodes = options.nodes ?? [];
    const connections = options.connections ?? [];
    const modeHint = options.modeHint ?? "auto";
    const nodeById = new Map(nodes.map((node) => [node.id, node]));

    const upstreamReferenceNodeIds = findUpstreamReferenceNodeIds(targetNodeIds, nodes, connections);
    const referenceNodeIds = Array.from(new Set([...upstreamReferenceNodeIds, ...targetNodeIds]));

    const listedTargets = targetNodeIds
        .slice(0, MAX_LISTED_NODES)
        .map((id, idx) => `${idx + 1}. ${formatNodeDescriptor(id, nodeById)}`);
    if (targetNodeIds.length > MAX_LISTED_NODES) {
        listedTargets.push(`…以及其余 ${targetNodeIds.length - MAX_LISTED_NODES} 张成图节点`);
    }

    const listedRefs = upstreamReferenceNodeIds
        .slice(0, MAX_LISTED_NODES)
        .map((id, idx) => `${idx + 1}. ${formatNodeDescriptor(id, nodeById)}`);

    const lines: string[] = [
        `请对以下成图执行【${describeFocusLabel(modeHint)}】：`,
        "",
        "【待质检成图节点】",
        ...(listedTargets.length ? listedTargets : ["（请核对当前附带的成图节点）"]),
    ];

    if (listedRefs.length) {
        lines.push("", "【对应上游原参考图节点】", ...listedRefs);
    } else {
        lines.push("", "【上游原参考图】当前未检测到连线关联的上游参考图，请结合会话上下文与画面自身细节逐张核查。");
    }

    lines.push(
        "",
        "【强制执行要求】",
        "1. 必须调用 `canvas_inspect_image` 工具逐张读取上述成图（以及对应的上游原参考图）进行真实像素级对比核查，严禁跳过看图或凭记忆猜测。",
        "2. 请严格按以下 5 个维度逐张输出结构化质检结论（标注「通过」或「需修复」，并指出具体问题部位）：",
        "   ① 商品轮廓 / 角色五官一致性：主体外形比例、结构细节或人物五官/发型/服饰与原参考图是否一致、无走样变形；",
        "   ② 材质与配色还原：表面材质质感、主辅色还原与光影方向是否准确，多张套图之间画风是否统一；",
        "   ③ Logo / 印字无错字：品牌标识、包装印字、数字与符号是否清晰完整，无乱码、缺笔或拼写错误；",
        "   ④ 无多余穿帮配件：边缘裁切、肢体/手部、道具与背景是否干净合理，无多余漂浮物、畸形或错位穿帮；",
        "   ⑤ 画面文字可读性与安全区：卖点文案/角标对比度、字号排版是否清晰易读，是否避开平台裁切与遮挡安全区，无错别字或未经确认的虚构参数。",
        "3. 对每一张判定为「需修复」的成图，请给出明确可执行的局部重绘（inpaint）或定向重生成修改建议（包含需保持不变的锚点与具体提示词修正要点）。",
        "4. 本轮仅输出质检报告与修复建议，请勿自动发起重绘或扣费生成，待我确认需要修复的节点后再执行。",
    );

    return {
        prompt: lines.join("\n"),
        targetNodeIds,
        upstreamReferenceNodeIds,
        referenceNodeIds,
    };
}
