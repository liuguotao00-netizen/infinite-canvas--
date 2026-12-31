import { useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from "react";
import { Loader2 } from "lucide-react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { clampEmotionNumber, EMOTION_PAD_AXES } from "../../lib/emotion-presets";
import { emotionBlendshapes, PORTRAIT_EMOTION_PRESETS, type PortraitEmotionPreset } from "../../media/domain/portrait-emotion";

type EmotionHeadController = {
    applyPreset: (preset: PortraitEmotionPreset) => void;
};

/** 原生 Three.js 加载 `/canvas/models/facecap.glb` 实时驱动 28 路 ARKit Blendshapes 头模预览。 */
export function EmotionHeadPreview({ preset, fallbackUrl }: { preset: PortraitEmotionPreset; fallbackUrl: string }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const hostRef = useRef<HTMLDivElement>(null);
    const controllerRef = useRef<EmotionHeadController | null>(null);
    const initialPresetRef = useRef(preset);
    const [loading, setLoading] = useState(true);
    const [loadFailed, setLoadFailed] = useState(false);

    useEffect(() => {
        controllerRef.current?.applyPreset(preset);
    }, [preset]);

    useEffect(() => {
        const host = hostRef.current;
        if (!host) return;
        let disposed = false;
        let animFrame = 0;
        const teardowns: Array<() => void> = [];
        setLoading(true);
        setLoadFailed(false);

        void (async () => {
            try {
                const [THREE, { GLTFLoader }, { KTX2Loader }, { MeshoptDecoder }] = await Promise.all([
                    import("three"),
                    import("three/examples/jsm/loaders/GLTFLoader.js"),
                    import("three/examples/jsm/loaders/KTX2Loader.js"),
                    import("three/examples/jsm/libs/meshopt_decoder.module.js"),
                ]);
                if (disposed) return;

                const renderer = new THREE.WebGLRenderer({ antialias: true, alpha: false, powerPreference: "high-performance" });
                renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 1.5));
                const scene = new THREE.Scene();
                scene.background = new THREE.Color("#26272a");

                const camera = new THREE.PerspectiveCamera(38, 1, 0.1, 20);
                camera.position.set(0, 0, 4.15);

                scene.add(new THREE.AmbientLight(0xffffff, 0.82));
                const keyLight = new THREE.DirectionalLight(0xffffff, 1.45);
                keyLight.position.set(-2.8, 4, 3);
                scene.add(keyLight);
                const fillLight = new THREE.DirectionalLight(0xc9d0dc, 0.5);
                fillLight.position.set(3, 1, 2);
                scene.add(fillLight);

                const ktx2Loader = new KTX2Loader().setTranscoderPath("/three/basis/").detectSupport(renderer);
                const loader = new GLTFLoader();
                loader.setKTX2Loader(ktx2Loader);
                loader.setMeshoptDecoder(MeshoptDecoder);

                const gltf = await loader.loadAsync("/canvas/models/facecap.glb");
                if (disposed) {
                    ktx2Loader.dispose();
                    renderer.forceContextLoss();
                    renderer.dispose();
                    return;
                }

                const model = gltf.scene.clone(true);
                const morphMeshes: Array<InstanceType<typeof THREE.Mesh>> = [];
                const createdMaterials: Array<InstanceType<typeof THREE.Material>> = [];

                model.traverse((object) => {
                    if (!(object instanceof THREE.Mesh)) return;
                    const material = new THREE.MeshStandardMaterial({
                        color: new THREE.Color("#aaacae"),
                        roughness: 0.9,
                        metalness: 0.01,
                    });
                    createdMaterials.push(material);
                    object.material = material;
                    object.castShadow = false;
                    object.receiveShadow = false;
                    if (object.morphTargetDictionary && object.morphTargetInfluences) {
                        morphMeshes.push(object);
                    }
                });

                const bounds = new THREE.Box3().setFromObject(model);
                const size = bounds.getSize(new THREE.Vector3());
                model.scale.multiplyScalar(2.35 / Math.max(size.y, 0.001));
                const normalizedBounds = new THREE.Box3().setFromObject(model);
                model.position.sub(normalizedBounds.getCenter(new THREE.Vector3()));
                scene.add(model);

                const canvas = renderer.domElement;
                canvas.style.cssText = "width:100%;height:100%;display:block";
                host.appendChild(canvas);

                const renderOnce = () => renderer.render(scene, camera);
                const resize = () => {
                    const width = Math.max(1, host.clientWidth || 1);
                    const height = Math.max(1, host.clientHeight || 1);
                    renderer.setSize(width, height, false);
                    camera.aspect = width / height;
                    camera.updateProjectionMatrix();
                    renderOnce();
                };
                const observer = typeof ResizeObserver !== "undefined" ? new ResizeObserver(resize) : null;
                observer?.observe(host);
                resize();

                const applyPreset = (nextPreset: PortraitEmotionPreset) => {
                    const targets = emotionBlendshapes(nextPreset);
                    const starts = morphMeshes.map((mesh) => [...(mesh.morphTargetInfluences || [])]);
                    const startTime = performance.now();
                    const duration = 220;
                    if (animFrame) cancelAnimationFrame(animFrame);
                    const step = (now: number) => {
                        if (disposed) return;
                        const progress = Math.min(1, (now - startTime) / duration);
                        const eased = 1 - Math.pow(1 - progress, 3);
                        morphMeshes.forEach((mesh, meshIndex) => {
                            const dictionary = mesh.morphTargetDictionary || {};
                            const influences = mesh.morphTargetInfluences || [];
                            Object.entries(dictionary).forEach(([name, index]) => {
                                const target = targets[name as keyof typeof targets] || 0;
                                const from = starts[meshIndex]?.[index] || 0;
                                influences[index] = from + (target - from) * eased;
                            });
                        });
                        renderOnce();
                        if (progress < 1) animFrame = requestAnimationFrame(step);
                    };
                    animFrame = requestAnimationFrame(step);
                };

                controllerRef.current = { applyPreset };
                applyPreset(initialPresetRef.current);
                setLoading(false);

                teardowns.push(() => {
                    if (animFrame) cancelAnimationFrame(animFrame);
                    observer?.disconnect();
                    canvas.remove();
                    model.traverse((object) => {
                        if (object instanceof THREE.Mesh) object.geometry?.dispose();
                    });
                    createdMaterials.forEach((mat) => mat.dispose());
                    ktx2Loader.dispose();
                    if (controllerRef.current) controllerRef.current = null;
                    renderer.forceContextLoss();
                    renderer.dispose();
                });
            } catch {
                if (disposed) return;
                setLoading(false);
                setLoadFailed(true);
            }
        })();

        return () => {
            disposed = true;
            teardowns.forEach((fn) => fn());
        };
    }, []);

    return (
        <div
            className="relative overflow-hidden rounded-xl border"
            style={{ background: "#26272a", borderColor: theme.toolbar.border }}
        >
            <div ref={hostRef} className="size-full" />
            {loadFailed ? (
                <img src={fallbackUrl} alt="人像原图" className="absolute inset-0 size-full object-contain p-2" />
            ) : null}
            {loading ? (
                <div className="pointer-events-none absolute inset-0 flex items-center justify-center gap-1.5 bg-black/35 text-xs text-white/75">
                    <Loader2 className="size-3.5 animate-spin" />
                    <span>加载 3D 头模...</span>
                </div>
            ) : null}
            <div className="pointer-events-none absolute inset-x-0 bottom-0 h-10 bg-gradient-to-t from-black/55 to-transparent" />
            <span className="pointer-events-none absolute bottom-2 left-2.5 text-[11px] font-medium text-white/75">
                实时预览 · {preset.label}
            </span>
        </div>
    );
}

/** 5×5 = 25 格拖拽式情绪坐标盘（激动/平静 × 亲近/疏离，含磁吸缩放、十字引导与键盘方向键）。 */
export function EmotionPad({
    preset,
    onChange,
}: {
    preset: PortraitEmotionPreset;
    onChange: (preset: PortraitEmotionPreset) => void;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const [pointer, setPointer] = useState<{ x: number; y: number } | null>(null);
    const [dragging, setDragging] = useState(false);

    const update = (event: ReactPointerEvent<HTMLDivElement>) => {
        const rect = event.currentTarget.getBoundingClientRect();
        const x = clampEmotionNumber(((event.clientX - rect.left) / Math.max(1, rect.width)) * 5 - 0.5, 0, 4);
        const y = clampEmotionNumber(((event.clientY - rect.top) / Math.max(1, rect.height)) * 5 - 0.5, 0, 4);
        setPointer({ x, y });
        const next = PORTRAIT_EMOTION_PRESETS[Math.round(y) * 5 + Math.round(x)];
        if (next && next.id !== preset.id) onChange(next);
    };

    const selectedColumn = 2 - preset.intimacy;
    const selectedRow = 2 - preset.arousal;

    return (
        <div
            className="relative rounded-xl border px-6 pb-6 pt-6"
            style={{ background: theme.toolbar.itemHover, borderColor: theme.toolbar.border }}
        >
            <span className="pointer-events-none absolute inset-x-0 top-1.5 text-center text-[10px]" style={{ color: theme.node.muted }}>
                {EMOTION_PAD_AXES.top}
            </span>
            <span className="pointer-events-none absolute inset-x-0 bottom-1.5 text-center text-[10px]" style={{ color: theme.node.muted }}>
                {EMOTION_PAD_AXES.bottom}
            </span>
            <span
                className="pointer-events-none absolute left-1 top-1/2 -translate-y-1/2 text-[10px] [writing-mode:vertical-rl]"
                style={{ color: theme.node.muted }}
            >
                {EMOTION_PAD_AXES.left}
            </span>
            <span
                className="pointer-events-none absolute right-1 top-1/2 -translate-y-1/2 text-[10px] [writing-mode:vertical-rl]"
                style={{ color: theme.node.muted }}
            >
                {EMOTION_PAD_AXES.right}
            </span>
            <div
                role="slider"
                aria-label="情绪强度"
                aria-valuetext={preset.label}
                tabIndex={0}
                className="relative grid size-full touch-none cursor-crosshair grid-cols-5 grid-rows-5 outline-none"
                onPointerDown={(event) => {
                    event.preventDefault();
                    event.currentTarget.setPointerCapture(event.pointerId);
                    setDragging(true);
                    update(event);
                }}
                onPointerMove={(event) => {
                    if (dragging) update(event);
                }}
                onPointerUp={(event) => {
                    setDragging(false);
                    setPointer(null);
                    if (event.currentTarget.hasPointerCapture(event.pointerId)) {
                        event.currentTarget.releasePointerCapture(event.pointerId);
                    }
                }}
                onPointerCancel={() => {
                    setDragging(false);
                    setPointer(null);
                }}
                onKeyDown={(event) => {
                    const column = clampEmotionNumber(selectedColumn + (event.key === "ArrowRight" ? 1 : event.key === "ArrowLeft" ? -1 : 0), 0, 4);
                    const row = clampEmotionNumber(selectedRow + (event.key === "ArrowDown" ? 1 : event.key === "ArrowUp" ? -1 : 0), 0, 4);
                    if (column !== selectedColumn || row !== selectedRow) {
                        event.preventDefault();
                        const next = PORTRAIT_EMOTION_PRESETS[row * 5 + column];
                        if (next) onChange(next);
                    }
                }}
            >
                {PORTRAIT_EMOTION_PRESETS.map((item, index) => {
                    const column = index % 5;
                    const row = Math.floor(index / 5);
                    const active = item.id === preset.id;
                    const onPath = !dragging && (column === selectedColumn || row === selectedRow);
                    const distance = pointer ? Math.hypot(pointer.x - column, pointer.y - row) : 4;
                    const proximity = dragging ? Math.max(0, 1 - distance / 1.7) : 0;
                    const scale = active ? 1.6 : 1 + proximity * 0.42;
                    return (
                        <button
                            key={item.id}
                            type="button"
                            aria-label={item.label}
                            title={item.label}
                            className="relative m-auto grid size-7 place-items-center rounded-full outline-none"
                            onClick={() => onChange(item)}
                        >
                            <span
                                className={`block rounded-full transition-transform duration-150 ${
                                    active ? "size-3 border-2 bg-transparent" : "size-2 bg-current"
                                }`}
                                style={{
                                    transform: `scale(${scale})`,
                                    opacity: active ? 1 : onPath ? 0.85 : 0.42 + proximity * 0.45,
                                    color: active || onPath ? theme.node.activeStroke : theme.node.muted,
                                    borderColor: theme.node.activeStroke,
                                    boxShadow: active
                                        ? `0 0 0 4px color-mix(in srgb, ${theme.node.activeStroke} 18%, transparent)`
                                        : undefined,
                                }}
                            />
                        </button>
                    );
                })}
                {dragging && pointer ? (
                    <span
                        className="pointer-events-none absolute size-8 -translate-x-1/2 -translate-y-1/2 rounded-full border"
                        style={{
                            left: `${10 + pointer.x * 20}%`,
                            top: `${10 + pointer.y * 20}%`,
                            borderColor: theme.node.activeStroke,
                            opacity: 0.7,
                        }}
                    />
                ) : null}
            </div>
        </div>
    );
}
