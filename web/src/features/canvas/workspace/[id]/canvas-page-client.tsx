"use client";

import { useEffect, useState } from "react";

import CanvasClientPage from "./canvas-client-page";

/** 画布仅浏览器渲染，避免 SSR 阶段访问 IndexedDB / 窗口 API。Next 16 路由 page 不宜使用 dynamic({ ssr: false })。 */
export default function CanvasPageClient() {
    const [mounted, setMounted] = useState(false);
    useEffect(() => {
        setMounted(true);
    }, []);
    if (!mounted) return null;
    return <CanvasClientPage />;
}