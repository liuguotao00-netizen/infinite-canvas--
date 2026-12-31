package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"mfncanvas/internal/modules/poselibrary/dto"
	"mfncanvas/internal/modules/poselibrary/model"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/userprincipal"

	"gorm.io/gorm"
)

type importEntry struct {
	key      string
	group    string
	code     string
	system   string
	category string
	name     string
	angle    string
	thumb    string
	image    string
	keywords []string
}

type importPack struct {
	format  string
	source  model.PoseLibrarySource
	entries []importEntry
}

// upstreamPose 对应 anhao/ai-pose-gallery-zh data/pose-zh.json 的单条记录。
type upstreamPose struct {
	ID       string `json:"id"`
	System   string `json:"体系"`
	Code     string `json:"姿势编号"`
	Category string `json:"分类"`
	Name     string `json:"姿势名称"`
	Angle    string `json:"角度"`
	Thumb    string `json:"缩略图"`
	Image    string `json:"原图"`
}

// genericPack 对应通用姿势包：{"format":"yingce-pose-library"|"pose-library","version":1,"source":{...},"items":[...]}。
type genericPack struct {
	Format  string `json:"format"`
	Version int    `json:"version"`
	Source  struct {
		Key         string `json:"key"`
		Name        string `json:"name"`
		Attribution string `json:"attribution"`
		Homepage    string `json:"homepage"`
		BaseURL     string `json:"baseUrl"`
	} `json:"source"`
	Items []struct {
		Key      string   `json:"key"`
		Group    string   `json:"group"`
		Code     string   `json:"code"`
		System   string   `json:"system"`
		Category string   `json:"category"`
		Name     string   `json:"name"`
		Angle    string   `json:"angle"`
		Thumb    string   `json:"thumb"`
		Image    string   `json:"image"`
		Keywords []string `json:"keywords"`
	} `json:"items"`
}

func parseImportPack(rawData string) (*importPack, error) {
	if int64(len(rawData)) > MaxImportBytes {
		return nil, kernel.BadRequest("导入文件不能超过 16 MB")
	}
	data := bytes.TrimSpace(bytes.TrimPrefix([]byte(rawData), []byte("\xef\xbb\xbf")))
	if len(data) == 0 {
		return nil, kernel.BadRequest("导入内容为空")
	}
	switch data[0] {
	case '[':
		var rows []upstreamPose
		if err := json.Unmarshal(data, &rows); err != nil {
			return nil, kernel.BadRequest("无法解析姿势 JSON：请提供 ai-pose-gallery-zh 的 pose-zh.json 或通用姿势包 JSON")
		}
		if len(rows) == 0 || strings.TrimSpace(rows[0].ID) == "" || strings.TrimSpace(rows[0].Name) == "" {
			return nil, kernel.BadRequest("文件不是有效的 ai-pose-gallery-zh 数据（缺少 id / 姿势名称 字段）")
		}
		pack := &importPack{
			format: dto.SourceAIPoseGalleryZH,
			source: model.PoseLibrarySource{
				SourceKey:   dto.SourceAIPoseGalleryZH,
				Name:        "AI 姿势参考图库（ai-pose-gallery-zh）",
				Attribution: "姿势素体原作者 ギア（@giaaibusi），中文整理 Anhao",
				Homepage:    "https://github.com/anhao/ai-pose-gallery-zh",
				BaseURL:     "https://ai-pose-gallery.anhao.app/",
			},
		}
		for _, row := range rows {
			pack.entries = append(pack.entries, importEntry{
				key:      row.ID,
				group:    upstreamGroup(row.ID),
				code:     row.Code,
				system:   row.System,
				category: row.Category,
				name:     row.Name,
				angle:    row.Angle,
				thumb:    row.Thumb,
				image:    row.Image,
			})
		}
		return pack, nil
	case '{':
		var raw genericPack
		if err := json.Unmarshal(data, &raw); err != nil {
			return nil, kernel.BadRequest("无法解析姿势包 JSON")
		}
		if (raw.Format != dto.PackFormatYingce && raw.Format != dto.PackFormatGeneric) || raw.Version != 1 {
			return nil, kernel.BadRequest(fmt.Sprintf("姿势包须声明 format=%q 或 %q 且 version=1", dto.PackFormatYingce, dto.PackFormatGeneric))
		}
		key := strings.TrimSpace(raw.Source.Key)
		if !validSourceKey(key) || key == dto.SourceCustom {
			return nil, kernel.BadRequest("姿势包 source.key 只能使用 2–64 位小写字母、数字、- 或 _，且不能为 custom")
		}
		name := clip(raw.Source.Name, 200)
		if name == "" {
			name = key
		}
		pack := &importPack{
			format: raw.Format,
			source: model.PoseLibrarySource{
				SourceKey:   key,
				Name:        name,
				Attribution: clip(raw.Source.Attribution, 300),
				Homepage:    clip(raw.Source.Homepage, 500),
				BaseURL:     strings.TrimSpace(raw.Source.BaseURL),
			},
		}
		for _, item := range raw.Items {
			group := strings.TrimSpace(item.Group)
			if group == "" {
				group = item.Key
			}
			pack.entries = append(pack.entries, importEntry{
				key:      item.Key,
				group:    group,
				code:     item.Code,
				system:   item.System,
				category: item.Category,
				name:     item.Name,
				angle:    item.Angle,
				thumb:    item.Thumb,
				image:    item.Image,
				keywords: item.Keywords,
			})
		}
		return pack, nil
	default:
		return nil, kernel.BadRequest("导入内容必须是 JSON 数组或对象")
	}
}

// upstreamGroup 去掉 ID 末尾视角段：full_single_P001_front -> full_single_P001。
func upstreamGroup(id string) string {
	if idx := strings.LastIndex(id, "_"); idx > 0 {
		return id[:idx]
	}
	return id
}

func validSourceKey(key string) bool {
	if len(key) < 2 || len(key) > 64 {
		return false
	}
	for _, ch := range key {
		if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_') {
			return false
		}
	}
	return true
}

func (s *Service) validateOutboundURL(raw string) (*url.URL, error) {
	parsed, err := s.validateURL(raw)
	if err != nil {
		var invalid *outbound.BadRequestError
		if errors.As(err, &invalid) {
			return nil, kernel.BadRequest(invalid.Message)
		}
		return nil, kernel.BadRequest("外部图片来源地址无效或不可访问")
	}
	return parsed, nil
}

func (s *Service) parseBaseURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if len(raw) > 500 {
		return nil, kernel.BadRequest("图片来源地址过长")
	}
	parsed, err := s.validateOutboundURL(raw)
	if err != nil {
		return nil, err
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, kernel.BadRequest("图片来源地址不能包含查询参数或片段")
	}
	if !strings.HasSuffix(parsed.Path, "/") {
		parsed.Path += "/"
	}
	return parsed, nil
}

func (s *Service) resolveRemoteURL(base *url.URL, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", nil
	}
	if len(ref) > 600 || strings.ContainsAny(ref, "\\\x00") {
		return "", errors.New("图片路径无效")
	}
	parsed, err := url.Parse(ref)
	if err != nil {
		return "", errors.New("图片路径无效")
	}
	if parsed.Scheme != "" || parsed.Host != "" {
		if (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil {
			return "", errors.New("图片地址只支持无认证信息的 http/https")
		}
		if _, err := s.validateOutboundURL(parsed.String()); err != nil {
			return "", err
		}
		return parsed.String(), nil
	}
	if base == nil {
		return "", errors.New("缺少图片来源根地址 baseUrl")
	}
	if strings.HasPrefix(ref, "/") || strings.Contains(ref, "..") {
		return "", errors.New("图片相对路径不能以 / 开头或包含 ..")
	}
	return base.ResolveReference(parsed).String(), nil
}

func normalizeEntry(entry importEntry) importEntry {
	entry.key = clip(entry.key, 128)
	entry.name = clip(entry.name, 200)
	entry.system = clip(entry.system, 120)
	if entry.system == "" {
		entry.system = "未分类"
	}
	entry.category = clip(entry.category, 120)
	if entry.category == "" {
		entry.category = "其他"
	}
	entry.code = clip(entry.code, 64)
	entry.angle = normalizeAngle(entry.angle)
	entry.group = clip(entry.group, 128)
	if entry.group == "" {
		entry.group = entry.key
	}
	return entry
}

// resolvePreviewRemotePath 专供导入预览阶段校验图片路径安全性：
// - 绝对 URL 仍执行严格协议与 SSRF 校验；
// - 相对路径在预览阶段允许暂未提供 baseUrl，仅校验路径无穿越与非法字符，避免预览丢失全部体系。
func (s *Service) resolvePreviewRemotePath(base *url.URL, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", nil
	}
	if len(ref) > 600 || strings.ContainsAny(ref, "\\\x00") {
		return "", errors.New("图片路径无效")
	}
	parsed, err := url.Parse(ref)
	if err != nil {
		return "", errors.New("图片路径无效")
	}
	if parsed.Scheme != "" || parsed.Host != "" {
		return s.resolveRemoteURL(base, ref)
	}
	if strings.HasPrefix(ref, "/") || strings.Contains(ref, "..") {
		return "", errors.New("图片相对路径不能以 / 开头或包含 ..")
	}
	if base != nil {
		return base.ResolveReference(parsed).String(), nil
	}
	return ref, nil
}

// PreviewImport 预解析姿势包 JSON，校验显式传入的 baseUrl/SSRF、统计可选体系并提前提示无效或成人向拦截条目。
func (s *Service) PreviewImport(_ context.Context, req dto.ImportPreviewRequest) (dto.ImportPreviewResult, error) {
	pack, err := parseImportPack(req.Data)
	if err != nil {
		return dto.ImportPreviewResult{}, err
	}
	if len(pack.entries) > maxImportItems {
		return dto.ImportPreviewResult{}, kernel.BadRequest(fmt.Sprintf("单次最多预览 %d 条姿势", maxImportItems))
	}
	var base *url.URL
	if rawBase := strings.TrimSpace(req.BaseURL); rawBase != "" {
		parsedBase, err := s.parseBaseURL(rawBase)
		if err != nil {
			return dto.ImportPreviewResult{}, err
		}
		base = parsedBase
		pack.source.BaseURL = parsedBase.String()
	}

	systems := make([]dto.PreviewSystem, 0)
	systemIndex := map[string]int{}
	invalid := make([]string, 0)
	seen := map[string]bool{}
	recordInvalid := func(idx int, reason string) {
		if len(invalid) < 10 {
			invalid = append(invalid, fmt.Sprintf("第 %d 条：%s", idx+1, reason))
		}
	}

	for idx, raw := range pack.entries {
		entry := normalizeEntry(raw)
		if isAdultContent(entry.system, entry.category, entry.name) {
			recordInvalid(idx, "包含受限成人内容，已自动拦截")
			continue
		}
		if entry.key == "" || entry.name == "" {
			recordInvalid(idx, "缺少 ID 或名称")
			continue
		}
		if seen[entry.key] {
			recordInvalid(idx, "ID 重复："+entry.key)
			continue
		}
		remoteImage, err := s.resolvePreviewRemotePath(base, entry.image)
		if err != nil || remoteImage == "" {
			reason := "缺少原图路径"
			if err != nil {
				reason = err.Error()
			}
			recordInvalid(idx, reason)
			continue
		}
		if _, err := s.resolvePreviewRemotePath(base, entry.thumb); err != nil {
			recordInvalid(idx, err.Error())
			continue
		}
		seen[entry.key] = true
		pos, ok := systemIndex[entry.system]
		if !ok {
			pos = len(systems)
			systemIndex[entry.system] = pos
			systems = append(systems, dto.PreviewSystem{Name: entry.system})
		}
		systems[pos].Count++
	}

	return dto.ImportPreviewResult{
		Format:  pack.format,
		Source:  toSourceView(pack.source),
		Total:   len(pack.entries),
		Systems: systems,
		Invalid: invalid,
	}, nil
}

// sortSourceStride 给每个导入来源预留一段排序号，同一来源追加体系时保持相对顺序稳定。
const sortSourceStride = 100000

func (s *Service) sourceSortBase(ctx context.Context, existing map[string]model.PoseLibraryItem, orders map[string]int) (int, error) {
	found := false
	base := 0
	for key, item := range existing {
		candidate := item.SortOrder - orders[key]
		if !found || candidate < base {
			base, found = candidate, true
		}
	}
	if found {
		return base, nil
	}
	maxOrder, err := s.repo.MaxSortOrder(ctx)
	if err != nil {
		return 0, err
	}
	return (maxOrder/sortSourceStride + 1) * sortSourceStride, nil
}

// Import 按管理员显式勾选的体系幂等导入姿势元数据：新条目进入 pending，已有条目仅更新元数据，保留已同步对象。
func (s *Service) Import(ctx context.Context, actor userprincipal.Actor, req dto.ImportRequest) (dto.ImportResult, error) {
	if err := requirePoseAdmin(actor); err != nil {
		return dto.ImportResult{}, err
	}
	pack, err := parseImportPack(req.Data)
	if err != nil {
		return dto.ImportResult{}, err
	}
	if len(pack.entries) > maxImportItems {
		return dto.ImportResult{}, kernel.BadRequest(fmt.Sprintf("单次最多导入 %d 条姿势", maxImportItems))
	}
	baseRaw := strings.TrimSpace(req.BaseURL)
	if baseRaw == "" {
		baseRaw = pack.source.BaseURL
	}
	base, err := s.parseBaseURL(baseRaw)
	if err != nil {
		return dto.ImportResult{}, err
	}
	if base != nil {
		pack.source.BaseURL = base.String()
	} else {
		pack.source.BaseURL = ""
	}

	selected := map[string]bool{}
	for _, sys := range req.Systems {
		if sys = clip(sys, 120); sys != "" {
			if isAdultContent(sys) {
				return dto.ImportResult{}, kernel.BadRequest("包含受限成人向体系，禁止导入")
			}
			selected[sys] = true
		}
	}
	if len(selected) == 0 {
		return dto.ImportResult{}, kernel.BadRequest("请至少选择一个要导入的体系")
	}

	result := dto.ImportResult{
		Format:  pack.format,
		Total:   len(pack.entries),
		Systems: make([]dto.ImportSystem, 0),
	}
	systemIndex := map[string]int{}
	type candidate struct {
		entry       importEntry
		order       int
		remoteThumb string
		remoteImage string
	}
	candidates := make([]candidate, 0, len(pack.entries))
	seen := map[string]bool{}
	recordInvalid := func(idx int, reason string) {
		result.Skipped++
		if len(result.Invalid) < 10 {
			result.Invalid = append(result.Invalid, fmt.Sprintf("第 %d 条：%s", idx+1, reason))
		}
	}

	for idx, raw := range pack.entries {
		entry := normalizeEntry(raw)
		if isAdultContent(entry.system, entry.category, entry.name) {
			if selected[entry.system] {
				recordInvalid(idx, "包含受限成人内容，已自动拦截")
			}
			continue
		}
		pos, ok := systemIndex[entry.system]
		if !ok {
			pos = len(result.Systems)
			systemIndex[entry.system] = pos
			result.Systems = append(result.Systems, dto.ImportSystem{Name: entry.system, Imported: selected[entry.system]})
		}
		result.Systems[pos].Count++
		if !selected[entry.system] {
			continue
		}
		if entry.key == "" || entry.name == "" {
			recordInvalid(idx, "缺少 ID 或名称")
			continue
		}
		if seen[entry.key] {
			recordInvalid(idx, "ID 重复："+entry.key)
			continue
		}
		remoteImage, err := s.resolveRemoteURL(base, entry.image)
		if err != nil || remoteImage == "" {
			reason := "缺少原图路径"
			if err != nil {
				reason = err.Error()
			}
			recordInvalid(idx, reason)
			continue
		}
		remoteThumb, err := s.resolveRemoteURL(base, entry.thumb)
		if err != nil {
			recordInvalid(idx, err.Error())
			continue
		}
		seen[entry.key] = true
		candidates = append(candidates, candidate{
			entry:       entry,
			order:       idx,
			remoteThumb: remoteThumb,
			remoteImage: remoteImage,
		})
	}
	if len(candidates) == 0 {
		return dto.ImportResult{}, kernel.BadRequest("所选体系里没有可导入的有效姿势")
	}

	keys := make([]string, 0, len(candidates))
	orders := make(map[string]int, len(candidates))
	for _, item := range candidates {
		keys = append(keys, item.entry.key)
		orders[item.entry.key] = item.order
	}
	existing, err := s.repo.ItemsBySourceAndKeys(ctx, pack.source.SourceKey, keys)
	if err != nil {
		return dto.ImportResult{}, err
	}
	sortBase, err := s.sourceSortBase(ctx, existing, orders)
	if err != nil {
		return dto.ImportResult{}, err
	}

	now := time.Now().UTC()
	created := make([]model.PoseLibraryItem, 0, len(candidates))
	updated := make([]model.PoseLibraryItem, 0)
	for _, item := range candidates {
		entry := item.entry
		record, found := existing[entry.key]
		if !found {
			record = model.PoseLibraryItem{
				ID:        kernel.PrefixedID("pose"),
				SourceKey: pack.source.SourceKey,
				ItemKey:   entry.key,
				Enabled:   true,
				Status:    dto.StatusPending,
				CreatedAt: now,
			}
		}
		record.GroupKey = clip(pack.source.SourceKey+":"+entry.group, 128)
		record.Code = entry.code
		record.SystemName = entry.system
		record.Category = entry.category
		record.Name = entry.name
		record.Angle = entry.angle
		record.Keywords = normalizeKeywords("", entry.keywords...)
		record.SortOrder = sortBase + item.order
		record.SourceThumbURL = item.remoteThumb
		record.SourceImageURL = item.remoteImage
		record.UpdatedAt = now
		if record.Status == dto.StatusFailed {
			record.Status = dto.StatusPending
			record.ErrorMessage = ""
		}
		if found {
			updated = append(updated, record)
		} else {
			created = append(created, record)
		}
	}

	source := pack.source
	source.ID = kernel.PrefixedID("psrc")
	source.CreatedAt = now
	source.UpdatedAt = now
	if err := s.repo.SaveImport(ctx, &source, created, updated, func(tx *gorm.DB) error {
		return audit.AppendAdminAudit(tx, actor.ID, "pose_library.source.import", string(audit.TargetTypePoseLibrarySource), source.SourceKey,
			fmt.Sprintf("导入姿势库来源 %s：新增 %d，更新 %d，跳过 %d", source.Name, len(created), len(updated), result.Skipped),
			map[string]any{
				"format":  result.Format,
				"created": len(created),
				"updated": len(updated),
				"skipped": result.Skipped,
				"systems": req.Systems,
			})
	}); err != nil {
		return dto.ImportResult{}, err
	}
	result.Source = toSourceView(source)
	result.Created = len(created)
	result.Updated = len(updated)
	return result, nil
}
