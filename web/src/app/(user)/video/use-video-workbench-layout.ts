"use client";

import { useCallback, useEffect, useState } from "react";

import type { WorkbenchLayout } from "@/services/generation-history/video-workbench-types";
import { WORKBENCH_LAYOUT_KEY } from "@/services/generation-history/video-history";

/** 视频工作台布局偏好（side / bottom），写入 localStorage。 */
export function useVideoWorkbenchLayout() {
    const [workbenchLayout, setWorkbenchLayoutState] = useState<WorkbenchLayout>("side");

    useEffect(() => {
        try {
            const storedLayout = window.localStorage?.getItem(WORKBENCH_LAYOUT_KEY);
            if (storedLayout === "side" || storedLayout === "bottom") setWorkbenchLayoutState(storedLayout);
        } catch {
            // Keep the default layout when localStorage is unavailable.
        }
    }, []);

    const setWorkbenchLayout = useCallback((layout: WorkbenchLayout) => {
        setWorkbenchLayoutState(layout);
        try {
            window.localStorage?.setItem(WORKBENCH_LAYOUT_KEY, layout);
        } catch {
            // Keep the in-memory layout when localStorage is unavailable.
        }
    }, []);

    return { workbenchLayout, setWorkbenchLayout };
}
