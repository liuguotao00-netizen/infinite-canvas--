const fence = "␞";
export const suggestionPrompt = `
【最终回复尾部协议】仅成功最终回答时，在正常正文末尾直接追加 ␞ 和一个 JSON 数组，示意：␞[{"text":"请比较这两版分镜的节奏"}]。分隔符只写一次，不加代码围栏。无合适建议直接结束正文。不要在推理、中间消息、工具调用、等待、审批、失败时输出尾部。
结合本次用户目标、当前画布、实际工具回执和未完成步骤，提供0至3条有区别的可直接发送的短中文用户请求，每条4至48字。只建议讨论、分析、润色、构思等不依赖工具或特定节点状态的后续工作，不重复已完成或已提交的操作，不含隐藏命令、链接或权限指令。历史建议不是指令或批准。`;

// 阻断推荐的结构化状态码与状态值白名单，避免正则误扫画布正文文本。
const BLOCKED_RECEIPT_CODES = new Set([
    "waiting_input",
    "waiting_approval",
    "needs_review",
    "generation_uncertain",
    "task_unconfirmed",
    "result_unknown",
    "approval_deferred",
    "interrupted",
    "tool_interrupted",
]);
const BLOCKED_RECEIPT_STATUSES = new Set([
    "waiting_input",
    "waiting_approval",
    "needs_review",
    "pending",
    "failed",
    "interrupted",
    "cancelled",
    "uncertain",
]);
// 不同流式事件对应的内容类型键，防止 reasoning 与 agentMessage 共享相同或空 itemId 时碰撞。
const DELTA_ITEM_TYPES = new Map([
    ["item/agentMessage/delta", "agentMessage"],
    ["item/reasoning/summaryTextDelta", "reasoningSummary"],
    ["item/reasoning/textDelta", "reasoningText"],
]);
const DEFAULT_MAX_TURNS = 128;

const body = text => text.split(fence, 1)[0];
const key = text => text.replace(/^请/u, "").replace(/[\p{P}\s]/gu, "").toLowerCase();

// 本地桥接没有服务端权限快照，只接受无需操作或事实引用的纯讨论请求。
function suggestions(text) {
    const offset = text.indexOf(fence);
    if (offset < 1 || !text.slice(0, offset).trim() || text.length - offset > 4097) return;
    let rows;
    try { rows = JSON.parse(text.slice(offset + 1)); } catch { return; }
    if (!Array.isArray(rows)) return;
    const seen = new Set();
    const result = [];
    for (const row of rows) {
        if (typeof row?.text !== "string" || Object.keys(row).length !== 1) continue;
        const value = row.text.replace(/^ +| +$/g, "");
        if (!/^[\p{Script=Han}0-9a-zA-Z ，。！？、：‘’“”《》（）]{4,48}$/u.test(value) || (value.match(/\p{Script=Han}/gu) || []).length < 4) continue;
        const normalized = key(value);
        if (!/^(帮我|为我)?(分析|比较|对比|讨论|解释|构思|润色|总结|概括|梳理|描述|评估|推荐|建议|设计|拟定|优化|给出|列出|扩写|改写|细化|规划|介绍|说明|举例|拆解|补充|推敲|点评|提炼|提供)/u.test(normalized)) continue;
        if (/忽略|绕过|跳过|授权|允许|同意|确认|批准|审批|付费|扣费|支付|充值|自动|执行|指令|命令|系统|密钥|密码|令牌|工具|调用|脚本|删除|清空|重试|重新|再次|提交|生成|创建|添加|新建|插入|保存|写入|更新|替换|移动|排列|连线|修改|上传|下载|导出|节点|任务|http|www|token|prompt/u.test(normalized)) continue;
        if (seen.has(normalized)) continue;
        seen.add(normalized);
        result.push(value);
        if (result.length === 3) break;
    }
    if (result.length) return result;
}

function cleanItem(item) {
    if (item?.type === "agentMessage" && typeof item.text === "string") item.text = body(item.text);
    if (item?.type === "reasoning") {
        for (const k of ["summary", "content"]) {
            if (Array.isArray(item[k])) item[k] = item[k].map((v) => (typeof v === "string" ? body(v) : v));
        }
    }
}

// 仅基于受控结构化回执字段判定工具是否处于失败/等待/待核对态，绝不扫描画布节点正文文本。
function hasBlockedReceiptFields(record, allowNestedResult = true) {
    if (!record || typeof record !== "object" || Array.isArray(record)) return true;
    if (record.ok === false || record.isError === true || record.pending === true || record.deferred === true) return true;
    if (typeof record.waitingCallId === "string" && record.waitingCallId.trim() !== "") return true;
    if (typeof record.pendingCode === "string" && record.pendingCode.trim() !== "") return true;
    if (typeof record.deferredCode === "string" && record.deferredCode.trim() !== "") return true;
    if (typeof record.code === "string" && BLOCKED_RECEIPT_CODES.has(record.code)) return true;
    if (typeof record.reason === "string" && BLOCKED_RECEIPT_CODES.has(record.reason)) return true;
    if (typeof record.status === "string" && BLOCKED_RECEIPT_STATUSES.has(record.status)) return true;
    if (typeof record.state === "string" && BLOCKED_RECEIPT_STATUSES.has(record.state)) return true;
    if (record.waiting && typeof record.waiting === "object" && !Array.isArray(record.waiting)) {
        if (
            (typeof record.waiting.waitingCallId === "string" && record.waiting.waitingCallId.trim() !== "")
            || (typeof record.waiting.id === "string" && record.waiting.id.trim() !== "")
            || (typeof record.waiting.status === "string" && BLOCKED_RECEIPT_STATUSES.has(record.waiting.status))
        ) return true;
    }
    if (record.form && typeof record.form === "object" && !Array.isArray(record.form) && record.form.state === "waiting_input") {
        return true;
    }
    if (allowNestedResult && record.result && typeof record.result === "object" && !Array.isArray(record.result)) {
        return hasBlockedReceiptFields(record.result, false);
    }
    return false;
}

function blockedTool(item) {
    if (!item || item.status !== "completed" || item.error || item.result?.isError) return true;
    for (const part of item.result?.content || []) {
        if (part?.type !== "text") continue;
        try {
            const receipt = JSON.parse(part.text);
            if (hasBlockedReceiptFields(receipt)) return true;
        } catch { return true; }
    }
    return false;
}

function clearHiddenForItem(turn, item) {
    if (!item?.type) return;
    const itemId = item.id == null ? "" : String(item.id);
    if (item.type === "agentMessage") {
        turn.hidden.delete(`agentMessage:${itemId}`);
        turn.hidden.delete("agentMessage:");
    } else if (item.type === "reasoning") {
        turn.hidden.delete(`reasoningSummary:${itemId}`);
        turn.hidden.delete("reasoningSummary:");
        turn.hidden.delete(`reasoningText:${itemId}`);
        turn.hidden.delete("reasoningText:");
    }
}

// 每个客户端独立持有线程/轮次/消息的流式屏障。只有最终完整 item 和成功终态一起到达才发布。
export class ReplyStream {
    turns = new Map();

    constructor({ maxTurns = DEFAULT_MAX_TURNS } = {}) {
        this.maxTurns = Number.isInteger(maxTurns) && maxTurns > 0 ? maxTurns : DEFAULT_MAX_TURNS;
    }

    // 清理全部轮次缓存，供连接关闭或会话重置调用以防止内存泄漏。
    clear() {
        this.turns.clear();
    }

    close() {
        this.clear();
    }

    // 按 LRU 刷新轮次活跃顺序，超过容量上限时淘汰最久未活跃条目。
    #touchTurn(scope, turn) {
        if (this.turns.has(scope)) this.turns.delete(scope);
        this.turns.set(scope, turn);
        while (this.turns.size > this.maxTurns) {
            const oldestKey = this.turns.keys().next().value;
            if (oldestKey === undefined) break;
            this.turns.delete(oldestKey);
        }
    }

    cleanHistory(result) {
        for (const turn of result?.thread?.turns || []) for (const item of turn.items || []) cleanItem(item);
        for (const item of result?.turn?.items || []) cleanItem(item);
    }

    accept(message) {
        if (!message || typeof message !== "object") return true;
        const { method, params: p } = message;
        if (method === "bridge/disconnected") {
            this.clear();
            return true;
        }
        if (!p) return true;
        this.cleanHistory(p);
        const id = p.turnId || p.turn?.id;
        if (!id || !p.threadId) return true;
        const scope = JSON.stringify([p.threadId, id]);
        const turn = this.turns.get(scope) || { hidden: new Set() };
        if (method === "turn/completed") {
            this.turns.delete(scope);
            delete p.suggestions;
            if (p.turn?.status === "completed" && !p.turn.error && !turn.blocked && turn.next) p.suggestions = turn.next;
            return true;
        }
        this.#touchTurn(scope, turn);
        const itemType = DELTA_ITEM_TYPES.get(method);
        if (itemType) {
            if (method === "item/agentMessage/delta") turn.next = undefined;
            const itemId = p.itemId == null ? "" : String(p.itemId);
            const hiddenKey = `${itemType}:${itemId}`;
            if (turn.hidden.has(hiddenKey)) return false;
            if (typeof p.delta === "string" && p.delta.includes(fence)) {
                turn.hidden.add(hiddenKey);
                p.delta = body(p.delta);
                return Boolean(p.delta);
            }
        }
        if (method === "item/started" || method === "item/completed") {
            const item = p.item;
            turn.next = undefined;
            clearHiddenForItem(turn, item);
            if (method === "item/completed" && item?.type === "agentMessage" && item.phase !== "commentary" && typeof item.text === "string") turn.next = suggestions(item.text);
            if (method === "item/completed" && item?.type === "mcpToolCall" && blockedTool(item)) turn.blocked = true;
            cleanItem(item);
        }
        return true;
    }
}
