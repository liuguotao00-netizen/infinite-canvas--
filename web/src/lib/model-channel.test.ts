import assert from "node:assert/strict";
import test from "node:test";

import { isWorkflowProviderProtocol, localApiFormatOptions, modelChannelDefaultBaseUrls, modelChannelProtocolOptions, workflowProviderFromProtocol } from "./model-channel";

test("model channel protocols are connection catalog formats", () => {
    assert.deepEqual(modelChannelProtocolOptions, [
        { label: "OpenAI", value: "openai" },
        { label: "Gemini", value: "gemini" },
    ]);
    assert.equal(modelChannelDefaultBaseUrls.openai, "https://api.openai.com");
    assert.equal(modelChannelDefaultBaseUrls.gemini, "https://generativelanguage.googleapis.com");
});

test("local apiFormat options", () => {
    assert.deepEqual(localApiFormatOptions.map((item) => item.value), ["openai", "gemini"]);
});

test("workflow provider protocols are model execution protocols", () => {
    assert.equal(isWorkflowProviderProtocol("runninghub-workflow-image"), true);
    assert.equal(isWorkflowProviderProtocol("runninghub-workflow-video"), true);
    assert.equal(isWorkflowProviderProtocol("runninghub-workflow-audio"), true);
    assert.equal(isWorkflowProviderProtocol("comfyui-workflow-image"), true);
    assert.equal(isWorkflowProviderProtocol("comfyui-workflow-video"), true);
    assert.equal(isWorkflowProviderProtocol("comfyui-workflow-audio"), true);
    assert.equal(isWorkflowProviderProtocol("runninghub"), false);
    assert.equal(isWorkflowProviderProtocol("comfyui"), false);
    assert.equal(isWorkflowProviderProtocol("openai-image"), false);
    assert.equal(workflowProviderFromProtocol("comfyui-workflow-audio"), "comfyui");
    assert.equal(workflowProviderFromProtocol("runninghub-workflow-image"), "runninghub");
    assert.equal(workflowProviderFromProtocol("openai"), "");
});
