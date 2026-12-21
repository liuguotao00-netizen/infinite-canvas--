package service

import (
	gorm "gorm.io/gorm"

	channelsrepository "mfncanvas/internal/modules/channels/repository"
	"strings"
)

type requestProtocolChannelBinding struct {
	ChannelID       string
	ModelID         string
	ModelKey        string
	Protocol        string
	ProtocolRelease string
}

func ChannelModelsForRequestProtocols(store *gorm.DB, protocolIDs []string) ([]requestProtocolChannelBinding, error) {
	want := make(map[string]struct{}, len(protocolIDs))
	for _, id := range protocolIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			want[id] = struct{}{}
		}
	}
	if len(want) == 0 {
		return nil, nil
	}
	rows, err := channelsrepository.NewStore(store).ListAllChannelModels()
	if err != nil {
		return nil, err
	}
	bindings := make([]requestProtocolChannelBinding, 0)
	for _, row := range rows {
		proto := strings.TrimSpace(row.Protocol)
		if proto == "" {
			continue
		}
		if _, ok := want[proto]; !ok {
			continue
		}
		bindings = append(bindings, requestProtocolChannelBinding{
			ChannelID:       row.ChannelID,
			ModelID:         row.ID,
			ModelKey:        row.ModelKey,
			Protocol:        proto,
			ProtocolRelease: strings.TrimSpace(row.ProtocolRelease),
		})
	}
	return bindings, nil
}
