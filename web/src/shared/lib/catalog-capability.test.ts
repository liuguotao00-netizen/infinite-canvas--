import { describe, expect, test } from "vitest";

import type { CatalogVideoCapability } from "@/shared/types/model-contracts";
import { videoContractSupportsFrameReferences, videoInputRoleDisplayLabel, videoOperationDisplayLabel, videoOperationInputSupport } from "./catalog-capability";

describe("catalog-capability video contract helpers", () => {
    test("优先按 modeLimits.inputRoles 判断首尾帧", () => {
        const video: CatalogVideoCapability = {
            operations: ["image_to_video"],
            modeLimits: { image_to_video: { maxImages: 2, inputRoles: ["first_frame", "last_frame"] } },
        };
        expect(videoContractSupportsFrameReferences(video)).toBe(true);
        expect(videoContractSupportsFrameReferences({ operations: ["text_to_video"], modeLimits: { text_to_video: { maxImages: 0, inputRoles: [] } } })).toBe(false);
    });

    test("没有 modeLimits 时按图生/全能参考操作推断首尾帧", () => {
        expect(videoContractSupportsFrameReferences({ operations: ["text_to_video", "image_to_video", "reference_to_video"] })).toBe(true);
        expect(videoContractSupportsFrameReferences({ operations: ["text_to_video"] })).toBe(false);
        expect(videoContractSupportsFrameReferences(null)).toBe(false);
    });

    test("模式与输入角色有中文合同展示名", () => {
        expect(videoOperationDisplayLabel("reference_to_video")).toBe("全能参考");
        expect(videoOperationDisplayLabel("image_to_video")).toBe("图生视频");
        expect(videoInputRoleDisplayLabel("first_frame")).toBe("首帧");
        expect(videoInputRoleDisplayLabel("last_frame")).toBe("尾帧");
        expect(videoInputRoleDisplayLabel("unknown_role")).toBe("unknown_role");
    });

    test("不同模式只开放对应输入", () => {
        const happywan: CatalogVideoCapability = { operations: ["text_to_video", "image_to_video", "reference_to_video"] };
        expect(videoOperationInputSupport(happywan, "text_to_video")).toEqual({ frames: false, images: false, videos: false, audios: false, roles: [] });
        expect(videoOperationInputSupport(happywan, "image_to_video")).toEqual({ frames: true, images: false, videos: false, audios: false, roles: [] });
        expect(videoOperationInputSupport(happywan, "reference_to_video")).toEqual({ frames: false, images: true, videos: true, audios: true, roles: [] });

        const kling: CatalogVideoCapability = {
            operations: ["reference_to_video"],
            modeLimits: { reference_to_video: { maxImages: 10, inputRoles: ["first_frame", "last_frame", "refer_image", "feature_video", "reference_audio"] } },
        };
        expect(videoOperationInputSupport(kling, "reference_to_video")).toEqual({ frames: true, images: true, videos: true, audios: true, roles: ["first_frame", "last_frame", "refer_image", "feature_video", "reference_audio"] });
    });
});
