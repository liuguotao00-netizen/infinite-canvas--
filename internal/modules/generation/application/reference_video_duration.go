package application

import (
	"fmt"
	"mfncanvas/internal/platform/kernel"
	"strings"

	"gorm.io/gorm"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
)

// resolveAuthoritativeReferenceVideos 纯读数据库校验并覆写 input["referenceVideos"] 中所有站内视频的权威时长与尺寸：
//   - 对携带站内 storageKey / resourceId / 站内文件 URL 的参考视频，从服务端 resources 表读取归属该用户的就绪资源；
//   - 建单路径绝不在数据库事务内启动 ffprobe 子进程，依赖视频入库时 ProbeStoredMedia 保证就绪资源已落库权威 duration_ms；
//   - 无论客户端传入何值，均以服务端权威 durationMs 覆写（服务端无有效时长时清除客户端伪造字段，绝不盲信客户端传值）；
//   - 当 refBillingEnabled == true 时，任何缺少有效时长的站内视频或无 storageKey 的裸外链一律返回 400 拒绝建单。
func resolveAuthoritativeReferenceVideos(tx *gorm.DB, userID string, input map[string]any, refBillingEnabled bool) error {
	if input == nil {
		return nil
	}
	items := collectReferenceVideoMaps(input)
	if len(items) == 0 {
		return nil
	}
	resourceIDs := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	itemResourceID := make([]string, len(items))
	for i, item := range items {
		id := referenceVideoItemResourceID(item)
		itemResourceID[i] = id
		if id != "" {
			if _, exists := seen[id]; !exists {
				seen[id] = struct{}{}
				resourceIDs = append(resourceIDs, id)
			}
		}
	}

	var loaded map[string]storagedto.Resource
	if len(resourceIDs) > 0 {
		uid := strings.TrimSpace(userID)
		if tx == nil || uid == "" {
			return kernel.BadRequest("缺少参考视频资源归属校验上下文")
		}
		resources, err := storagesvc.ReadyResourcesForUserTx(tx, uid, resourceIDs)
		if err != nil {
			return err
		}
		loaded = resources
	}

	for i, item := range items {
		id := itemResourceID[i]
		if id == "" {
			// 无站内 storageKey 的裸外链在开启参考视频计费或视频处理强校验时一律拒单。
			if refBillingEnabled {
				return kernel.BadRequest("参考视频必须使用已上传的站内素材，不支持直接使用外部链接")
			}
			continue
		}
		res, ok := loaded[id]
		if !ok {
			return kernel.BadRequest("参考视频资源不存在、尚未就绪或无权访问")
		}
		durationMs := res.DurationMs
		width, height := res.Width, res.Height
		delete(item, "duration_ms")
		if durationMs > 0 {
			item["durationMs"] = durationMs
		} else {
			// 服务端无法确认权威时长时必须清空客户端伪造的 durationMs。
			delete(item, "durationMs")
		}
		if width > 0 && height > 0 {
			item["width"] = width
			item["height"] = height
		}
		if res.Size > 0 {
			item["bytes"] = res.Size
		}
		if refBillingEnabled && durationMs <= 0 {
			return kernel.BadRequest("无法读取参考视频权威时长，请重新上传后再试")
		}
	}
	return nil
}

func collectReferenceVideoMaps(input map[string]any) []map[string]any {
	var out []map[string]any
	appendFrom := func(raw any) {
		switch typed := raw.(type) {
		case []any:
			for _, entry := range typed {
				if item, ok := entry.(map[string]any); ok && item != nil {
					out = append(out, item)
				}
			}
		case []map[string]any:
			for _, item := range typed {
				if item != nil {
					out = append(out, item)
				}
			}
		}
	}
	appendFrom(input["referenceVideos"])
	if len(out) == 0 {
		if config, ok := input["config"].(map[string]any); ok {
			appendFrom(config["referenceVideos"])
		}
	}
	return out
}

func referenceVideoItemResourceID(item map[string]any) string {
	if item == nil {
		return ""
	}
	for _, key := range []string{"storageKey", "resourceId", "url"} {
		raw, exists := item[key]
		if !exists || raw == nil {
			continue
		}
		text := strings.TrimSpace(fmt.Sprint(raw))
		if text == "" || text == "<nil>" {
			continue
		}
		if id := storagesvc.ParseResourceID(text); id != "" {
			return id
		}
		if key == "resourceId" {
			if id := storagesvc.ValidResourceID(text); id != "" {
				return id
			}
		}
	}
	return ""
}
