import {
    Activity,
    BarChart3,
    Bell,
    BookOpen,
    Bot,
    ClipboardCheck,
    CloudCog,
    Database,
    FileSearch,
    FileText,
    GitBranch,
    Globe,
    HardDrive,
    Image as ImageIcon,
    KeyRound,
    LayoutDashboard,
    LayoutGrid,
    Library,
    Network,
    PersonStanding,
    Plug,
    Server,
    Settings,
    Shield,
    ShieldCheck,
    ShoppingBag,
    TrendingUp,
    User,
    Users,
    Wrench,
    Zap,
    type LucideIcon,
} from "lucide-react";

const ADMIN_LOGICAL_MODELS_PATH = "/admin/logical-models";

/** 管理后台侧栏菜单项定义（唯一权威菜单配置，由 AdminLayout 与单测共同消费）。 */
type AdminMenuItem = {
    key: string;
    label: string;
    title: string;
    icon: LucideIcon;
};

/** 管理后台侧栏菜单分组定义。 */
export type AdminMenuGroup = {
    key: string;
    label: string;
    icon: LucideIcon;
    children: AdminMenuItem[];
};

// 分组：运营监控 / 用户与运营 / 存储管理 / 模型与渠道 / Agent 配置 / 创作与扩展 / 登录管理。
export const ADMIN_MENU_GROUPS: AdminMenuGroup[] = [
    {
        key: "ops-monitor",
        label: "运营监控",
        icon: BarChart3,
        children: [
            { key: "/admin", label: "运行总览", icon: BarChart3, title: "运行总览" },
            { key: "/admin/model-performance", label: "模型性能", icon: Activity, title: "模型性能" },
            { key: "/admin/logs", label: "请求明细", icon: ClipboardCheck, title: "请求明细" },
            { key: "/admin/security-logs", label: "登录日志", icon: ShieldCheck, title: "登录日志" },
        ],
    },
    {
        key: "user-ops",
        label: "用户与运营",
        icon: Users,
        children: [
            { key: "/admin/users", label: "用户管理", icon: User, title: "用户管理" },
            { key: "/admin/user-groups", label: "用户分组", icon: Users, title: "用户分组" },
            { key: "/admin/announcements", label: "常驻通知", icon: Bell, title: "常驻通知" },
            { key: "/admin/home-banners", label: "首页走马灯", icon: ImageIcon, title: "首页走马灯" },
            { key: "/admin/credit-operations", label: "算力运营", icon: TrendingUp, title: "算力运营" },
            { key: "/admin/payments", label: "支付与充值", icon: ShoppingBag, title: "支付与充值" },
            { key: "/admin/redeem-codes", label: "兑换码", icon: KeyRound, title: "兑换码" },
        ],
    },
    {
        key: "storage",
        label: "存储管理",
        icon: Database,
        children: [
            { key: "/admin/storage-settings", label: "存储服务", icon: Database, title: "存储服务" },
            { key: "/admin/user-storage", label: "用户存储", icon: Server, title: "用户存储" },
            { key: "/admin/storage-resources", label: "存储资源", icon: HardDrive, title: "存储资源" },
            { key: "/admin/runtime-policy", label: "运行时配额", icon: LayoutDashboard, title: "运行时配额" },
            { key: "/admin/offload-jobs", label: "补传队列", icon: CloudCog, title: "补传队列" },
        ],
    },
    {
        key: "model-channel",
        label: "模型与渠道",
        icon: Plug,
        children: [
            { key: "/admin/channels", label: "渠道管理", icon: Plug, title: "渠道管理" },
            { key: "/admin/models", label: "模型管理", icon: Zap, title: "模型管理" },
            { key: "/admin/logical-models", label: "前台模型", icon: GitBranch, title: "前台模型" },
            { key: "/admin/gateway-policy", label: "调度与安全策略", icon: Shield, title: "调度与安全策略" },
            { key: "/admin/plugins", label: "插件管理", icon: Network, title: "插件管理" },
            { key: "/admin/request-protocols", label: "请求协议", icon: Plug, title: "请求协议" },
        ],
    },
    {
        key: "agent-config",
        label: "Agent 配置",
        icon: Bot,
        children: [
            { key: "/admin/agent/tools", label: "工具调用", icon: Wrench, title: "Agent 工具调用配置" },
            { key: "/admin/agent/skills", label: "技能管理", icon: LayoutGrid, title: "技能管理" },
            { key: "/admin/agent/knowledge", label: "知识库管理", icon: Library, title: "知识库管理" },
            { key: "/admin/agent/memory", label: "记忆管理", icon: BookOpen, title: "记忆管理" },
        ],
    },
    {
        key: "creative",
        label: "创作与扩展",
        icon: LayoutGrid,
        children: [
            { key: "/admin/public", label: "公开配置", icon: Globe, title: "公开配置" },
            { key: "/admin/prompts", label: "提示词模板", icon: FileText, title: "提示词模板" },
            { key: "/admin/pose-library", label: "姿势参考库", icon: PersonStanding, title: "姿势参考库" },
            { key: "/admin/workflows", label: "工作流管理", icon: GitBranch, title: "工作流管理" },
            { key: "/admin/assets", label: "素材库", icon: LayoutGrid, title: "素材库" },
        ],
    },
    {
        key: "system",
        label: "登录管理",
        icon: Settings,
        children: [
            { key: "/admin/settings", label: "登录与注册", icon: Settings, title: "登录与注册" },
            { key: "/admin/features", label: "功能开放", icon: ShieldCheck, title: "功能开放" },
            { key: "/admin/audit-events", label: "审计日志", icon: FileSearch, title: "审计日志" },
        ],
    },
];

/** 是否为前台模型管理路由（含子路径）。 */
export function isAdminLogicalModelsPath(pathname: string) {
    return pathname === ADMIN_LOGICAL_MODELS_PATH || pathname.startsWith(`${ADMIN_LOGICAL_MODELS_PATH}/`);
}

/** 按前台模型开关过滤侧栏菜单：关闭时隐藏前台模型入口。 */
export function filterAdminMenuGroups<T extends { key: string; children: Array<{ key: string }> }>(groups: T[], frontendModelsEnabled: boolean): T[] {
    if (frontendModelsEnabled) return groups;
    return groups
        .map((group) => ({ ...group, children: group.children.filter((item) => item.key !== ADMIN_LOGICAL_MODELS_PATH) }))
        .filter((group) => group.children.length > 0) as T[];
}
