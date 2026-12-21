package initschema

type APICallProtocol struct {
	ProtocolPluginID      string `json:"protocolPluginId,omitempty"`
	ProtocolPluginName    string `json:"protocolPluginName,omitempty"`
	ProtocolPluginVersion string `json:"protocolPluginVersion,omitempty"`
	ProtocolProviderID    string `json:"protocolProviderId,omitempty"`
}
