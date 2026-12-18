import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { RouterProvider } from "react-router";

import "antd/dist/reset.css";
import "@/app/globals.css";
import "@/stores/use-asset-store";
import "@/stores/use-canvas-store";
import "@/stores/use-plugin-store";
import { router } from "@/router";

const root = document.getElementById("root");
if (!root) {
    throw new Error("Root element #root not found");
}

createRoot(root).render(
    <StrictMode>
        <RouterProvider router={router} />
    </StrictMode>,
);
