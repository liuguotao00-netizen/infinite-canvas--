import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from "react";

import { nextCanvasOverlayZIndex } from "@/features/canvas/lib/canvas-overlay-layout";

type OverlayLayerContextValue = {
    zIndexById: Record<string, number>;
    activate: (id: string) => void;
};

const OverlayLayerContext = createContext<OverlayLayerContextValue | null>(null);

export function CanvasOverlayLayerProvider({ children }: { children: ReactNode }) {
    const [zIndexById, setZIndexById] = useState<Record<string, number>>({});
    const activate = useCallback((id: string) => {
        setZIndexById((current) => ({ ...current, [id]: nextCanvasOverlayZIndex() }));
    }, []);
    const value = useMemo(() => ({ zIndexById, activate }), [activate, zIndexById]);
    return <OverlayLayerContext value={value}>{children}</OverlayLayerContext>;
}

export function useCanvasOverlayLayer(id: string) {
    const context = useContext(OverlayLayerContext);
    const activate = useCallback(() => context?.activate(id), [context, id]);
    return {
        zIndex: context?.zIndexById[id] ?? 70,
        activate,
    };
}
