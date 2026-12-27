// Gemini generateContent 请求体 JSON Schema 规范化（单一权威实现）：
//  1. 规范化 generationConfig.responseJsonSchema / responseSchema 与 responseMimeType 互斥契约；
//  2. 递归展开本地 $ref（$defs / definitions）并清理 Gemini REST API 不支持的 JSON Schema 元字段；
//  3. 相邻多工具调用 functionResponse 合并由 generation/service/agent_wire.go 唯一负责，本文件不重复实现。

package protocol

import "strings"

// normalizeGeminiAgentBody 规范化 Gemini generateContent 的 Agent 请求体中的 generationConfig 与 tools Schema。
func normalizeGeminiAgentBody(body any) any {
	return normalizeGeminiSchemaFields(body)
}

// normalizeGeminiCreateBody 规范化 Gemini generateContent 的普通文本生成请求体中的 generationConfig 与 tools Schema。
func normalizeGeminiCreateBody(body any) any {
	return normalizeGeminiSchemaFields(body)
}

func normalizeGeminiSchemaFields(body any) any {
	root, ok := body.(map[string]any)
	if !ok || root == nil {
		return body
	}
	if rawConfig, exists := root["generationConfig"]; exists {
		if genConfig, ok := rawConfig.(map[string]any); ok && genConfig != nil {
			normalizeGeminiGenerationConfig(genConfig)
			if len(genConfig) == 0 {
				delete(root, "generationConfig")
			}
		}
	}
	if rawTools, exists := root["tools"]; exists {
		sanitizeGeminiTools(rawTools)
	}
	return root
}

// normalizeGeminiGenerationConfig 规范化标准 responseJsonSchema / responseSchema，
// 保持二者互斥并递归展开本地 $ref、剔除 Gemini 不支持的 JSON Schema 关键字。
func normalizeGeminiGenerationConfig(config map[string]any) {
	if rawJSONSchema, exists := config["responseJsonSchema"]; exists && rawJSONSchema != nil {
		if schemaMap, ok := rawJSONSchema.(map[string]any); ok && schemaMap != nil {
			config["responseJsonSchema"] = sanitizeGeminiJSONSchema(schemaMap, false)
		}
		// Gemini 官方规范要求 responseJsonSchema 与 responseSchema 互斥。
		delete(config, "responseSchema")
		if existing, _ := config["responseMimeType"].(string); strings.TrimSpace(existing) == "" {
			config["responseMimeType"] = "application/json"
		}
	} else if rawSchema, exists := config["responseSchema"]; exists && rawSchema != nil {
		if schemaMap, ok := rawSchema.(map[string]any); ok && schemaMap != nil {
			config["responseSchema"] = sanitizeGeminiJSONSchema(schemaMap, true)
		}
		if existing, _ := config["responseMimeType"].(string); strings.TrimSpace(existing) == "" {
			config["responseMimeType"] = "application/json"
		}
	}
}

// sanitizeGeminiTools 递归清洗 tools[].functionDeclarations[].parameters 中 Gemini 不支持的 Schema 字段。
func sanitizeGeminiTools(raw any) {
	tools, ok := raw.([]any)
	if !ok {
		return
	}
	for _, rawTool := range tools {
		toolMap, ok := rawTool.(map[string]any)
		if !ok || toolMap == nil {
			continue
		}
		decls, ok := toolMap["functionDeclarations"].([]any)
		if !ok {
			continue
		}
		for _, rawDecl := range decls {
			decl, ok := rawDecl.(map[string]any)
			if !ok || decl == nil {
				continue
			}
			if params, ok := decl["parameters"].(map[string]any); ok && params != nil {
				decl["parameters"] = sanitizeGeminiJSONSchema(params, true)
			}
			if paramsJSON, ok := decl["parametersJsonSchema"].(map[string]any); ok && paramsJSON != nil {
				decl["parametersJsonSchema"] = sanitizeGeminiJSONSchema(paramsJSON, false)
			}
		}
	}
}

// sanitizeGeminiJSONSchema 展开本地 $ref（$defs / definitions）并递归剔除 Gemini 不支持的 JSON Schema 字段。
// openAPISubset=true 用于 responseSchema / functionDeclarations.parameters（OpenAPI 3.0 子集）。
func sanitizeGeminiJSONSchema(schema map[string]any, openAPISubset bool) map[string]any {
	if schema == nil {
		return nil
	}
	return sanitizeGeminiJSONSchemaNode(schema, schema, openAPISubset, map[string]bool{})
}

func sanitizeGeminiJSONSchemaNode(root, schema map[string]any, openAPISubset bool, visiting map[string]bool) map[string]any {
	if schema == nil {
		return nil
	}
	// 先解析本地 JSON Pointer $ref（如 #/$defs/Step 或 #/definitions/Step），避免被直接删除退化为空对象。
	if rawRef, ok := schema["$ref"].(string); ok {
		if ref := strings.TrimSpace(rawRef); strings.HasPrefix(ref, "#/") {
			if target := resolveLocalJSONSchemaRef(root, ref); target != nil {
				if visiting[ref] {
					// 循环引用保护：停止继续展开，保留当前非关键字兄弟字段并保证非空类型兜底。
					fallback := sanitizeGeminiSchemaWithoutRef(root, schema, openAPISubset, visiting)
					if _, hasType := fallback["type"]; !hasType {
						fallback["type"] = "object"
					}
					return fallback
				}
				visiting[ref] = true
				expanded := sanitizeGeminiJSONSchemaNode(root, target, openAPISubset, visiting)
				delete(visiting, ref)
				// 合并同级覆盖字段（如 description / nullable 等，遵循 JSON Schema 2020-12 语义）。
				siblings := sanitizeGeminiSchemaWithoutRef(root, schema, openAPISubset, visiting)
				if expanded == nil {
					return siblings
				}
				merged := make(map[string]any, len(expanded)+len(siblings))
				for k, v := range expanded {
					merged[k] = v
				}
				for k, v := range siblings {
					merged[k] = v
				}
				return merged
			}
		}
	}
	return sanitizeGeminiSchemaWithoutRef(root, schema, openAPISubset, visiting)
}

func sanitizeGeminiSchemaWithoutRef(root, schema map[string]any, openAPISubset bool, visiting map[string]bool) map[string]any {
	cleaned := make(map[string]any, len(schema))
	for key, val := range schema {
		if key == "$ref" || key == "$defs" || key == "definitions" {
			continue
		}
		if isUnsupportedGeminiSchemaKeyword(key, openAPISubset) {
			continue
		}
		switch key {
		case "properties":
			if props, ok := val.(map[string]any); ok && props != nil {
				nextProps := make(map[string]any, len(props))
				for propName, propVal := range props {
					if propSchema, ok := propVal.(map[string]any); ok {
						nextProps[propName] = sanitizeGeminiJSONSchemaNode(root, propSchema, openAPISubset, visiting)
					} else {
						nextProps[propName] = propVal
					}
				}
				cleaned[key] = nextProps
				continue
			}
		case "items", "not":
			if sub, ok := val.(map[string]any); ok {
				cleaned[key] = sanitizeGeminiJSONSchemaNode(root, sub, openAPISubset, visiting)
				continue
			}
		case "anyOf", "oneOf", "allOf", "prefixItems":
			if list, ok := val.([]any); ok {
				nextList := make([]any, 0, len(list))
				for _, item := range list {
					if sub, ok := item.(map[string]any); ok {
						nextList = append(nextList, sanitizeGeminiJSONSchemaNode(root, sub, openAPISubset, visiting))
					} else {
						nextList = append(nextList, item)
					}
				}
				cleaned[key] = nextList
				continue
			}
		}
		cleaned[key] = val
	}
	return cleaned
}

// resolveLocalJSONSchemaRef 按 RFC 6901 JSON Pointer 在根 Schema 内定位本地定义（如 #/$defs/Step）。
func resolveLocalJSONSchemaRef(root map[string]any, ref string) map[string]any {
	if root == nil || !strings.HasPrefix(ref, "#/") {
		return nil
	}
	var current any = root
	for _, rawSeg := range strings.Split(ref[2:], "/") {
		seg := strings.ReplaceAll(strings.ReplaceAll(rawSeg, "~1", "/"), "~0", "~")
		obj, ok := current.(map[string]any)
		if !ok || obj == nil {
			return nil
		}
		next, exists := obj[seg]
		if !exists {
			return nil
		}
		current = next
	}
	target, _ := current.(map[string]any)
	return target
}

func isUnsupportedGeminiSchemaKeyword(key string, openAPISubset bool) bool {
	switch key {
	case "$schema", "$id", "$comment", "$vocabulary", "$anchor", "$dynamicRef", "$dynamicAnchor",
		"strict", "additionalProperties", "unevaluatedProperties", "unevaluatedItems",
		"patternProperties", "dependentSchemas", "dependentRequired", "dependencies",
		"exclusiveMinimum", "exclusiveMaximum", "multipleOf", "contentEncoding", "contentMediaType", "examples":
		return true
	}
	if openAPISubset {
		switch key {
		case "$defs", "definitions", "$ref", "const", "default", "readOnly", "writeOnly", "deprecated", "title":
			return true
		}
	}
	return false
}
