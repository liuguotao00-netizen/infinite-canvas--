// 模型能力规格（CapabilitySpec）的解码、规范化与匹配。
//
// 一次生成请求先被归一成 ModelRequestIntent（模式、尺寸、时长、参考图数量等），
// 再逐个路由比对能力规格：输入约束（参考图/视频/音频数量）与选项约束（尺寸、比例、质量）
// 都满足才算可用。这里是纯函数，不读数据库。

package application

import (
	"errors"
	"fmt"

	channelsservice "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/shared/protocol"
)

func MatchCapability(spec channelsservice.CapabilitySpec, intent channelsservice.ModelRequestIntent) channelsservice.CapabilityMatch {
	intent = channelsservice.NormalizeImageSizeIntent(spec, intent)
	reasons := make([]string, 0)
	issues := make([]channelsservice.CapabilityIssue, 0)
	addIssue := func(kind, name, reason string, allowed ...any) {
		reasons = append(reasons, reason)
		var allowedValue any
		if len(allowed) > 0 {
			allowedValue = allowed[0]
		}
		issues = append(issues, channelsservice.CapabilityIssue{Kind: kind, Name: name, Reason: reason, Allowed: allowedValue})
	}
	if spec.Capability == "image" && spec.ImageParameters != nil {
		values := make(map[string]any, len(intent.Options))
		for name, value := range intent.Options {
			values[name] = value
		}
		// Size may already be encoded as a pixel preset by an older client.
		parameters := append([]protocol.ImageParameter(nil), spec.ImageParameters...)
		for index := range parameters {
			parameters[index].Required = false
		}
		if value, ok := values["size"]; ok && channelsservice.CapabilityImageSizePresetMatches(spec, value, values) {
			delete(values, "size")
			parameters = make([]protocol.ImageParameter, 0, len(spec.ImageParameters))
			for _, p := range spec.ImageParameters {
				if p.Name != "size" {
					p.Required = false
					parameters = append(parameters, p)
				}
			}
		}
		if _, err := channelsservice.ResolveImageParameterValues(parameters, values); err != nil {
			var modelErr *channelsservice.ModelError
			if errors.As(err, &modelErr) && modelErr != nil {
				field, _ := modelErr.Details["field"].(string)
				message, _ := modelErr.Details["message"].(string)
				if field != "" {
					if message == "" {
						message = modelErr.Error()
					}
					addIssue("image_parameter", field, message, modelErr.Details["allowedValues"])
				} else {
					addIssue("image_parameter", "imageParameters", err.Error())
				}
			} else {
				addIssue("image_parameter", "imageParameters", err.Error())
			}
		}
	}
	if channelsservice.NormalizeCapability(intent.Capability) != channelsservice.NormalizeCapability(spec.Capability) {
		addIssue("capability", "capability", "能力类型不匹配")
	}
	if operation := channelsservice.NormalizeCapabilityValue(intent.Operation); operation != "" && len(spec.Operations) > 0 && !channelsservice.ContainsNormalized(spec.Operations, operation) {
		addIssue("operation", "operation", "不支持操作 "+intent.Operation)
	}
	for inputType, count := range intent.Inputs {
		if count < 0 {
			addIssue("input", inputType, "输入数量不能小于 0")
			continue
		}
		constraint, declared := spec.Inputs[inputType]
		if !declared {
			if count > 0 {
				addIssue("input", inputType, "不支持 "+channelsservice.CapabilityInputLabel(inputType)+"输入")
			}
			continue
		}
		if count < constraint.Min || count > constraint.Max {
			addIssue("input", inputType, fmt.Sprintf("%s数量需在 %d-%d 之间", channelsservice.CapabilityInputLabel(inputType), constraint.Min, constraint.Max))
		}
	}
	for inputType, constraint := range spec.Inputs {
		if intent.Inputs[inputType] < constraint.Min {
			addIssue("input", inputType, fmt.Sprintf("至少需要 %d 个%s", constraint.Min, channelsservice.CapabilityInputLabel(inputType)))
		}
	}
	for name, value := range intent.Options {
		canonical := channelsservice.CanonicalModelOptionName(spec.Capability, name)
		if channelsservice.InactiveCapabilityOptionValue(canonical, value) {
			continue
		}
		constraint, declared := spec.Options[canonical]
		if !declared {
			addIssue("option", canonical, "不支持参数 "+channelsservice.CapabilityOptionLabel(name))
			continue
		}
		if !channelsservice.MatchOptionConstraint(name, constraint, value) {
			addIssue("option", canonical, "参数 "+channelsservice.CapabilityOptionLabel(name)+"超出支持范围", channelsservice.OptionConstraintAllowed(constraint))
		}
	}
	return channelsservice.CapabilityMatch{Matched: len(reasons) == 0, Reasons: reasons, Issues: issues}
}
