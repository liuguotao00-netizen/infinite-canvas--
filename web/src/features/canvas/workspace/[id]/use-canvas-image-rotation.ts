import { useCallback, useEffect, useRef, useState, type Dispatch, type SetStateAction } from "react";
import { App } from "antd";

import { canRotateCanvasImage, commitCanvasImageRotation, imageRotationSourceKey, type ImageRotationDirection } from "@/features/canvas/lib/canvas-image-rotation";
import { getActiveUserScope } from "@/shared/lib/user-scope";
import { prepareCanvasImageRotation } from "@/features/canvas/services/canvas-image-rotation";
import type { CanvasNodeData } from "@/shared/types/canvas";

export function useCanvasImageRotation({
    projectId,
    nodesRef,
    setNodes,
}: {
    projectId: string;
    nodesRef: { current: CanvasNodeData[] };
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
}) {
    const { message } = App.useApp();
    const [rotatingNodeId, setRotatingNodeId] = useState<string | null>(null);
    const busyRef = useRef(false);
    const lifetimeRef = useRef(0);
    useEffect(() => {
        lifetimeRef.current += 1;
        return () => {
            lifetimeRef.current += 1;
        };
    }, [projectId]);

    const rotateImageNode = useCallback(
        async (nodeId: string, direction: ImageRotationDirection) => {
            const node = nodesRef.current.find((candidate) => candidate.id === nodeId);
            if (!node || !canRotateCanvasImage(node) || busyRef.current) return;
            busyRef.current = true;
            setRotatingNodeId(nodeId);
            const lifetime = lifetimeRef.current;
            const scope = getActiveUserScope();
            const sourceKey = imageRotationSourceKey(node);
            const valid = () => lifetime === lifetimeRef.current && scope === getActiveUserScope();
            const hide = message.loading("正在旋转图片...", 0);
            try {
                const result = await prepareCanvasImageRotation(node, direction, valid);
                if (!result || !valid()) return;
                const latest = nodesRef.current.find((candidate) => candidate.id === nodeId);
                if (!latest || !canRotateCanvasImage(latest) || imageRotationSourceKey(latest) !== sourceKey) {
                    message.info("图片已变化，请重新旋转");
                    return;
                }
                const committed = commitCanvasImageRotation(nodesRef.current, nodeId, sourceKey, result.rotation);
                setNodes(committed);
                if (result.pendingRemoteUpload) message.warning("图片已旋转并保存在本机，联网后会继续上传");
                else message.success(direction === 0 ? "已恢复原方向" : "图片已旋转");
            } catch (error) {
                if (valid()) message.error(error instanceof Error ? error.message : "图片旋转失败");
            } finally {
                hide();
                busyRef.current = false;
                setRotatingNodeId(null);
            }
        },
        [message, nodesRef, projectId, setNodes],
    );
    return { rotateImageNode, rotatingNodeId };
}
