package service

import "strings"

// ResourceFileURL 影策同构：站内资源取回路径。
func ResourceFileURL(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	return "/api/resources/" + id + "/file"
}

// ResourceStorageKey 影策同构：持久 storageKey。
func ResourceStorageKey(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	return "resource:" + id
}

// ParseResourceID 从 resource: 或 /api/resources/{id}/file 解析 ID。
func ParseResourceID(value string) string {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "resource:") {
		return validResourceID(strings.TrimPrefix(value, "resource:"))
	}
	const prefix = "/api/resources/"
	if index := strings.Index(value, prefix); index >= 0 {
		remainder := value[index+len(prefix):]
		if end := strings.IndexAny(remainder, "/?#"); end >= 0 {
			remainder = remainder[:end]
		}
		return validResourceID(remainder)
	}
	return ""
}

func validResourceID(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 80 {
		return ""
	}
	for _, char := range value {
		if (char < 'a' || char > 'z') && (char < 'A' || char > 'Z') && (char < '0' || char > '9') && char != '-' && char != '_' {
			return ""
		}
	}
	return value
}
