import { apiGet, compactApiParams } from "@/services/api/request";

export type Prompt = {
    id: string;
    title: string;
    coverUrl: string;
    prompt: string;
    tags: string[];
    category: string;
    githubUrl: string;
    preview: string;
    createdAt: string;
    updatedAt: string;
};

export type PromptCategory = {
    category: string;
    name: string;
    parentId: string;
    level: number;
    sortOrder: number;
    updatedAt?: string;
};

export const ALL_PROMPTS_OPTION = "全部";
export const MAX_PROMPT_CATEGORY_LEVEL = 3;

export type PromptListResponse = {
    items: Prompt[];
    tags: string[];
    categories: PromptCategory[];
    total: number;
};

export type PromptCategoryOption = {
    value: string;
    label: string;
    depth: number;
    level: number;
};

export type PromptCategoryTreeNode = {
    key: string;
    title: string;
    level: number;
    children?: PromptCategoryTreeNode[];
};

export async function fetchPrompts({ keyword = "", tag = [], category = ALL_PROMPTS_OPTION, page, pageSize }: { keyword?: string; tag?: string[]; category?: string; page?: number; pageSize?: number } = {}) {
    return apiGet<PromptListResponse>(
        "/api/prompts",
        compactApiParams({
            ...(keyword ? { keyword } : {}),
            ...(tag.length ? { tag } : {}),
            ...(category !== ALL_PROMPTS_OPTION ? { category } : {}),
            ...(page ? { page } : {}),
            ...(pageSize ? { pageSize } : {}),
        }),
    );
}

export function formatPromptDate(value: string) {
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? "" : new Intl.DateTimeFormat("zh-CN", { year: "numeric", month: "2-digit", day: "2-digit" }).format(date);
}

function groupPromptCategoriesByParent(categories: PromptCategory[], maxLevel = MAX_PROMPT_CATEGORY_LEVEL) {
    const byParent = new Map<string, PromptCategory[]>();
    categories.forEach((item) => {
        if (item.level > maxLevel) return;
        const key = item.parentId || "";
        const list = byParent.get(key) || [];
        list.push(item);
        byParent.set(key, list);
    });
    return byParent;
}

/** 扁平树序（含 depth），用于侧栏与筛选标签。 */
export function buildPromptCategoryTree(categories: PromptCategory[], maxLevel = MAX_PROMPT_CATEGORY_LEVEL) {
    const byParent = groupPromptCategoriesByParent(categories, maxLevel);
    const walk = (parentId: string, depth: number): Array<PromptCategory & { depth: number }> =>
        (byParent.get(parentId) || []).flatMap((item) => [{ ...item, depth }, ...walk(item.category, depth + 1)]);
    return walk("", 0);
}

export function toPromptCategoryOptions(categories: PromptCategory[], options?: { includeAll?: boolean }): PromptCategoryOption[] {
    const items = buildPromptCategoryTree(categories).map((item) => ({
        value: item.category,
        label: item.name,
        depth: item.depth,
        level: item.level,
    }));
    if (options?.includeAll === false) return items;
    return [{ value: ALL_PROMPTS_OPTION, label: ALL_PROMPTS_OPTION, depth: 0, level: 0 }, ...items];
}

export function promptCategorySelectOptions(categories: PromptCategory[], options?: { includeEmpty?: boolean; emptyLabel?: string; maxLevel?: number }) {
    const maxLevel = options?.maxLevel ?? MAX_PROMPT_CATEGORY_LEVEL;
    const mapped = buildPromptCategoryTree(categories, maxLevel).map((item) => ({
        label: `${"— ".repeat(Math.max(0, item.depth))}${item.name}`,
        value: item.category,
        level: item.level,
        parentId: item.parentId,
    }));
    if (options?.includeEmpty) {
        return [{ label: options.emptyLabel || "全部分类", value: "" }, ...mapped];
    }
    return mapped;
}

/** Ant Design Tree 数据结构。 */
export function buildPromptCategoryTreeNodes(categories: PromptCategory[], maxLevel = MAX_PROMPT_CATEGORY_LEVEL): PromptCategoryTreeNode[] {
    const byParent = groupPromptCategoriesByParent(categories, maxLevel);
    const walk = (parentId: string): PromptCategoryTreeNode[] =>
        (byParent.get(parentId) || []).map((item) => ({
            key: item.category,
            title: item.name,
            level: item.level,
            children: walk(item.category),
        }));
    return walk("");
}
