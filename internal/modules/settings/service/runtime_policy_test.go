package service

import (
	"testing"

	settingsdto "mfncanvas/internal/modules/settings/dto"
)

func TestNormalizeRuntimePolicyAgentBoundsNeverBecomeUnlimited(t *testing.T) {
	negative := NormalizeRuntimePolicy(settingsdto.RuntimePolicySetting{Resource: settingsdto.RuntimeResourcePolicy{
		AgentStepMaxOutputTokens: -1, AgentStepTimeoutSeconds: -5,
	}})
	if negative.Resource.AgentStepMaxOutputTokens != 1_000_000 || negative.Resource.AgentStepTimeoutSeconds != 3600 {
		t.Fatalf("非法负值不得退化为 0（不限制）: %+v", negative.Resource)
	}
	overflow := NormalizeRuntimePolicy(settingsdto.RuntimePolicySetting{Resource: settingsdto.RuntimeResourcePolicy{
		AgentStepMaxOutputTokens: 2_000_000, AgentStepTimeoutSeconds: 7200,
	}})
	if overflow.Resource.AgentStepMaxOutputTokens != 1_000_000 || overflow.Resource.AgentStepTimeoutSeconds != 3600 {
		t.Fatalf("越界值应收敛到最大有界值: %+v", overflow.Resource)
	}
	explicitZero := NormalizeRuntimePolicy(settingsdto.RuntimePolicySetting{Resource: settingsdto.RuntimeResourcePolicy{
		AgentStepMaxOutputTokens: 0, AgentStepTimeoutSeconds: 0,
	}})
	if explicitZero.Resource.AgentStepMaxOutputTokens != 0 || explicitZero.Resource.AgentStepTimeoutSeconds != 0 {
		t.Fatalf("显式 0 才表示不限制: %+v", explicitZero.Resource)
	}
}
