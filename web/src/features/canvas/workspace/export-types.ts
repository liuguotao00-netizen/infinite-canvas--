import type { CanvasProject } from "@/features/canvas";

export type CanvasExportFile = {
    app: "mfncanvas";
    version: 3;
    exportedAt: string;
    projects: CanvasProjectExportItem[];
};

type CanvasProjectExportItem = {
    project: CanvasProject;
    files: CanvasExportAsset[];
};

export type CanvasExportAsset = {
    storageKey: string;
    path: string;
    mimeType: string;
    bytes: number;
};
