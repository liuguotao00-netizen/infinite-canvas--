package service

import "strings"

const (
	PluginOfficialAssetLibrary = "official-asset-library"
	WorkflowPluginRunningHub   = "runninghub-workflow-provider"
	PluginEagleAssetConnector  = "eagle-asset-connector"
	PluginPromptOptimizer      = "prompt-optimizer"
	PluginPortraitClearance    = "portrait-clearance"
	PluginAIArtCritique        = "ai-art-critique"
	PluginMediaConversion      = "media-conversion"
	PluginUserFeedback         = "user-feedback"

	PluginOriginOfficial = "official"
	PluginOriginSystem   = "system"
	PluginOriginUploaded = "uploaded"

	PluginKindProtocol    = "protocol"
	PluginKindApplication = "application"
	PluginKindPayment     = "payment"
	PluginKindSMS         = "sms"

	PluginScopeSystem = "system"
	PluginScopeUser   = "user"

	PluginConfigurationNone   = "none"
	PluginConfigurationSystem = "system"
	PluginConfigurationUser   = "user"

	PaymentPluginWeChatNative = "official-payment-wechat-native"
	PaymentPluginAlipayPage   = "official-payment-alipay-page"
	PaymentProviderWeChat     = "wechat-native"
	PaymentProviderAlipayPage = "alipay-page-pay"
	PaymentPluginXunHuPay     = "official-payment-xunhupay"
	PaymentPluginZhiFuFM      = "official-payment-zhifufm"
	PaymentPluginEpay         = "official-payment-epay"

	PluginSMSAliyun  = "official-sms-aliyun"
	PluginSMSTencent = "official-sms-tencent"
)

// PluginManagementView is computed by the host. Uploaded manifests cannot
// choose their own privilege or activation scope.
type PluginManagementView struct {
	Origin             string `json:"origin"`
	Kind               string `json:"kind"`
	ActivationScope    string `json:"activationScope"`
	ConfigurationScope string `json:"configurationScope"`
}

type PluginStateView struct {
	PluginID          string `json:"pluginId"`
	PlatformAvailable bool   `json:"platformAvailable"`
	UserEnabled       bool   `json:"userEnabled"`
	UserConfigured    bool   `json:"userConfigured"`
	EffectiveEnabled  bool   `json:"effectiveEnabled"`
	CanToggle         bool   `json:"canToggle"`
	CanConfigure      bool   `json:"canConfigure"`
	BlockedReason     string `json:"blockedReason,omitempty"`
}

type AdminPluginStateView struct {
	PluginStateView
	EnabledUserCount int64 `json:"enabledUserCount"`
}

func OfficialApplicationPolicies() map[string]PluginManagementView {
	return map[string]PluginManagementView{
		PluginOfficialAssetLibrary: {
			Origin: PluginOriginOfficial, Kind: PluginKindApplication,
			ActivationScope: PluginScopeSystem, ConfigurationScope: PluginConfigurationSystem,
		},
		WorkflowPluginRunningHub: {
			Origin: PluginOriginOfficial, Kind: PluginKindApplication,
			ActivationScope: PluginScopeUser, ConfigurationScope: PluginConfigurationUser,
		},
		PluginEagleAssetConnector: {
			Origin: PluginOriginOfficial, Kind: PluginKindApplication,
			ActivationScope: PluginScopeUser, ConfigurationScope: PluginConfigurationUser,
		},
		PluginPromptOptimizer: {
			Origin: PluginOriginOfficial, Kind: PluginKindApplication,
			ActivationScope: PluginScopeUser, ConfigurationScope: PluginConfigurationNone,
		},
		PluginPortraitClearance: {
			Origin: PluginOriginOfficial, Kind: PluginKindApplication,
			ActivationScope: PluginScopeUser, ConfigurationScope: PluginConfigurationNone,
		},
		PluginAIArtCritique: {
			Origin: PluginOriginOfficial, Kind: PluginKindApplication,
			ActivationScope: PluginScopeUser, ConfigurationScope: PluginConfigurationNone,
		},
		PluginMediaConversion: {
			Origin: PluginOriginOfficial, Kind: PluginKindApplication,
			ActivationScope: PluginScopeUser, ConfigurationScope: PluginConfigurationNone,
		},
		PluginUserFeedback: {
			Origin: PluginOriginOfficial, Kind: PluginKindApplication,
			ActivationScope: PluginScopeUser, ConfigurationScope: PluginConfigurationNone,
		},
	}
}

func SystemPaymentPolicies() map[string]PluginManagementView {
	return map[string]PluginManagementView{
		PaymentPluginWeChatNative: {
			Origin: PluginOriginSystem, Kind: PluginKindPayment,
			ActivationScope: PluginScopeSystem, ConfigurationScope: PluginConfigurationSystem,
		},
		PaymentPluginAlipayPage: {
			Origin: PluginOriginSystem, Kind: PluginKindPayment,
			ActivationScope: PluginScopeSystem, ConfigurationScope: PluginConfigurationSystem,
		},
		PaymentPluginXunHuPay: {
			Origin: PluginOriginSystem, Kind: PluginKindPayment,
			ActivationScope: PluginScopeSystem, ConfigurationScope: PluginConfigurationSystem,
		},
		PaymentPluginZhiFuFM: {
			Origin: PluginOriginSystem, Kind: PluginKindPayment,
			ActivationScope: PluginScopeSystem, ConfigurationScope: PluginConfigurationSystem,
		},
		PaymentPluginEpay: {
			Origin: PluginOriginSystem, Kind: PluginKindPayment,
			ActivationScope: PluginScopeSystem, ConfigurationScope: PluginConfigurationSystem,
		},
	}
}

func SystemSMSPolicies() map[string]PluginManagementView {
	return map[string]PluginManagementView{
		PluginSMSAliyun: {
			Origin: PluginOriginSystem, Kind: PluginKindSMS,
			ActivationScope: PluginScopeSystem, ConfigurationScope: PluginConfigurationSystem,
		},
		PluginSMSTencent: {
			Origin: PluginOriginSystem, Kind: PluginKindSMS,
			ActivationScope: PluginScopeSystem, ConfigurationScope: PluginConfigurationSystem,
		},
	}
}

func PluginManagement(pluginID string, source string) PluginManagementView {
	if strings.TrimSpace(source) == PluginOriginUploaded {
		return PluginManagementView{
			Origin: PluginOriginUploaded, Kind: PluginKindProtocol,
			ActivationScope: PluginScopeSystem, ConfigurationScope: PluginConfigurationSystem,
		}
	}
	if policy, ok := OfficialApplicationPolicies()[strings.TrimSpace(pluginID)]; ok {
		return policy
	}
	if policy, ok := SystemPaymentPolicies()[strings.TrimSpace(pluginID)]; ok {
		return policy
	}
	if policy, ok := SystemSMSPolicies()[strings.TrimSpace(pluginID)]; ok {
		return policy
	}
	return PluginManagementView{
		Origin: PluginOriginOfficial, Kind: PluginKindProtocol,
		ActivationScope: PluginScopeSystem, ConfigurationScope: PluginConfigurationSystem,
	}
}

func IsKnownRuntimeOptionalPlugin(pluginID string) bool {
	if isSystemSMSPluginID(pluginID) {
		return true
	}
	if _, known := OfficialApplicationPolicies()[pluginID]; known {
		return true
	}
	_, known := SystemPaymentPolicies()[pluginID]
	return known
}

func isSystemSMSPluginID(id string) bool {
	_, ok := SystemSMSPolicies()[id]
	return ok
}
