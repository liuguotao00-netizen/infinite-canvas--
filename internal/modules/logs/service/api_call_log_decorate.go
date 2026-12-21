package service

import (
	"strings"
)

func ResolveTaskMediaPreviewURL(value string) string {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "/api/resources/") || strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://") {
		return value
	}
	if strings.HasPrefix(value, "resource:") {
		return "/api/resources/" + strings.TrimPrefix(value, "resource:") + "/file"
	}
	if strings.HasPrefix(value, "data:") {
		return ""
	}
	if id := resourceIDFromStorageKey(value); id != "" {
		return "/api/resources/" + id + "/file"
	}
	return ""
}

func resourceIDFromStorageKey(storageKey string) string {
	storageKey = strings.TrimSpace(storageKey)
	if strings.HasPrefix(storageKey, "resource:") {
		return strings.TrimPrefix(storageKey, "resource:")
	}
	return ""
}
