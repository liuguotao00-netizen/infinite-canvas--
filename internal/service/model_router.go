package service

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"math/big"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// RoutedChannelSelection 供应图选路结果。
type RoutedChannelSelection struct {
	LogicalModel model.LogicalModel
	Revision     model.LogicalModelRevision
	Route        model.LogicalModelRoute
	ChannelModel model.ChannelModel
	Channel      model.ModelChannel
	PriceTier    *model.ChannelModelPriceTier
}

// ResolveModelChannelViaSupplyGraph 影策硬切选路：modelKey → logical_model → routes → channel_model → model_channel。
// preferredChannelID 非空时只接受该渠道上的启用线路。
func ResolveModelChannelViaSupplyGraph(modelKey, preferredChannelID string) (RoutedChannelSelection, error) {
	modelKey = strings.TrimSpace(modelKey)
	if modelKey == "" {
		return RoutedChannelSelection{}, errors.New("缺少模型")
	}
	graph, err := repository.LoadLogicalModelGraphByKey(modelKey)
	if err != nil {
		return RoutedChannelSelection{}, err
	}
	if graph == nil || strings.TrimSpace(graph.Revision.ID) == "" || len(graph.Routes) == 0 {
		return RoutedChannelSelection{}, errors.New("没有可用供应线路")
	}
	preferredChannelID = strings.TrimSpace(preferredChannelID)
	eligible := make([]RoutedChannelSelection, 0, len(graph.Routes))
	maxPriority := -1 << 30
	for _, route := range graph.Routes {
		if !route.Enabled || route.Weight <= 0 {
			continue
		}
		cm, ok := graph.ChannelModels[route.ChannelModelID]
		if !ok || !cm.Enabled {
			continue
		}
		channel, found, err := repository.GetModelChannel(cm.ChannelID)
		if err != nil {
			return RoutedChannelSelection{}, err
		}
		if !found || !channel.Enabled {
			continue
		}
		if preferredChannelID != "" && channel.ID != preferredChannelID {
			continue
		}
		if route.Priority > maxPriority {
			maxPriority = route.Priority
		}
		eligible = append(eligible, RoutedChannelSelection{
			LogicalModel: graph.Model,
			Revision:     graph.Revision,
			Route:        route,
			ChannelModel: cm,
			Channel:      channel,
		})
	}
	if len(eligible) == 0 {
		if preferredChannelID != "" {
			return RoutedChannelSelection{}, errors.New("指定模型渠道不可用")
		}
		return RoutedChannelSelection{}, errors.New("没有可用供应线路")
	}
	pool := make([]RoutedChannelSelection, 0, len(eligible))
	for _, item := range eligible {
		if item.Route.Priority == maxPriority {
			pool = append(pool, item)
		}
	}
	if len(pool) == 0 {
		pool = eligible
	}
	picked, err := weightedRoutePick(pool)
	if err != nil {
		return RoutedChannelSelection{}, err
	}
	return picked, nil
}

func weightedRoutePick(pool []RoutedChannelSelection) (RoutedChannelSelection, error) {
	if len(pool) == 0 {
		return RoutedChannelSelection{}, errors.New("没有可用供应线路")
	}
	total := 0
	for _, item := range pool {
		total += item.Route.Weight
	}
	if total <= 0 {
		return pool[0], nil
	}
	hit, err := cryptoIntn(total)
	if err != nil {
		return RoutedChannelSelection{}, err
	}
	for _, item := range pool {
		hit -= item.Route.Weight
		if hit < 0 {
			return item, nil
		}
	}
	return pool[len(pool)-1], nil
}

func cryptoIntn(n int) (int, error) {
	if n <= 0 {
		return 0, errors.New("invalid n")
	}
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		// 极端情况下退回非密码学随机，保证服务可用。
		var buf [8]byte
		if _, readErr := rand.Read(buf[:]); readErr == nil {
			return int(binary.BigEndian.Uint64(buf[:]) % uint64(n)), nil
		}
		return 0, err
	}
	return int(v.Int64()), nil
}
