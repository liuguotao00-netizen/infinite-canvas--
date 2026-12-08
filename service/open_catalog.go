package service

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"mfncanvas/model"
)

func ListAdminOpenCatalog(catalogType, channelID, keyword string, query model.Query) (model.AdminOpenCatalogList, error) {
	settings, err := AdminSettings()
	if err != nil {
		return model.AdminOpenCatalogList{}, err
	}
	query.Normalize()
	channelID = strings.TrimSpace(channelID)
	keyword = strings.ToLower(strings.TrimSpace(keyword))
	catalogType = strings.ToLower(strings.TrimSpace(catalogType))
	if catalogType == "" {
		catalogType = "models"
	}

	var rows []model.AdminOpenCatalogItem
	switch catalogType {
	case "workflows":
		rows = buildAdminOpenWorkflowRows(settings.Private.Channels, settings.Public.ModelChannel.AvailableWorkflows)
	default:
		rows = buildAdminOpenModelRows(settings.Private.Channels, settings.Public.ModelChannel.AvailableModels)
	}

	filtered := filterAdminOpenCatalogRows(rows, channelID, keyword)
	items, total := paginateAdminOpenCatalogRows(filtered, query)

	matchedKeys := make([]string, 0, len(filtered))
	for _, row := range filtered {
		matchedKeys = append(matchedKeys, row.Key)
	}

	return model.AdminOpenCatalogList{
		Items:       items,
		Total:       total,
		MatchedKeys: matchedKeys,
	}, nil
}

func paginateAdminOpenCatalogRows(rows []model.AdminOpenCatalogItem, query model.Query) ([]model.AdminOpenCatalogItem, int) {
	total := len(rows)
	start := query.Offset()
	if start > total {
		start = total
	}
	end := start + query.PageSize
	if end > total {
		end = total
	}
	return append([]model.AdminOpenCatalogItem{}, rows[start:end]...), total
}

func buildEnabledSet(values []string) map[string]bool {
	enabled := make(map[string]bool, len(values))
	for _, value := range values {
		enabled[value] = true
	}
	return enabled
}

func channelDisplayName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "未命名渠道"
	}
	return name
}

func buildAdminOpenModelRows(channels []model.ModelChannel, availableModels []string) []model.AdminOpenCatalogItem {
	enabledSet := buildEnabledSet(availableModels)
	type aggregate struct {
		channelIDs []string
		sources    []string
	}
	grouped := map[string]*aggregate{}
	for _, channel := range channels {
		if isWorkflowChannelProtocol(channel.Protocol) || !channel.Enabled {
			continue
		}
		channelName := channelDisplayName(channel.Name)
		for _, item := range channel.Models {
			modelName := strings.TrimSpace(item)
			if modelName == "" {
				continue
			}
			entry, ok := grouped[modelName]
			if !ok {
				entry = &aggregate{}
				grouped[modelName] = entry
			}
			entry.channelIDs = append(entry.channelIDs, channel.ID)
			entry.sources = append(entry.sources, channelName)
		}
	}

	keys := make([]string, 0, len(grouped))
	for modelName := range grouped {
		keys = append(keys, modelName)
	}
	sort.Strings(keys)

	rows := make([]model.AdminOpenCatalogItem, 0, len(keys))
	for _, modelName := range keys {
		entry := grouped[modelName]
		sort.Strings(entry.sources)
		sourceNames := uniqueNonEmptyStrings(entry.sources)
		rows = append(rows, model.AdminOpenCatalogItem{
			Key:        modelName,
			Label:      modelName,
			Source:     strings.Join(sourceNames, "、"),
			ChannelIDs: uniqueNonEmptyStrings(entry.channelIDs),
			Enabled:    enabledSet[modelName],
		})
	}
	return rows
}

func buildAdminOpenWorkflowRows(channels []model.ModelChannel, availableWorkflows []string) []model.AdminOpenCatalogItem {
	enabledSet := buildEnabledSet(availableWorkflows)
	rows := []model.AdminOpenCatalogItem{}
	for _, channel := range channels {
		if !isWorkflowChannelProtocol(channel.Protocol) || !channel.Enabled {
			continue
		}
		channelName := channelDisplayName(channel.Name)
		for _, entry := range channel.Workflows {
			if !entry.Enabled || entry.Provider != channel.Protocol {
				continue
			}
			title := strings.TrimSpace(entry.Title)
			if title == "" {
				title = strings.TrimSpace(entry.WorkflowID)
			}
			value := workflowBillingName(WorkflowRef{
				Scope:      "system",
				ChannelID:  channel.ID,
				Kind:       entry.Kind,
				WorkflowID: entry.WorkflowID,
			})
			rows = append(rows, model.AdminOpenCatalogItem{
				Key:        value,
				Label:      fmt.Sprintf("%s · %s（工作流）", channelName, title),
				Source:     channelName,
				ChannelIDs: []string{channel.ID},
				Enabled:    enabledSet[value],
			})
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		return rows[i].Key < rows[j].Key
	})
	return rows
}

func filterAdminOpenCatalogRows(rows []model.AdminOpenCatalogItem, channelID, keyword string) []model.AdminOpenCatalogItem {
	filtered := make([]model.AdminOpenCatalogItem, 0, len(rows))
	for _, row := range rows {
		if channelID != "" && !slices.Contains(row.ChannelIDs, channelID) {
			continue
		}
		if keyword != "" {
			haystack := strings.ToLower(strings.Join([]string{row.Key, row.Label, row.Source}, "\n"))
			if !strings.Contains(haystack, keyword) {
				continue
			}
		}
		filtered = append(filtered, row)
	}
	return filtered
}

func uniqueNonEmptyStrings(values []string) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}