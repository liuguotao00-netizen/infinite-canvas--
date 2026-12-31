import { ImagePlus, Images, Laptop, Lightbulb, Maximize2, PlugZap, Video } from "lucide-react";

export const navigationTools = [
    {
        slug: "canvas",
        label: "无限画布",
        icon: Maximize2,
    },
    {
        slug: "image",
        label: "生图工作台",
        icon: ImagePlus,
    },
    {
        slug: "video",
        label: "视频创作台",
        icon: Video,
    },
    {
        slug: "inspiration",
        label: "创作灵感",
        icon: Lightbulb,
    },
    {
        slug: "assets",
        label: "我的素材",
        icon: Images,
    },
    {
        slug: "plugins",
        label: "插件中心",
        icon: PlugZap,
    },
    {
        slug: "bridge",
        label: "本地连接",
        icon: Laptop,
    },
] as const;

export type NavigationToolSlug = (typeof navigationTools)[number]["slug"];