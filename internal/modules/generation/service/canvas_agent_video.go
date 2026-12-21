package service

import (
	"regexp"
)

var CanvasVideoResourcePath = regexp.MustCompile(`^/api/resources/([a-zA-Z0-9_-]+)/file(?:\?.*)?$`)
