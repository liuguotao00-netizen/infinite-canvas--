package application

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"sort"
	"strings"
	"time"

	channelssvc "mfncanvas/internal/modules/channels/service"
	settingsservice "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/shared/protocol"
)

// RequestProtocolHistoryRecord 是协议历史发行版投影（由 pluginruntime 适配）。
type RequestProtocolHistoryRecord struct {
	Version  string
	SHA256   string
	Manifest protocol.Manifest
}

// RequestProtocolRecord 是插件运行时中的协议插件快照投影。
type RequestProtocolRecord struct {
	Raw          json.RawMessage
	SHA256       string
	Source       string
	Status       string
	UpdatedAt    time.Time
	Editable     bool
	UpstreamKind string
	History      []RequestProtocolHistoryRecord
}

// PublishedRequestProtocol 是发布声明式请求协议后的结果投影。
type PublishedRequestProtocol struct {
	ID       string
	Version  string
	SHA256   string
	Status   string
	Manifest protocol.Manifest
}

// AdminCheckRequestProtocol 校验声明式请求协议的请求/响应映射（不发起网络请求）。
func (svc Service) AdminCheckRequestProtocol(ctx context.Context, actor Actor, check channelssvc.RequestProtocolCheck) (*channelssvc.RequestProtocolCheckResult, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	return checkDeclarativeRequestProtocol(ctx, check)
}

func checkDeclarativeRequestProtocol(ctx context.Context, check channelssvc.RequestProtocolCheck) (*channelssvc.RequestProtocolCheckResult, error) {
	manifest, adapter, err := channelssvc.ManagedRequestProtocol(check.Manifest)
	if err != nil {
		return nil, err
	}
	// 通过生产适配器构建并解析，不执行请求、不解析渠道凭据、不下载 URL。
	sampleExtra := make(map[string]any, len(check.Request.Extra)+1)
	maps.Copy(sampleExtra, check.Request.Extra)
	sampleExtra["idempotencyKey"] = "00000000-0000-4000-8000-000000000001"
	check.Request.Extra = sampleExtra
	create, err := adapter.BuildCreate(ctx, protocol.RequestContext{BaseURL: "https://example.com", Request: check.Request})
	if err != nil {
		return nil, settingsservice.BadRequest("请求参数映射失败：" + err.Error())
	}
	if err := create.Validate(); err != nil {
		return nil, settingsservice.BadRequest("创建请求无效：" + err.Error())
	}
	result := &channelssvc.RequestProtocolCheckResult{Create: create, Warnings: []string{}}
	taskID := strings.TrimSpace(check.TaskID)
	if taskID == "" {
		taskID = "example-task"
	}
	pollContext := protocol.PollContext{BaseURL: "https://example.com", Model: check.Request.Model, Request: check.Request, TaskID: taskID}
	provider := manifest.Contributes.Providers[0]
	if provider.Poll != nil {
		poll, err := adapter.BuildPoll(ctx, pollContext)
		if err != nil {
			return nil, settingsservice.BadRequest("查询接口映射失败：" + err.Error())
		}
		if err := poll.Validate(); err != nil {
			return nil, settingsservice.BadRequest("查询请求无效：" + err.Error())
		}
		result.Poll = &poll
	}
	if provider.Result != nil {
		resultAdapter, ok := adapter.(protocol.ResultAdapter)
		if !ok {
			return nil, settingsservice.BadRequest("当前协议不支持独立下载接口")
		}
		download, err := resultAdapter.BuildResult(ctx, pollContext)
		if err != nil {
			return nil, settingsservice.BadRequest("下载接口映射失败：" + err.Error())
		}
		if err := download.Validate(); err != nil {
			return nil, settingsservice.BadRequest("下载请求无效：" + err.Error())
		}
		result.Download = &download
		result.Warnings = append(result.Warnings, "独立下载接口仅校验请求映射，文件下载仍需用已有任务联调")
	}
	if len(check.Response) == 0 {
		return nil, settingsservice.BadRequest("请提供示例响应，验证任务状态和结果解析")
	}
	if !json.Valid(check.Response) || len(check.Response) > protocol.PluginManifestMaxBytes {
		return nil, settingsservice.BadRequest("示例响应不是有效 JSON，或超出大小限制")
	}
	var status protocol.Status
	var output *protocol.Result
	switch check.Phase {
	case "create":
		parsed, err := adapter.ParseCreate(ctx, check.Response)
		if err != nil {
			return nil, settingsservice.BadRequest("创建响应解析失败：" + err.Error())
		}
		result.Parsed, status, output = parsed, parsed.Status, parsed.Result
		if (status == protocol.StatusPending || status == protocol.StatusProcessing) && (parsed.TaskID == "" || provider.Poll == nil) {
			return nil, settingsservice.BadRequest("异步创建响应缺少任务 ID，或尚未配置查询接口")
		}
	case "poll":
		if provider.Poll == nil {
			return nil, settingsservice.BadRequest("当前协议没有查询接口，请校验创建响应")
		}
		parsed, err := adapter.ParsePoll(ctx, pollContext, check.Response)
		if err != nil {
			return nil, settingsservice.BadRequest("查询响应解析失败：" + err.Error())
		}
		result.Parsed, status, output = parsed, parsed.Status, parsed.Result
	default:
		return nil, settingsservice.BadRequest("响应阶段只支持 create 或 poll")
	}
	capability := ""
	if len(provider.Capabilities) > 0 {
		capability = string(provider.Capabilities[0])
	}
	if status == protocol.StatusSucceeded && !protocolResultHasOutput(capability, output) && provider.Result == nil {
		return nil, settingsservice.BadRequest("示例响应表示成功，但没有解析出作品内容或地址，请检查结果映射")
	}
	if status == protocol.StatusFailed || status == protocol.StatusCancelled {
		result.Warnings = append(result.Warnings, "示例响应被识别为失败或取消，请确认这是预期结果")
	}
	return result, nil
}

func protocolResultHasOutput(mode string, result *protocol.Result) bool {
	if result == nil {
		return false
	}
	switch strings.TrimSpace(mode) {
	case "text":
		return strings.TrimSpace(result.Text) != ""
	case "image":
		return len(result.Images) > 0
	case "video":
		return len(result.Videos) > 0
	case "audio":
		return len(result.Audios) > 0
	default:
		return false
	}
}

func singleProviderManifest(base protocol.Manifest, provider protocol.ManifestProvider) protocol.Manifest {
	scoped := base
	// 管理端列表/回读不需要内嵌大段说明文档（编辑器不使用该字段），剥离可避免响应膨胀到数 MB。
	scoped.Metadata.Documentation = ""
	if strings.TrimSpace(scoped.APIVersion) == "" {
		scoped.APIVersion = "yingce.plugin/v2"
	}
	scoped.Contributes = protocol.ManifestContributions{Providers: []protocol.ManifestProvider{provider}}
	return scoped
}

// AdminRequestProtocols 返回协议管理列表（附当前渠道模型绑定与发行版历史）。
func (svc Service) AdminRequestProtocols(actor Actor) ([]channelssvc.RequestProtocolView, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	if svc.deps.RequestProtocolRecords == nil {
		return []channelssvc.RequestProtocolView{}, nil
	}
	items := []channelssvc.RequestProtocolView{}
	for _, record := range svc.deps.RequestProtocolRecords() {
		var manifest protocol.Manifest
		if err := json.Unmarshal(record.Raw, &manifest); err != nil {
			continue
		}
		editable := record.Editable && channelssvc.IsEditableDeclarativeProtocolManifest(manifest)
		for _, provider := range manifest.Contributes.Providers {
			currentManifest := singleProviderManifest(manifest, provider)
			releases := []channelssvc.RequestProtocolRelease{{
				Version:  manifest.Metadata.Version,
				SHA256:   record.SHA256,
				Current:  true,
				Manifest: currentManifest,
				Bindings: []channelssvc.RequestProtocolBinding{},
			}}
			for _, archived := range record.History {
				for _, archivedProvider := range archived.Manifest.Contributes.Providers {
					if archivedProvider.ID == provider.ID {
						releases = append(releases, channelssvc.RequestProtocolRelease{
							Version:  archived.Version,
							SHA256:   archived.SHA256,
							Current:  false,
							Manifest: singleProviderManifest(archived.Manifest, archivedProvider),
							Bindings: []channelssvc.RequestProtocolBinding{},
						})
						break
					}
				}
			}
			upstreamKind := record.UpstreamKind
			if upstreamKind == "" {
				upstreamKind = record.Source
			}
			items = append(items, channelssvc.RequestProtocolView{
				ID:           manifest.Metadata.ID,
				ProviderID:   provider.ID,
				Version:      manifest.Metadata.Version,
				SHA256:       record.SHA256,
				Source:       record.Source,
				UpstreamKind: upstreamKind,
				ReadOnly:     !(editable && manifest.Metadata.ID == provider.ID),
				Enabled:      record.Status == "enabled",
				UpdatedAt:    record.UpdatedAt,
				Manifest:     currentManifest,
				Bindings:     []channelssvc.RequestProtocolBinding{},
				Releases:     releases,
			})
		}
	}
	providerIDs := make([]string, 0, len(items))
	for _, item := range items {
		providerIDs = append(providerIDs, item.ProviderID)
	}
	bindings, err := channelssvc.ChannelModelsForRequestProtocols(svc.store, providerIDs)
	if err != nil {
		return nil, err
	}
	for index := range items {
		for _, binding := range bindings {
			if binding.Protocol != items[index].ProviderID {
				continue
			}
			entry := channelssvc.RequestProtocolBinding{
				ChannelID:       binding.ChannelID,
				ModelID:         binding.ModelID,
				ModelKey:        binding.ModelKey,
				ProtocolRelease: binding.ProtocolRelease,
			}
			items[index].Bindings = append(items[index].Bindings, entry)
			for releaseIndex := range items[index].Releases {
				release := &items[index].Releases[releaseIndex]
				if binding.ProtocolRelease == release.SHA256 || (binding.ProtocolRelease == "" && release.Current) {
					release.Bindings = append(release.Bindings, entry)
				}
			}
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].ReadOnly != items[j].ReadOnly {
			return !items[i].ReadOnly
		}
		if items[i].ID == items[j].ID {
			return items[i].ProviderID < items[j].ProviderID
		}
		return items[i].ID < items[j].ID
	})
	return items, nil
}

// AdminPublishRequestProtocol 校验、发布声明式请求协议新版本并回读。
func (svc Service) AdminPublishRequestProtocol(ctx context.Context, actor Actor, request channelssvc.PublishRequestProtocolRequest) (*channelssvc.RequestProtocolView, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	if _, err := svc.AdminCheckRequestProtocol(ctx, actor, request.Check); err != nil {
		return nil, err
	}
	if !channelssvc.RequestProtocolIDPattern.MatchString(request.ID) {
		return nil, settingsservice.BadRequest("协议标识需以小写字母开头，使用小写字母、数字和连字符，最多 40 位")
	}
	expectedSHA256 := strings.ToLower(strings.TrimSpace(request.ExpectedSHA256))
	if expectedSHA256 != "" {
		if decoded, err := hex.DecodeString(expectedSHA256); err != nil || len(decoded) != 32 {
			return nil, settingsservice.BadRequest("期望的协议包摘要格式无效")
		}
	}
	if svc.deps.PublishDeclarativeProtocol == nil {
		return nil, errors.New("协议发布端口尚未接入")
	}
	installed, err := svc.deps.PublishDeclarativeProtocol(actor.ID, request.ID, expectedSHA256, func(nextVersion string) ([]byte, error) {
		manifest, _, err := channelssvc.ManagedRequestProtocol(request.Check.Manifest)
		if err != nil {
			return nil, err
		}
		oldID := manifest.Contributes.Providers[0].ID
		manifest.APIVersion = "yingce.plugin/v2"
		manifest.Metadata.ID = request.ID
		manifest.Metadata.Version = nextVersion
		manifest.Metadata.Enabled = true
		manifest.Permissions = channelssvc.NormalizeDeclarativeProtocolPermissions(manifest.Permissions)
		manifest.Runtime.Backend = "declarative"
		manifest.Contributes.Providers[0].ID = request.ID
		raw, err := json.Marshal(manifest)
		if err != nil {
			return nil, err
		}
		check := request.Check
		if oldID != "" && oldID != request.ID {
			var tree any
			if err := json.Unmarshal(raw, &tree); err != nil {
				return nil, err
			}
			channelssvc.RenameProtocolReferences(tree, oldID, request.ID)
			raw, err = json.Marshal(tree)
			if err != nil {
				return nil, err
			}
			if values, exists := check.Request.ProviderOptions[oldID]; exists {
				cloned := make(map[string]map[string]any, len(check.Request.ProviderOptions))
				for key, value := range check.Request.ProviderOptions {
					cloned[key] = value
				}
				delete(cloned, oldID)
				cloned[request.ID] = values
				check.Request.ProviderOptions = cloned
			}
		}
		check.Manifest = raw
		if _, err := checkDeclarativeRequestProtocol(ctx, check); err != nil {
			return nil, err
		}
		return channelssvc.PackDeclarativeProtocolPlugin(raw)
	})
	if err != nil {
		return nil, err
	}
	svc.InvalidateCatalog()
	_ = svc.appendAudit(map[string]any{"version": installed.Version, "sha256": installed.SHA256}, actor.ID, "request_protocol.publish", "plugin", request.ID, "发布请求协议版本")
	items, err := svc.AdminRequestProtocols(actor)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if item.ID == request.ID && item.ProviderID == request.ID {
			return &item, nil
		}
	}
	return nil, fmt.Errorf("请求协议发布后未能回读")
}
