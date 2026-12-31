import { apiDelete, apiGet, apiPatch, apiPost, parseApiEnvelope, requestResponse } from "@/shared/api/client";
import { channelIdForActiveModel, logicalModelIDForConfig, PUBLIC_LOGICAL_CHANNEL_ID, type AiConfig } from "@/shared/lib/model-config-pure";

export type UserVoiceSourceType = "favorite" | "designed" | "cloned" | "reference";

export type UserVoiceItem = {
    id: string;
    userId: string;
    name: string;
    provider: string;
    voiceId: string;
    sourceType: UserVoiceSourceType;
    description: string;
    previewText: string;
    sampleResourceKey: string;
    sampleUrl: string;
    isFavorite: boolean;
    createdAt: string;
    updatedAt: string;
};

type CreateUserVoiceInput = {
    name: string;
    provider?: string;
    voiceId?: string;
    sourceType: UserVoiceSourceType;
    description?: string;
    previewText?: string;
    sampleResourceKey?: string;
    sampleUrl?: string;
    isFavorite?: boolean;
};

type UpdateUserVoiceInput = Partial<CreateUserVoiceInput>;

/** 查询当前登录用户的个人音色库列表（收藏优先，按更新时间倒序）。 */
export async function listUserVoices(): Promise<UserVoiceItem[]> {
    const res = await apiGet<{ voices?: UserVoiceItem[] }>("/voices");
    return Array.isArray(res?.voices) ? res.voices : [];
}

/** 创建一条个人音色记录（收藏渠道音色 / 文字设计音色 / 录音克隆音色）。 */
export async function createUserVoice(input: CreateUserVoiceInput): Promise<UserVoiceItem> {
    const res = await apiPost<{ voice: UserVoiceItem }>("/voices", input);
    return res.voice;
}

/** 局部更新个人音色记录（改名、切换收藏、修改描述或样本）。 */
export async function updateUserVoice(id: string, input: UpdateUserVoiceInput): Promise<UserVoiceItem> {
    const res = await apiPatch<{ voice: UserVoiceItem }>(`/voices/${encodeURIComponent(id)}`, input);
    return res.voice;
}

/** 删除一条个人音色记录。 */
export async function deleteUserVoice(id: string): Promise<void> {
    await apiDelete<{ deleted: boolean }>(`/voices/${encodeURIComponent(id)}`);
}

type MiniMaxVoiceDesignResponse = {
    voice_id?: string;
    trial_audio?: string;
    base_resp?: { status_code?: number; status_msg?: string };
};

/** 调用后端 MiniMax 代理按文字描述设计专属音色，返回上游签发的 voiceId 与可选试听音频 hex。 */
export async function designMiniMaxVoice(
    config: AiConfig,
    input: { model: string; prompt: string; previewText?: string; voiceId?: string },
): Promise<{ voiceId: string; trialAudioHex?: string }> {
    const channelId = channelIdForActiveModel({ ...config, model: input.model, audioModel: input.model });
    const logicalModelId = logicalModelIDForConfig(config, input.model, channelId);
    const systemChannelId = channelId && channelId !== PUBLIC_LOGICAL_CHANNEL_ID ? channelId : "";
    const response = await requestResponse("/api/v1/tts/voices/design", {
        method: "POST",
        headers: {
            "Content-Type": "application/json",
            ...(systemChannelId ? { "X-Model-Channel-ID": systemChannelId } : {}),
        },
        body: JSON.stringify({
            ...input,
            ...(systemChannelId ? { channelId: systemChannelId } : {}),
            ...(logicalModelId ? { logicalModelId } : {}),
        }),
    });
    const payload = await parseApiEnvelope<MiniMaxVoiceDesignResponse>(response);
    if (payload.base_resp?.status_code) {
        throw new Error(payload.base_resp.status_msg || "MiniMax 音色设计失败");
    }
    const voiceId = payload.voice_id?.trim() || "";
    if (!voiceId) throw new Error("上游未返回有效的音色 ID");
    return { voiceId, trialAudioHex: payload.trial_audio || undefined };
}

type MiniMaxVoiceCloneResponse = {
    voice_id?: string;
    demo_audio?: string;
    base_resp?: { status_code?: number; status_msg?: string };
};

type CloneMiniMaxVoiceInput = {
    model: string;
    /** 站内参考音频资源键（resource:<id>），由后端用同一把渠道 API Key 先上传 /v1/files/upload 再复刻。 */
    sampleResourceKey?: string;
    /** 或直接传已上传上游的 fileId。 */
    fileId?: string;
    /** 可选目标音色 ID，留空由后端自动生成 vc_<uuid>。 */
    voiceId?: string;
    /** 可选试听台词文本。 */
    text?: string;
    needNoiseReduction?: boolean;
    needVolumeNormalization?: boolean;
};

/** 调用后端 MiniMax 代理一键复刻专属音色（支持传站内 sampleResourceKey 实现同 Key 上传+复刻一条龙）。 */
export async function cloneMiniMaxVoice(
    config: AiConfig,
    input: CloneMiniMaxVoiceInput,
): Promise<{ voiceId: string; demoAudio?: string }> {
    const channelId = channelIdForActiveModel({ ...config, model: input.model, audioModel: input.model });
    const logicalModelId = logicalModelIDForConfig(config, input.model, channelId);
    const systemChannelId = channelId && channelId !== PUBLIC_LOGICAL_CHANNEL_ID ? channelId : "";
    const response = await requestResponse("/api/v1/tts/voices/clone", {
        method: "POST",
        headers: {
            "Content-Type": "application/json",
            ...(systemChannelId ? { "X-Model-Channel-ID": systemChannelId } : {}),
        },
        body: JSON.stringify({
            ...input,
            ...(systemChannelId ? { channelId: systemChannelId } : {}),
            ...(logicalModelId ? { logicalModelId } : {}),
        }),
    });
    const payload = await parseApiEnvelope<MiniMaxVoiceCloneResponse>(response);
    if (payload.base_resp?.status_code) {
        throw new Error(payload.base_resp.status_msg || "MiniMax 音色复刻失败");
    }
    const voiceId = payload.voice_id?.trim() || input.voiceId?.trim() || "";
    if (!voiceId) throw new Error("上游未返回有效的复刻音色 ID");
    return { voiceId, demoAudio: payload.demo_audio || undefined };
}
