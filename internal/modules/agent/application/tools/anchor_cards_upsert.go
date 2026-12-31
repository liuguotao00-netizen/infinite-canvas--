package tools

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/shared/adcompliance"
	"mfncanvas/internal/shared/anchorcard"
)

// upsertCharacterCardNode 创建或更新画布角色卡节点，并通过冻结同步载荷在批准执行后写入跨画布角色卡库。
// 新建强制绑定当前画布已就绪且归属当前用户的图片节点，拒绝无图空壳卡；预览阶段零写卡库表。
func (r *Registry) upsertCharacterCardNode(execCtx *ExecContext, args map[string]any) (map[string]any, bool, error) {
	if r.deps.anchorCards == nil {
		return map[string]any{
			"ok": false, "code": "anchor_cards_unavailable", "message": "角色卡/商品卡库能力未配置",
			"errorClass": "upstream_failure", "retryable": false, "requiredAction": "report_to_user",
		}, false, nil
	}
	name := stringArg(args, "name")
	if name == "" {
		return errorResult("invalid_arguments", "角色名称 name 不能为空"), false, nil
	}
	targetNodeID := stringArg(args, "nodeId")
	imageNodeID := stringArg(args, "imageNodeId")
	audioNodeID := stringArg(args, "audioNodeId")
	voiceID := stringArg(args, "voiceId")

	return r.applyCanvasWrite(execCtx, func(project projectSnapshot) (writeOutcome, error) {
		var existingNode map[string]any
		var card anchorcard.CharacterCard
		var existingSourceCardID string
		var existingSourceRev int
		anchorSourceIDs := make([]string, 0, 2)

		if targetNodeID != "" {
			existingNode = findNode(project.Nodes, targetNodeID)
			if existingNode == nil {
				return writeOutcome{result: nodeNotFound(targetNodeID)}, nil
			}
			if nodeTypeOf(existingNode) != "character" {
				return writeOutcome{}, fmt.Errorf("节点 %s 类型为 %s，不是 character 角色卡节点", targetNodeID, nodeTypeOf(existingNode))
			}
			if locked, _ := metadataOf(existingNode)["locked"].(bool); locked {
				return writeOutcome{result: map[string]any{
					"ok": false, "code": "node_locked", "message": "角色卡节点已锁定，无法修改",
					"errorClass": "state_conflict", "retryable": false, "requiredAction": "report_to_user",
				}}, nil
			}
			card, _ = anchorcard.CharacterFromNode(existingNode)
			existingSourceCardID = stringValue(metadataOf(existingNode)["sourceCardId"])
			existingSourceRev, _ = metadataIntValue(metadataOf(existingNode), "sourceCardRevision")
		}

		// 1) 应用文本字段覆盖（仅当入参显式携带对应字段时覆盖，避免更新时误清空未传字段）。
		card.Name = name
		applyOptionalString(args, "role", &card.Role)
		applyOptionalString(args, "gender", &card.Gender)
		applyOptionalString(args, "age", &card.Age)
		applyOptionalString(args, "personality", &card.Personality)
		applyOptionalString(args, "appearance", &card.Appearance)
		applyOptionalString(args, "bodyStyle", &card.BodyStyle)
		applyOptionalString(args, "clothing", &card.Clothing)
		applyOptionalString(args, "props", &card.Props)
		applyOptionalString(args, "consistencyLock", &card.ConsistencyLock)
		applyOptionalString(args, "multiViewPrompt", &card.MultiViewPrompt)
		applyOptionalString(args, "voiceLanguage", &card.VoiceLanguage)
		applyOptionalString(args, "voiceAge", &card.VoiceAge)
		applyOptionalString(args, "voiceTimbre", &card.VoiceTimbre)
		if _, has := args["aliases"]; has {
			card.Aliases = stringListArg(args, "aliases")
		}

		// 2) 解析并校验画布图片节点 -> 服装造型槽位（强制 resource:<id>）。
		checks := make([]agentdto.AnchorMediaResourceCheck, 0, 4)
		existingOutfitByID := make(map[string]anchorcard.CharacterOutfit, len(card.Outfits))
		for _, o := range card.Outfits {
			existingOutfitByID[o.ID] = o
		}

		rawOutfits, hasOutfits := args["outfits"].([]any)
		if hasOutfits {
			nextOutfits := make([]anchorcard.CharacterOutfit, 0, min(len(rawOutfits), anchorcard.MaxCharacterOutfits))
			for idx, item := range rawOutfits {
				if len(nextOutfits) >= anchorcard.MaxCharacterOutfits {
					break
				}
				m, _ := item.(map[string]any)
				if m == nil {
					continue
				}
				oid := stringArg(m, "id")
				if oid == "" {
					oid = fmt.Sprintf("outfit-%d", idx+1)
				}
				label := stringArg(m, "label")
				if label == "" {
					label = fmt.Sprintf("造型 %d", idx+1)
				}
				outfit := existingOutfitByID[oid]
				outfit.ID = oid
				outfit.Label = label
				if _, hasPrompt := m["prompt"]; hasPrompt {
					outfit.Prompt = stringArg(m, "prompt")
				}
				if refNodeID := stringArg(m, "imageNodeId"); refNodeID != "" {
					sk, preview, errRes := resolveReadyCanvasMediaNode(project.Nodes, refNodeID, "image")
					if errRes != nil {
						return writeOutcome{result: errRes}, nil
					}
					outfit.StorageKey = sk
					outfit.PreviewURL = preview
					checks = append(checks, agentdto.AnchorMediaResourceCheck{StorageKey: sk, ExpectedKind: "image"})
					anchorSourceIDs = append(anchorSourceIDs, refNodeID)
				}
				nextOutfits = append(nextOutfits, outfit)
			}
			card.Outfits = nextOutfits
		}

		if imageNodeID != "" {
			sk, preview, errRes := resolveReadyCanvasMediaNode(project.Nodes, imageNodeID, "image")
			if errRes != nil {
				return writeOutcome{result: errRes}, nil
			}
			checks = append(checks, agentdto.AnchorMediaResourceCheck{StorageKey: sk, ExpectedKind: "image"})
			anchorSourceIDs = append(anchorSourceIDs, imageNodeID)
			if len(card.Outfits) == 0 {
				card.Outfits = []anchorcard.CharacterOutfit{{
					ID: "outfit-1", Label: "默认造型", StorageKey: sk, PreviewURL: preview,
				}}
				card.SelectedOutfitID = "outfit-1"
			} else {
				// 快捷更新当前选中造型（或首套造型）的图像资源。
				updated := false
				for i := range card.Outfits {
					if card.Outfits[i].ID == card.SelectedOutfitID || (card.SelectedOutfitID == "" && i == 0) {
						card.Outfits[i].StorageKey = sk
						card.Outfits[i].PreviewURL = preview
						updated = true
						break
					}
				}
				if !updated {
					card.Outfits[0].StorageKey = sk
					card.Outfits[0].PreviewURL = preview
				}
			}
		}

		if sel := stringArg(args, "selectedOutfitId"); sel != "" {
			card.SelectedOutfitID = sel
		}

		// 3) 可选绑定画布音频节点或个人音色库。
		if audioNodeID != "" {
			sk, preview, errRes := resolveReadyCanvasMediaNode(project.Nodes, audioNodeID, "audio")
			if errRes != nil {
				return writeOutcome{result: errRes}, nil
			}
			checks = append(checks, agentdto.AnchorMediaResourceCheck{StorageKey: sk, ExpectedKind: "audio"})
			card.VoiceSampleResourceKey = sk
			card.VoiceSampleURL = preview
			if card.VoiceName == "" {
				if audioNode := findNode(project.Nodes, audioNodeID); audioNode != nil {
					card.VoiceName = nodeTitleOf(audioNode)
				}
				if card.VoiceName == "" {
					card.VoiceName = "绑定音色"
				}
			}
		} else if voiceID != "" {
			info, err := r.deps.anchorCards.ResolveUserVoice(execCtx.Ctx, execCtx.UserID, voiceID)
			if err != nil {
				return writeOutcome{result: errorResult("voice_not_found", err.Error())}, nil
			}
			card.VoiceID = info.VoiceID
			card.VoiceName = info.VoiceName
			if info.SampleResourceKey != "" {
				card.VoiceSampleResourceKey = info.SampleResourceKey
			}
			if info.SampleURL != "" {
				card.VoiceSampleURL = info.SampleURL
			}
		}

		card = anchorcard.NormalizeCharacterCard(card)

		// 4) 强约束：新建角色卡必须包含至少 1 套携带有效 resource:<id> 的造型图，严禁空壳卡入库。
		activeImgs := anchorcard.ActiveImagesFromCharacter(card)
		if targetNodeID == "" && (len(activeImgs) == 0 || !strings.HasPrefix(activeImgs[0].StorageKey, "resource:")) {
			return writeOutcome{result: map[string]any{
				"ok":             false,
				"code":           "image_reference_required",
				"message":        "新建角色卡必须绑定当前画布上已就绪的人物/定妆照图片节点（imageNodeId 或 outfits[].imageNodeId），禁止创建无图空壳卡；如暂无定妆照，请先调用 generate_image 生成后再建卡。",
				"errorClass":     "invalid_arguments",
				"retryable":      false,
				"requiredAction": "fix_arguments",
			}}, nil
		}

		if len(checks) > 0 {
			if err := r.deps.anchorCards.VerifyMediaResources(execCtx.Ctx, execCtx.UserID, checks); err != nil {
				return writeOutcome{result: map[string]any{
					"ok": false, "code": "resource_unavailable", "message": err.Error(),
					"errorClass": "permission_violation", "retryable": false, "requiredAction": "report_to_user",
				}}, nil
			}
		}

		// 5) 构造确定性卡库同步载荷（预览阶段零写卡库，批准认领后由统一提交路径幂等写入）。
		cardID, nextRev, isCreate, err := r.planCardSyncIdentity(execCtx, "character", existingSourceCardID, existingSourceRev)
		if err != nil {
			return writeOutcome{result: stateConflictResult(err.Error(), project.Revision)}, nil
		}
		coverKey := ""
		if len(activeImgs) > 0 {
			coverKey = activeImgs[0].StorageKey
		}
		defBytes, _ := json.Marshal(anchorcard.CharacterToMap(card))
		syncPayload := &agentdto.FrozenAnchorCardSync{
			Kind: "character",
			Character: &agentdto.SaveAnchorCharacterCardRequest{
				UserID:           execCtx.UserID,
				CardID:           cardID,
				Create:           isCreate,
				ExpectedRevision: existingSourceRev,
				Name:             card.Name,
				Role:             card.Role,
				CoverStorageKey:  coverKey,
				SelectedOutfitID: card.SelectedOutfitID,
				VoiceID:          card.VoiceID,
				Definition:       defBytes,
			},
		}

		cardMap := anchorcard.CharacterToMap(card)
		summaryText := anchorcard.BuildCharacterSummary(card)

		if existingNode != nil {
			existingMeta := metadataOf(existingNode)
			patch := map[string]any{
				"title":                       card.Name,
				"metadata.characterCard":      cardMap,
				"metadata.sourceCardId":       cardID,
				"metadata.sourceCardRevision": nextRev,
				"metadata.cardSyncPolicy":     "pinned",
				"metadata.content":            summaryText,
			}
			before := map[string]any{
				"title":                       nodeTitleOf(existingNode),
				"metadata.characterCard":      existingValue(existingMeta, "characterCard"),
				"metadata.sourceCardId":       existingValue(existingMeta, "sourceCardId"),
				"metadata.sourceCardRevision": existingValue(existingMeta, "sourceCardRevision"),
				"metadata.cardSyncPolicy":     existingValue(existingMeta, "cardSyncPolicy"),
				"metadata.content":            existingValue(existingMeta, "content"),
			}
			updated := cloneObject(existingNode)
			updated["title"] = card.Name
			updatedMeta := metadataOf(updated)
			updatedMeta["characterCard"] = cardMap
			updatedMeta["sourceCardId"] = cardID
			updatedMeta["sourceCardRevision"] = nextRev
			updatedMeta["cardSyncPolicy"] = "pinned"
			updatedMeta["content"] = summaryText
			return writeOutcome{
				ops:            []map[string]any{{"type": "patch_node", "id": targetNodeID, "patch": patch, "before": before}},
				nodeIDs:        []string{targetNodeID},
				anchorCardSync: syncPayload,
				result: map[string]any{
					"ok":                 true,
					"action":             "updated",
					"nodeId":             targetNodeID,
					"type":               "character",
					"title":              card.Name,
					"sourceCardId":       cardID,
					"sourceCardRevision": nextRev,
					"node":               nodeDetailSummary(updated),
				},
			}, nil
		}

		size := agentservice.NodeSize("character")
		center := agentservice.NextNodeCenter(layoutNodes(project.Nodes), uniqueStrings(anchorSourceIDs), "character", &size, canvasCenterFromProjectRaw(project))
		nodeID := newID("character")
		node := map[string]any{
			"id":       nodeID,
			"type":     "character",
			"title":    card.Name,
			"position": map[string]any{"x": center.X - size.Width/2, "y": center.Y - size.Height/2},
			"width":    size.Width,
			"height":   size.Height,
			"metadata": map[string]any{
				"characterCard":      cardMap,
				"sourceCardId":       cardID,
				"sourceCardRevision": nextRev,
				"cardSyncPolicy":     "pinned",
				"content":            summaryText,
				"status":             "idle",
			},
		}
		return writeOutcome{
			ops:            []map[string]any{{"type": "create_node", "node": node}},
			nodeIDs:        []string{nodeID},
			anchorCardSync: syncPayload,
			result: map[string]any{
				"ok":                 true,
				"action":             "created",
				"nodeId":             nodeID,
				"type":               "character",
				"title":              card.Name,
				"sourceCardId":       cardID,
				"sourceCardRevision": nextRev,
				"node":               nodeDetailSummary(node),
			},
		}, nil
	})
}

// upsertProductCardNode 创建或更新画布商品卡节点，批准后同步写入跨画布商品卡库。
// 回传广告法 complianceWarnings；新建必填 1-5 张已就绪画布图片节点。
func (r *Registry) upsertProductCardNode(execCtx *ExecContext, args map[string]any) (map[string]any, bool, error) {
	if r.deps.anchorCards == nil {
		return map[string]any{
			"ok": false, "code": "anchor_cards_unavailable", "message": "角色卡/商品卡库能力未配置",
			"errorClass": "upstream_failure", "retryable": false, "requiredAction": "report_to_user",
		}, false, nil
	}
	name := stringArg(args, "name")
	if name == "" {
		return errorResult("invalid_arguments", "商品名称 name 不能为空"), false, nil
	}
	targetNodeID := stringArg(args, "nodeId")

	return r.applyCanvasWrite(execCtx, func(project projectSnapshot) (writeOutcome, error) {
		var existingNode map[string]any
		var card anchorcard.ProductCard
		var existingSourceCardID string
		var existingSourceRev int
		anchorSourceIDs := make([]string, 0, anchorcard.MaxProductImages)

		if targetNodeID != "" {
			existingNode = findNode(project.Nodes, targetNodeID)
			if existingNode == nil {
				return writeOutcome{result: nodeNotFound(targetNodeID)}, nil
			}
			if nodeTypeOf(existingNode) != "product" {
				return writeOutcome{}, fmt.Errorf("节点 %s 类型为 %s，不是 product 商品卡节点", targetNodeID, nodeTypeOf(existingNode))
			}
			if locked, _ := metadataOf(existingNode)["locked"].(bool); locked {
				return writeOutcome{result: map[string]any{
					"ok": false, "code": "node_locked", "message": "商品卡节点已锁定，无法修改",
					"errorClass": "state_conflict", "retryable": false, "requiredAction": "report_to_user",
				}}, nil
			}
			card, _ = anchorcard.ProductFromNode(existingNode)
			existingSourceCardID = stringValue(metadataOf(existingNode)["sourceCardId"])
			existingSourceRev, _ = metadataIntValue(metadataOf(existingNode), "sourceCardRevision")
		}

		card.Name = name
		applyOptionalString(args, "visualAnchor", &card.VisualAnchor)
		applyOptionalString(args, "verifiedSpecs", &card.VerifiedSpecs)
		applyOptionalString(args, "avoidClaims", &card.AvoidClaims)
		if _, has := args["sellingPoints"]; has {
			card.SellingPoints = stringListArg(args, "sellingPoints")
		}

		checks := make([]agentdto.AnchorMediaResourceCheck, 0, anchorcard.MaxProductImages)
		existingImgByID := make(map[string]anchorcard.ProductImage, len(card.Images))
		for _, img := range card.Images {
			existingImgByID[img.ID] = img
		}

		rawImages, hasImages := args["images"].([]any)
		explicitActive := false
		if hasImages {
			nextImages := make([]anchorcard.ProductImage, 0, min(len(rawImages), anchorcard.MaxProductImages))
			nextActive := make([]string, 0, min(len(rawImages), anchorcard.MaxProductImages))
			for idx, item := range rawImages {
				if len(nextImages) >= anchorcard.MaxProductImages {
					break
				}
				m, _ := item.(map[string]any)
				if m == nil {
					continue
				}
				iid := stringArg(m, "id")
				if iid == "" {
					iid = fmt.Sprintf("img-%d", idx+1)
				}
				img := existingImgByID[iid]
				img.ID = iid
				img.Angle = anchorcard.NormalizeProductAngle(stringArg(m, "angle"))
				if label := stringArg(m, "label"); label != "" {
					img.Label = label
				} else if img.Label == "" {
					img.Label = anchorcard.ProductAngleLabel(img.Angle)
				}
				if refNodeID := stringArg(m, "imageNodeId"); refNodeID != "" {
					sk, preview, errRes := resolveReadyCanvasMediaNode(project.Nodes, refNodeID, "image")
					if errRes != nil {
						return writeOutcome{result: errRes}, nil
					}
					img.StorageKey = sk
					img.PreviewURL = preview
					checks = append(checks, agentdto.AnchorMediaResourceCheck{StorageKey: sk, ExpectedKind: "image"})
					anchorSourceIDs = append(anchorSourceIDs, refNodeID)
				}
				nextImages = append(nextImages, img)
				activeVal, hasActiveFlag := boolArg(m, "active")
				if !hasActiveFlag || activeVal {
					nextActive = append(nextActive, img.ID)
				}
			}
			card.Images = nextImages
			card.ActiveImageIds = nextActive
			explicitActive = true
		}

		card = anchorcard.NormalizeProductCard(card, explicitActive || len(card.ActiveImageIds) > 0)

		activeImgs := anchorcard.ActiveImagesFromProduct(card)
		if targetNodeID == "" && (len(activeImgs) == 0 || !strings.HasPrefix(activeImgs[0].StorageKey, "resource:")) {
			return writeOutcome{result: map[string]any{
				"ok":             false,
				"code":           "image_reference_required",
				"message":        "新建商品卡必须提供 1-5 张当前画布已就绪的商品实拍/白底图片节点（images[].imageNodeId），禁止创建无图空壳卡。",
				"errorClass":     "invalid_arguments",
				"retryable":      false,
				"requiredAction": "fix_arguments",
			}}, nil
		}

		if len(checks) > 0 {
			if err := r.deps.anchorCards.VerifyMediaResources(execCtx.Ctx, execCtx.UserID, checks); err != nil {
				return writeOutcome{result: map[string]any{
					"ok": false, "code": "resource_unavailable", "message": err.Error(),
					"errorClass": "permission_violation", "retryable": false, "requiredAction": "report_to_user",
				}}, nil
			}
		}

		// 扫描卖点、规格与视觉锚点中的广告法极限词/虚假功效词。
		scanEntries := make([]adcompliance.TextEntry, 0, len(card.SellingPoints)+2)
		for i, sp := range card.SellingPoints {
			scanEntries = append(scanEntries, adcompliance.TextEntry{Field: fmt.Sprintf("sellingPoints[%d]", i), Text: sp})
		}
		if card.VerifiedSpecs != "" {
			scanEntries = append(scanEntries, adcompliance.TextEntry{Field: "verifiedSpecs", Text: card.VerifiedSpecs})
		}
		if card.VisualAnchor != "" {
			scanEntries = append(scanEntries, adcompliance.TextEntry{Field: "visualAnchor", Text: card.VisualAnchor})
		}
		warnings := adcompliance.ScanTexts(scanEntries)

		cardID, nextRev, isCreate, err := r.planCardSyncIdentity(execCtx, "product", existingSourceCardID, existingSourceRev)
		if err != nil {
			return writeOutcome{result: stateConflictResult(err.Error(), project.Revision)}, nil
		}
		coverKey := ""
		if len(activeImgs) > 0 {
			coverKey = activeImgs[0].StorageKey
		}
		defBytes, _ := json.Marshal(anchorcard.ProductToMap(card))
		syncPayload := &agentdto.FrozenAnchorCardSync{
			Kind: "product",
			Product: &agentdto.SaveAnchorProductCardRequest{
				UserID:           execCtx.UserID,
				CardID:           cardID,
				Create:           isCreate,
				ExpectedRevision: existingSourceRev,
				Name:             card.Name,
				CoverStorageKey:  coverKey,
				Definition:       defBytes,
			},
		}

		cardMap := anchorcard.ProductToMap(card)
		summaryText := anchorcard.BuildProductSummary(card)

		buildResult := func(action, nodeID string, node map[string]any) map[string]any {
			res := map[string]any{
				"ok":                 true,
				"action":             action,
				"nodeId":             nodeID,
				"type":               "product",
				"title":              card.Name,
				"sourceCardId":       cardID,
				"sourceCardRevision": nextRev,
				"node":               nodeDetailSummary(node),
			}
			if len(warnings) > 0 {
				res["complianceWarnings"] = warnings
			}
			return res
		}

		if existingNode != nil {
			existingMeta := metadataOf(existingNode)
			patch := map[string]any{
				"title":                       card.Name,
				"metadata.productCard":        cardMap,
				"metadata.sourceCardId":       cardID,
				"metadata.sourceCardRevision": nextRev,
				"metadata.cardSyncPolicy":     "pinned",
				"metadata.content":            summaryText,
			}
			before := map[string]any{
				"title":                       nodeTitleOf(existingNode),
				"metadata.productCard":        existingValue(existingMeta, "productCard"),
				"metadata.sourceCardId":       existingValue(existingMeta, "sourceCardId"),
				"metadata.sourceCardRevision": existingValue(existingMeta, "sourceCardRevision"),
				"metadata.cardSyncPolicy":     existingValue(existingMeta, "cardSyncPolicy"),
				"metadata.content":            existingValue(existingMeta, "content"),
			}
			updated := cloneObject(existingNode)
			updated["title"] = card.Name
			updatedMeta := metadataOf(updated)
			updatedMeta["productCard"] = cardMap
			updatedMeta["sourceCardId"] = cardID
			updatedMeta["sourceCardRevision"] = nextRev
			updatedMeta["cardSyncPolicy"] = "pinned"
			updatedMeta["content"] = summaryText
			return writeOutcome{
				ops:            []map[string]any{{"type": "patch_node", "id": targetNodeID, "patch": patch, "before": before}},
				nodeIDs:        []string{targetNodeID},
				anchorCardSync: syncPayload,
				result:         buildResult("updated", targetNodeID, updated),
			}, nil
		}

		size := agentservice.NodeSize("product")
		center := agentservice.NextNodeCenter(layoutNodes(project.Nodes), uniqueStrings(anchorSourceIDs), "product", &size, canvasCenterFromProjectRaw(project))
		nodeID := newID("product")
		node := map[string]any{
			"id":       nodeID,
			"type":     "product",
			"title":    card.Name,
			"position": map[string]any{"x": center.X - size.Width/2, "y": center.Y - size.Height/2},
			"width":    size.Width,
			"height":   size.Height,
			"metadata": map[string]any{
				"productCard":        cardMap,
				"sourceCardId":       cardID,
				"sourceCardRevision": nextRev,
				"cardSyncPolicy":     "pinned",
				"content":            summaryText,
				"status":             "idle",
			},
		}
		return writeOutcome{
			ops:            []map[string]any{{"type": "create_node", "node": node}},
			nodeIDs:        []string{nodeID},
			anchorCardSync: syncPayload,
			result:         buildResult("created", nodeID, node),
		}, nil
	})
}

// planCardSyncIdentity 决定本次冻结同步是确定性新建（revision=1）还是对已有联库卡片做乐观锁更新（revision+1）。
func (r *Registry) planCardSyncIdentity(execCtx *ExecContext, kind, existingCardID string, existingRev int) (string, int, bool, error) {
	if existingCardID != "" {
		// 核验卡库记录当前真实版本，避免节点被长期 pinned 后持陈旧 revision 写入产生静默覆盖。
		current, err := r.deps.anchorCards.GetCard(execCtx.Ctx, execCtx.UserID, kind, existingCardID)
		if err == nil && current.ID != "" {
			if existingRev > 0 && current.Revision != existingRev {
				return "", 0, false, fmt.Errorf("跨画布卡片 %s 已被其他画布更新（当前版本 v%d，画布快照 v%d），请先核对后再更新", existingCardID, current.Revision, existingRev)
			}
			return current.ID, current.Revision + 1, false, nil
		}
	}
	prefix := "ccard_"
	if kind == "product" {
		prefix = "pcard_"
	}
	seed := strings.TrimSpace(execCtx.RunID) + ":" + strings.TrimSpace(execCtx.CallID) + ":" + kind
	var suffix string
	if strings.TrimSpace(execCtx.RunID) != "" || strings.TrimSpace(execCtx.CallID) != "" {
		sum := sha256.Sum256([]byte(seed))
		suffix = hex.EncodeToString(sum[:12])
	} else {
		raw := newID("card")
		sum := sha256.Sum256([]byte(raw))
		suffix = hex.EncodeToString(sum[:12])
	}
	return prefix + suffix, 1, true, nil
}

// resolveReadyCanvasMediaNode 校验画布节点存在、类型匹配、未处于 loading/failed 且持有合法 resource:<id>。
func resolveReadyCanvasMediaNode(nodes []map[string]any, nodeID, expectedKind string) (string, string, map[string]any) {
	node := findNode(nodes, nodeID)
	if node == nil {
		return "", "", nodeNotFound(nodeID)
	}
	nodeType := nodeTypeOf(node)
	validType := false
	switch expectedKind {
	case "image":
		validType = nodeType == "image" || nodeType == "panorama"
	case "audio":
		validType = nodeType == "audio"
	}
	if !validType {
		return "", "", errorResult("invalid_node_type", fmt.Sprintf("节点 %s 类型为 %s，不符合期望类型 %s", nodeID, nodeType, expectedKind))
	}
	meta := metadataOf(node)
	status := strings.ToLower(stringValue(meta["status"]))
	if status == "loading" || status == "error" || status == "failed" {
		return "", "", errorResult("media_not_ready", fmt.Sprintf("节点 %s 当前状态为 %s，尚未生成就绪，不能绑定到卡片", nodeID, status))
	}
	storageKey := stringValue(meta["storageKey"])
	content := stringValue(meta["content"])
	if storageKey == "" && strings.HasPrefix(content, "/api/resources/") && strings.HasSuffix(content, "/file") {
		rest := strings.TrimPrefix(content, "/api/resources/")
		if idx := strings.Index(rest, "/file"); idx > 0 {
			storageKey = "resource:" + rest[:idx]
		}
	}
	if !strings.HasPrefix(storageKey, "resource:") || strings.TrimSpace(strings.TrimPrefix(storageKey, "resource:")) == "" {
		return "", "", errorResult("image_reference_required", fmt.Sprintf("节点 %s 缺少已持久化的 resource:<id> 资源键，请先等待上传或生成完成", nodeID))
	}
	preview := nonDataContent(content)
	if preview == "" {
		resID := strings.TrimPrefix(storageKey, "resource:")
		preview = "/api/resources/" + resID + "/file"
	}
	return storageKey, preview, nil
}

func applyOptionalString(args map[string]any, key string, dst *string) {
	if _, exists := args[key]; exists {
		*dst = stringArg(args, key)
	}
}
