package main

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

func sortWorkflowList(items []jsonMap) {
	sort.Slice(items, func(i, j int) bool {
		return strings.ToLower(stringValue(items[i]["title"])) < strings.ToLower(stringValue(items[j]["title"]))
	})
}

func discoverWorkflowFields(workflow jsonMap, capability string) []any {
	fields := make([]any, 0)
	nodeIDs := sortedNodeIDs(workflow)
	promptNode, promptField := findWorkflowPromptTarget(workflow, nodeIDs)
	imageOrder, videoOrder, audioOrder := 0, 0, 0
	for _, nodeID := range nodeIDs {
		node, ok := mapValue(workflow[nodeID])
		if !ok {
			continue
		}
		inputs, ok := mapValue(node["inputs"])
		if !ok {
			continue
		}
		title := ""
		if meta, ok := mapValue(node["_meta"]); ok {
			title = stringValue(meta["title"])
		}
		classType := stringValue(node["class_type"])
		if isCanvasAnnotationNode(classType) {
			continue
		}
		fieldNames := make([]string, 0, len(inputs))
		for fieldName := range inputs {
			fieldNames = append(fieldNames, fieldName)
		}
		sort.Strings(fieldNames)
		for _, fieldName := range fieldNames {
			fieldValue := inputs[fieldName]
			if isWorkflowLink(fieldValue) {
				continue
			}
			fieldType := discoveredFieldType(fieldName, fieldValue, classType)
			label := fieldName
			if title != "" {
				label = title + " · " + fieldName
			}
			field := jsonMap{"id": nodeID + "::" + fieldName, "nodeId": nodeID, "fieldName": fieldName, "fieldValue": fieldValue, "fieldType": fieldType, "label": label, "enabled": true}
			if nodeID == promptNode && fieldName == promptField {
				field["source"] = "prompt"
				field["sourceAutomatic"] = true
				field["required"] = true
			} else if source := discoveredDynamicSource(fieldName, fieldType, capability); source != "" {
				field["source"] = source
				field["sourceAutomatic"] = true
			}
			switch normalizeSourceName(stringValue(field["source"])) {
			case "referenceimage":
				imageOrder++
				field["imageOrder"] = imageOrder
				field["sourceIndex"] = imageOrder - 1
				field["required"] = imageOrder == 1
			case "referencevideo":
				field["sourceIndex"] = videoOrder
				field["required"] = videoOrder == 0
				videoOrder++
			case "referenceaudio":
				field["sourceIndex"] = audioOrder
				field["required"] = audioOrder == 0
				audioOrder++
			case "mask":
				field["required"] = false
			}
			if isSeedField(fieldName) {
				field["randomEnabled"] = true
			}
			fields = append(fields, field)
		}
	}
	return fields
}

// discoverWorkflowGraph 将 ComfyUI 画布 JSON 压缩成网页只读预览所需的节点和连线。
// 画布 JSON 不能直接提交给 /prompt，因此预览数据必须和可执行 API JSON 分开传输。
func discoverWorkflowGraph(workflow jsonMap) jsonMap {
	rawNodes := sliceValue(workflow["nodes"])
	if len(rawNodes) == 0 {
		return nil
	}

	nodes := make([]any, 0, len(rawNodes))
	nodeIDs := make(map[string]bool, len(rawNodes))
	for _, raw := range rawNodes {
		node, ok := mapValue(raw)
		if !ok {
			continue
		}
		nodeID := strings.TrimSpace(stringValue(node["id"]))
		if nodeID == "" || nodeIDs[nodeID] {
			continue
		}
		classType := firstNonEmpty(stringValue(node["type"]), stringValue(node["class_type"]), "Unknown")
		title := stringValue(node["title"])
		if title == "" {
			if properties, ok := mapValue(node["properties"]); ok {
				title = stringValue(properties["Node name for S&R"])
			}
		}
		if title == "" {
			title = classType
		}
		nodes = append(nodes, jsonMap{"id": nodeID, "title": title, "classType": classType})
		nodeIDs[nodeID] = true
	}
	if len(nodes) == 0 {
		return nil
	}

	edges := make([]any, 0)
	edgeKeys := make(map[string]bool)
	for _, raw := range sliceValue(workflow["links"]) {
		items := sliceValue(raw)
		if len(items) < 4 {
			continue
		}
		from := strings.TrimSpace(stringValue(items[1]))
		to := strings.TrimSpace(stringValue(items[3]))
		if from == "" || to == "" || from == to || !nodeIDs[from] || !nodeIDs[to] {
			continue
		}
		key := from + ":" + to
		if edgeKeys[key] {
			continue
		}
		edgeKeys[key] = true
		edges = append(edges, jsonMap{"from": from, "to": to})
	}
	return jsonMap{"nodes": nodes, "edges": edges}
}

// convertComfyCanvasWorkflow 将 ComfyUI 保存的画布 JSON 转成 /prompt 接受的 API JSON。
// 画布节点的 link 使用全局 link ID，API 节点则直接保存 [来源节点, 输出槽位]。
// 只转换画布中明确声明的输入和 widget 默认值，避免把布局字段带入执行请求。
func convertComfyCanvasWorkflow(workflow, objectInfo jsonMap) (jsonMap, error) {
	rawNodes := sliceValue(workflow["nodes"])
	if len(rawNodes) == 0 {
		return nil, nil
	}
	links := make(map[string][]any)
	for _, raw := range sliceValue(workflow["links"]) {
		items := sliceValue(raw)
		if len(items) < 4 {
			continue
		}
		links[workflowNumberKey(items[0])] = items
	}

	converted := make(jsonMap, len(rawNodes))
	for _, raw := range rawNodes {
		node, ok := mapValue(raw)
		if !ok {
			continue
		}
		nodeID := strings.TrimSpace(stringValue(node["id"]))
		classType := strings.TrimSpace(firstNonEmpty(stringValue(node["type"]), stringValue(node["class_type"])))
		if nodeID == "" || classType == "" || isCanvasAnnotationNode(classType) {
			continue
		}
		if mode := int(numberValue(node["mode"])); mode == 2 || mode == 4 {
			return nil, fmt.Errorf("节点 %s 使用了静音或绕过模式，请从 ComfyUI 导出 API JSON", classType)
		}
		nodeInfo, ok := mapValue(objectInfo[classType])
		if !ok {
			return nil, fmt.Errorf("ComfyUI /object_info 未返回节点类型 %s，请从 ComfyUI 导出 API JSON", classType)
		}
		inputDefinitions, ok := mapValue(nodeInfo["input"])
		if !ok {
			return nil, fmt.Errorf("ComfyUI 节点 %s 缺少输入定义", classType)
		}
		inputOrder, ok := mapValue(nodeInfo["input_order"])
		if !ok {
			return nil, fmt.Errorf("ComfyUI 节点 %s 缺少 input_order", classType)
		}

		inputs := make(jsonMap)
		socketInputs := make(map[string]bool)
		widgetNames := make(map[string]string)

		for _, rawInput := range sliceValue(node["inputs"]) {
			input, ok := mapValue(rawInput)
			if !ok {
				continue
			}
			fieldName := strings.TrimSpace(stringValue(input["name"]))
			if fieldName == "" {
				continue
			}
			socketInputs[fieldName] = true
			if widget, ok := mapValue(input["widget"]); ok {
				widgetNames[fieldName] = firstNonEmpty(stringValue(widget["name"]), fieldName)
			}
			linkKey := workflowNumberKey(input["link"])
			link, exists := links[linkKey]
			if linkKey == "" || !exists {
				continue
			}
			fromNode := strings.TrimSpace(stringValue(link[1]))
			if fromNode != "" {
				inputs[fieldName] = []any{fromNode, int(numberValue(link[2]))}
			}
		}

		namedWidgets := make(jsonMap)
		if rawNamed, ok := mapValue(node["widgets_values_named"]); ok {
			for name, value := range rawNamed {
				namedWidgets[name] = value
			}
		}
		if rawNamed, ok := mapValue(node["widgets_values"]); ok {
			for name, value := range rawNamed {
				namedWidgets[name] = value
			}
		}
		widgetValues := sliceValue(node["widgets_values"])
		widgetIndex := 0

		for _, group := range []string{"required", "optional"} {
			definitions, _ := mapValue(inputDefinitions[group])
			for _, rawName := range sliceValue(inputOrder[group]) {
				fieldName := strings.TrimSpace(stringValue(rawName))
				if fieldName == "" {
					continue
				}
				_, linked := inputs[fieldName]
				spec := sliceValue(definitions[fieldName])
				if len(spec) == 0 {
					continue
				}

				inputType := strings.TrimSpace(stringValue(spec[0]))
				if strings.HasPrefix(inputType, "COMFY_") {
					return nil, fmt.Errorf("节点 %s 的动态输入 %s 需要 ComfyUI 前端转换，请导出 API JSON", classType, fieldName)
				}
				_, comboWidget := spec[0].([]any)
				widgetBacked := comboWidget
				for _, candidate := range strings.Split(inputType, ",") {
					switch strings.TrimSpace(candidate) {
					case "STRING", "INT", "FLOAT", "BOOLEAN", "COMBO":
						widgetBacked = true
					}
				}

				specOptions := jsonMap{}
				if len(spec) > 1 {
					specOptions, _ = mapValue(spec[1])
				}
				if boolValue(firstValue(specOptions["forceInput"], specOptions["force_input"])) {
					widgetBacked = false
				}
				if socketInputs[fieldName] && widgetNames[fieldName] == "" {
					widgetBacked = false
				}
				if !widgetBacked {
					continue
				}

				widgetName := firstNonEmpty(widgetNames[fieldName], fieldName)
				value, found := namedWidgets[widgetName]
				if !found && widgetName != fieldName {
					value, found = namedWidgets[fieldName]
				}
				if !found && widgetIndex < len(widgetValues) {
					value = widgetValues[widgetIndex]
					found = true
				}

				if widgetIndex < len(widgetValues) {
					widgetIndex++
					if widgetIndex < len(widgetValues) {
						control := strings.ToLower(strings.TrimSpace(stringValue(widgetValues[widgetIndex])))
						if boolValue(specOptions["control_after_generate"]) ||
							(isSeedField(fieldName) && (control == "fixed" || control == "increment" || control == "decrement" || control == "randomize")) {
							widgetIndex++
						}
					}
				}

				if linked {
					continue
				}
				if !found {
					if group == "required" {
						return nil, fmt.Errorf("节点 %s 缺少必填控件 %s 的值", classType, fieldName)
					}
					continue
				}
				if values, ok := value.([]any); ok {
					inputs[fieldName] = jsonMap{"__value__": values}
				} else {
					inputs[fieldName] = value
				}
			}
		}

		apiNode := jsonMap{"class_type": classType, "inputs": inputs}
		if title := firstNonEmpty(stringValue(node["title"]), nodeTitle(node)); title != "" {
			apiNode["_meta"] = jsonMap{"title": title}
		}
		converted[nodeID] = apiNode
	}
	if len(converted) == 0 {
		return nil, errors.New("画布 JSON 没有可执行节点")
	}
	return converted, nil
}

func isCanvasAnnotationNode(classType string) bool {
	normalized := strings.ToLower(strings.TrimSpace(classType))
	return normalized == "note" ||
		strings.HasPrefix(normalized, "note:") ||
		normalized == "markdownnote" ||
		strings.HasPrefix(normalized, "markdownnote:") ||
		// rgthree labels are canvas-only headings and must not be sent to /prompt.
		normalized == "label (rgthree)" ||
		normalized == "label" ||
		normalized == "addlabel" ||
		normalized == "fast groups bypasser (rgthree)" ||
		normalized == "fast groups bypasser"
}

func stripCanvasAnnotationNodes(workflow jsonMap) {
	for nodeID, raw := range workflow {
		node, ok := mapValue(raw)
		if !ok || !isCanvasAnnotationNode(firstNonEmpty(stringValue(node["class_type"]), stringValue(node["type"]))) {
			continue
		}
		delete(workflow, nodeID)
	}
}

func nodeTitle(node jsonMap) string {
	if properties, ok := mapValue(node["properties"]); ok {
		return stringValue(properties["Node name for S&R"])
	}
	return ""
}

func workflowNumberKey(value any) string {
	if value == nil || strings.TrimSpace(stringValue(value)) == "" {
		return ""
	}
	return strconv.FormatInt(int64(numberValue(value)), 10)
}

func sortedNodeIDs(workflow jsonMap) []string {
	items := make([]string, 0, len(workflow))
	for nodeID := range workflow {
		items = append(items, nodeID)
	}
	sort.Slice(items, func(i, j int) bool {
		left, leftErr := strconv.ParseInt(items[i], 10, 64)
		right, rightErr := strconv.ParseInt(items[j], 10, 64)
		if leftErr == nil && rightErr == nil {
			return left < right
		}
		return items[i] < items[j]
	})
	return items
}
