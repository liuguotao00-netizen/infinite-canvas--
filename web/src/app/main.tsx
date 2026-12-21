import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { RouterProvider } from "react-router";

import "antd/dist/reset.css";
import "@/app/globals.css";
import { bindAccountSession, createClientRuntime } from "@/features/runtime";
import { ClientRuntimeProvider, installClientRuntime } from "@/shared/runtime-bridge";
import { ACCOUNT_LOCAL_EXPORT_EVENT } from "@/shared/lib/storage-events";
import { useAssetStore } from "@/features/asset-state";
import { useCanvasStore } from "@/features/canvas";
import "@/features/assets";
import "@/features/canvas";
import { registerBuiltinPlugins } from "@/features/plugins";
import { router } from "@/app/router";

const clientRuntime = createClientRuntime();
installClientRuntime(clientRuntime.ports);
bindAccountSession(clientRuntime.sync);

window.addEventListener(ACCOUNT_LOCAL_EXPORT_EVENT, () => {
    const payload = {
        exportedAt: new Date().toISOString(),
        canvasProjects: useCanvasStore.getState().projects,
        assets: useAssetStore.getState().assets,
    };
    const blob = new Blob([JSON.stringify(payload, null, 2)], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = url;
    link.download = "mfncanvas-account-local-backup.json";
    link.click();
    URL.revokeObjectURL(url);
});

// 内置插件显式注册且只调用一次（幂等），不依赖副作用导入顺序。
registerBuiltinPlugins();

const root = document.getElementById("root");
if (!root) {
    throw new Error("Root element #root not found");
}

createRoot(root).render(
    <StrictMode>
        <ClientRuntimeProvider runtime={clientRuntime.ports}>
            <RouterProvider router={router} />
        </ClientRuntimeProvider>
    </StrictMode>,
);
