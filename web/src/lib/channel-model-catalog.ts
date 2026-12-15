import type { CatalogCapabilityConfig } from "@/lib/catalog-capability";
import type { ChannelModelCatalogItem } from "@/services/api/channel-models";
import type { CatalogModelCost, LocalModelChannel, ModelCapability } from "@/stores/use-config-store";

export type { ChannelModelCatalogItem };

export type ChannelModelCatalogOption = { value: string; label?: string };

const capabilityValues: ModelCapability[] = ["text", "image", "video", "audio"];

export function sanitizeChannelModelCatalogItem(value: unknown): ChannelModelCatalogItem | null {
    if (!value || typeof value !== "object") return null;
    const record = value as Record<string, unknown>;
    const id = stringValue(record.id);
    if (!id) return null;
    const modelType = stringValue(record.modelType).toLowerCase();
    const defaultParameters = objectValue(record.defaultParameters);
    const options = objectValue(record.options);
    const normalizedDefaults = defaultParameters
        ? {
              ...(stringValue(defaultParameters.aspectRatio) ? { aspectRatio: stringValue(defaultParameters.aspectRatio) } : {}),
              ...(stringValue(defaultParameters.durationSeconds) ? { durationSeconds: stringValue(defaultParameters.durationSeconds) } : {}),
              ...(stringValue(defaultParameters.resolution) ? { resolution: stringValue(defaultParameters.resolution) } : {}),
          }
        : undefined;
    const normalizedOptions = options
        ? {
              ...(catalogOptions(options.aspectRatio).length ? { aspectRatio: catalogOptions(options.aspectRatio) } : {}),
              ...(catalogOptions(options.durationSeconds).length ? { durationSeconds: catalogOptions(options.durationSeconds) } : {}),
              ...(catalogOptions(options.resolution).length ? { resolution: catalogOptions(options.resolution) } : {}),
          }
        : undefined;
    return compactCatalogItem({
        id,
        displayName: stringValue(record.displayName),
        modelType: capabilityValues.includes(modelType as ModelCapability) ? modelType : undefined,
        supportedEndpointTypes: stringArray(record.supportedEndpointTypes),
        defaultParameters: normalizedDefaults,
        options: normalizedOptions,
        supportsImages: typeof record.supportsImages === "boolean" ? record.supportsImages : undefined,
        minImages: nonNegativeInteger(record.minImages),
        maxImages: nonNegativeInteger(record.maxImages),
    });
}

/** 拉取目录后合并 modelCosts（不写 protocol；capability 来自 modelType）。 */
export function mergeFetchedChannelModelCosts(channel: Pick<LocalModelChannel, "modelCosts">, catalog: ChannelModelCatalogItem[]): CatalogModelCost[] {
    const existingByModel = new Map((channel.modelCosts || []).map((cost) => [cost.model, { ...cost }]));
    const next: CatalogModelCost[] = [];
    for (const item of catalog) {
        const existing = existingByModel.get(item.id);
        const inferredCapability = catalogCapabilityFromItem(item);
        if (existing) {
            const capability = inferredCapability || existing.capability || "";
            const protocol = existing.protocol || "";
            const capabilityChanged = capability !== existing.capability;
            const patchCapabilityConfig =
                protocol &&
                hasCatalogCapabilityConfig(item) &&
                (capability === "image" || (capability === "video" && (capabilityChanged || !videoProfile(existing.capabilityConfig))));
            const capabilityConfig = patchCapabilityConfig
                ? catalogCapabilityConfigPatch(item, capability, existing.capabilityConfig, capabilityChanged)
                : capabilityChanged
                  ? undefined
                  : existing.capabilityConfig;
            next.push({
                ...existing,
                ...(item.displayName ? { displayName: item.displayName } : {}),
                ...(capability ? { capability } : {}),
                ...(patchCapabilityConfig || capabilityChanged ? { capabilityConfig } : {}),
            });
            continue;
        }
        const capability = inferredCapability;
        if (!capability) continue;
        next.push({
            model: item.id,
            capability,
            protocol: "",
            ...(item.displayName ? { displayName: item.displayName } : {}),
        });
    }
    return next;
}

export function mergeFetchedLocalChannelCatalog(channel: LocalModelChannel, catalog: ChannelModelCatalogItem[]): LocalModelChannel {
    const modelCosts = mergeFetchedChannelModelCosts(channel, catalog);
    const costByModel = new Map(modelCosts.map((cost) => [cost.model, cost]));
    const models = channel.models?.length ? channel.models : catalog.map((item) => item.id).filter(Boolean);
    const alignedCosts = models.map((model) => costByModel.get(model) || { model, capability: "", protocol: "" });
    return { ...channel, models, modelCosts: alignedCosts };
}

function catalogCapabilityFromItem(item: ChannelModelCatalogItem): ModelCapability | "" {
    const normalized = (item.modelType || "").trim().toLowerCase();
    return capabilityValues.includes(normalized as ModelCapability) ? (normalized as ModelCapability) : "";
}

function hasCatalogCapabilityConfig(item: ChannelModelCatalogItem) {
    return Boolean(item.defaultParameters || item.options || item.supportsImages !== undefined || item.minImages !== undefined || item.maxImages !== undefined);
}

function videoProfile(config: Record<string, unknown> | undefined) {
    const video = config?.video;
    return video && typeof video === "object" ? (video as Record<string, unknown>) : null;
}

function catalogCapabilityConfigPatch(
    item: ChannelModelCatalogItem,
    capability: string,
    existing: Record<string, unknown> | undefined,
    capabilityChanged: boolean,
): Record<string, unknown> | undefined {
    if (capability === "image") {
        const base = structuredClone(existing || { version: 1, image: { references: { maxImages: 9 } } });
        const image = (base.image && typeof base.image === "object" ? base.image : { references: {} }) as Record<string, unknown>;
        const references = (image.references && typeof image.references === "object" ? image.references : {}) as Record<string, number>;
        if (item.supportsImages === false) references.maxImages = 0;
        else if (item.maxImages !== undefined) references.maxImages = item.maxImages;
        image.references = references;
        base.image = image;
        return base;
    }
    if (capability !== "video") return existing;
    const base = structuredClone(existing || { version: 1, video: { references: { minImages: 0, maxImages: 9 }, operations: ["text_to_video"], defaultOperation: "text_to_video", ratios: [], resolutions: [] } });
    const video = videoProfile(base) || { references: { minImages: 0, maxImages: 9 } };
    if (capabilityChanged) {
        video.resolutions = [];
        video.defaultResolution = "";
    }
    const durations = uniqueNumbers(optionValues(item.options?.durationSeconds));
    const defaultDuration = positiveNumber(item.defaultParameters?.durationSeconds);
    if (durations.length) {
        video.duration = { selection: "enum", values: durations, default: durations.includes(defaultDuration) ? defaultDuration : durations[0]! };
    } else if (defaultDuration > 0) {
        video.duration = { selection: "enum", values: [defaultDuration], default: defaultDuration };
    }
    const ratios = optionValues(item.options?.aspectRatio);
    const defaultRatio = item.defaultParameters?.aspectRatio?.trim() || "";
    if (ratios.length) {
        video.ratios = ratios;
        video.defaultRatio = ratios.includes(defaultRatio) ? defaultRatio : ratios[0]!;
    } else if (defaultRatio) {
        video.ratios = [defaultRatio];
        video.defaultRatio = defaultRatio;
    }
    const resolutions = optionValues(item.options?.resolution);
    const defaultResolution = item.defaultParameters?.resolution?.trim() || "";
    if (resolutions.length || defaultResolution) {
        video.resolutions = resolutions.length ? resolutions : [defaultResolution];
        video.defaultResolution = (video.resolutions as string[]).includes(defaultResolution) ? defaultResolution : (video.resolutions as string[])[0] || "";
    }
    if (item.supportsImages === false || item.maxImages === 0) {
        video.references = { ...(video.references as object), minImages: 0, maxImages: 0 };
        video.operations = ((video.operations as string[]) || []).filter((operation) => operation !== "image_to_video");
        if (!(video.operations as string[]).length) video.operations = ["text_to_video"];
    } else {
        const references = (video.references && typeof video.references === "object" ? video.references : {}) as Record<string, number>;
        if (item.maxImages !== undefined) references.maxImages = item.maxImages;
        if (item.minImages !== undefined) references.minImages = item.minImages;
        if ((references.minImages || 0) > 0) {
            references.maxImages = Math.max(references.minImages || 0, references.maxImages || 0);
            video.operations = ((video.operations as string[]) || []).filter((operation) => operation !== "text_to_video");
            if (!(video.operations as string[]).includes("image_to_video")) (video.operations as string[]).unshift("image_to_video");
            video.defaultOperation = "image_to_video";
        }
        video.references = references;
    }
    base.video = video;
    return base as CatalogCapabilityConfig as Record<string, unknown>;
}

function compactCatalogItem(item: ChannelModelCatalogItem): ChannelModelCatalogItem {
    const defaultParameters = item.defaultParameters && Object.values(item.defaultParameters).some(Boolean) ? item.defaultParameters : undefined;
    const options = item.options && Object.values(item.options).some((values) => values?.length) ? item.options : undefined;
    return {
        id: item.id,
        ...(item.displayName ? { displayName: item.displayName } : {}),
        ...(item.modelType ? { modelType: item.modelType } : {}),
        ...(item.supportedEndpointTypes?.length ? { supportedEndpointTypes: item.supportedEndpointTypes } : {}),
        ...(defaultParameters ? { defaultParameters } : {}),
        ...(options ? { options } : {}),
        ...(item.supportsImages !== undefined ? { supportsImages: item.supportsImages } : {}),
        ...(item.minImages !== undefined ? { minImages: item.minImages } : {}),
        ...(item.maxImages !== undefined ? { maxImages: item.maxImages } : {}),
    };
}

function objectValue(value: unknown) {
    return value && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : null;
}

function stringValue(value: unknown) {
    return typeof value === "string" ? value.trim() : "";
}

function stringArray(value: unknown) {
    return Array.isArray(value) ? Array.from(new Set(value.map(stringValue).filter(Boolean))) : [];
}

function catalogOptions(value: unknown): ChannelModelCatalogOption[] {
    if (!Array.isArray(value)) return [];
    const seen = new Set<string>();
    const options: ChannelModelCatalogOption[] = [];
    for (const raw of value) {
        const record = objectValue(raw);
        const optionValue = stringValue(record?.value);
        if (!optionValue || seen.has(optionValue)) continue;
        seen.add(optionValue);
        const label = stringValue(record?.label);
        options.push({ value: optionValue, ...(label ? { label } : {}) });
    }
    return options;
}

function optionValues(options: ChannelModelCatalogOption[] | undefined) {
    return Array.from(new Set((options || []).map((option) => option.value.trim()).filter(Boolean)));
}

function positiveNumber(value: unknown) {
    const parsed = Number(value);
    return Number.isFinite(parsed) && parsed > 0 ? parsed : 0;
}

function uniqueNumbers(values: string[]) {
    return Array.from(new Set(values.map(positiveNumber).filter((value) => value > 0)));
}

function nonNegativeInteger(value: unknown) {
    return typeof value === "number" && Number.isFinite(value) && value >= 0 ? Math.floor(value) : undefined;
}