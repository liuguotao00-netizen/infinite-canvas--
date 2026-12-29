import { describe, expect, test } from "vitest";

import {
    APERTURES,
    CAMERA_PROFILES,
    DEFAULT_CAMERA_CONTROL,
    FOCAL_LENGTHS,
    LENS_PROFILES,
    applyCameraPrompt,
    buildCameraPrompt,
    normalizeCameraControl,
} from "./canvas-camera";

describe("canvas-camera 单源归一化与提示词编译", () => {
    test("normalizeCameraControl 对缺省与非法枚举安全回退默认值并保留合法字段", () => {
        expect(normalizeCameraControl(undefined)).toEqual(DEFAULT_CAMERA_CONTROL);
        expect(normalizeCameraControl(null)).toEqual(DEFAULT_CAMERA_CONTROL);

        expect(
            normalizeCameraControl({
                enabled: true,
                camera: "removed_camera_id",
                lens: LENS_PROFILES[1].id,
                focalLength: 999,
                aperture: 1.4,
            }),
        ).toEqual({
            enabled: true,
            camera: DEFAULT_CAMERA_CONTROL.camera,
            lens: LENS_PROFILES[1].id,
            focalLength: DEFAULT_CAMERA_CONTROL.focalLength,
            aperture: 1.4,
        });

        expect(
            normalizeCameraControl({
                enabled: false,
                camera: CAMERA_PROFILES[2].id,
                lens: LENS_PROFILES[3].id,
                focalLength: FOCAL_LENGTHS[0],
                aperture: APERTURES[APERTURES.length - 1],
            }),
        ).toEqual({
            enabled: false,
            camera: CAMERA_PROFILES[2].id,
            lens: LENS_PROFILES[3].id,
            focalLength: FOCAL_LENGTHS[0],
            aperture: APERTURES[APERTURES.length - 1],
        });
    });

    test("buildCameraPrompt 对非法枚举自动归一化而非抛错崩溃", () => {
        const prompt = buildCameraPrompt({
            camera: "unknown_body",
            lens: "unknown_lens",
            focalLength: 777,
            aperture: 99,
        });
        expect(prompt).toContain(CAMERA_PROFILES[0].shortTag);
        expect(prompt).toContain(LENS_PROFILES[0].shortTag);
        expect(prompt).toContain(`focal: ${DEFAULT_CAMERA_CONTROL.focalLength}mm`);
        expect(prompt).toContain(`aperture: f/${DEFAULT_CAMERA_CONTROL.aperture}`);
    });

    test("applyCameraPrompt 仅在 enabled 为 true 时拼接摄影提示词，并安全处理非法枚举", () => {
        expect(applyCameraPrompt("一只猫")).toBe("一只猫");
        expect(applyCameraPrompt("一只猫", { ...DEFAULT_CAMERA_CONTROL, enabled: false })).toBe("一只猫");

        const applied = applyCameraPrompt("一只猫", {
            enabled: true,
            camera: "invalid_camera",
            lens: LENS_PROFILES[0].id,
            focalLength: 85,
            aperture: 2,
        });
        expect(applied.startsWith("一只猫, ")).toBe(true);
        expect(applied).toContain("focal: 85mm");
        expect(applied).toContain("aperture: f/2");

        const emptyPromptApplied = applyCameraPrompt("", { ...DEFAULT_CAMERA_CONTROL, enabled: true });
        expect(emptyPromptApplied.startsWith(", ")).toBe(false);
        expect(emptyPromptApplied).toContain(CAMERA_PROFILES[0].shortTag);
    });
});
