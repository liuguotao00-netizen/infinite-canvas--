package users

import (
	"net/http"
	"strconv"
	"strings"

	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/kernel"
)

const maxAnchorCardBodyBytes = 1 << 20

func parseAnchorCardPagination(r *http.Request) (limit, offset int, err error) {
	q := r.URL.Query()
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		limit, err = strconv.Atoi(raw)
		if err != nil {
			return 0, 0, kernel.BadRequest("limit 必须为整数")
		}
	}
	if raw := strings.TrimSpace(q.Get("offset")); raw != "" {
		offset, err = strconv.Atoi(raw)
		if err != nil {
			return 0, 0, kernel.BadRequest("offset 必须为整数")
		}
	}
	return limit, offset, nil
}

func writeCreated(w http.ResponseWriter, data any) {
	httpx.WriteJSONWithStatus(w, http.StatusCreated, httpx.Response{
		Code: kernel.CodeOK,
		Data: data,
		Msg:  "ok",
	})
}

func (endpoints Endpoints) requireAnchorCardActor(w http.ResponseWriter, r *http.Request) (AuthUser, bool) {
	if endpoints.UserFromContext == nil {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return AuthUser{}, false
	}
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return AuthUser{}, false
	}
	return actor, true
}

// ListCharacterCards 分页查询当前用户的角色卡库（支持 q/limit/offset）。
func (endpoints Endpoints) ListCharacterCards(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.requireAnchorCardActor(w, r)
	if !ok {
		return
	}
	limit, offset, err := parseAnchorCardPagination(r)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	q := r.URL.Query()
	res, err := endpoints.AnchorCardsUseCases.ListCharacterCards(r.Context(), actor, usersdto.CharacterCardListFilter{
		Query:  strings.TrimSpace(q.Get("q")),
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// CreateCharacterCard 创建当前用户的角色卡，成功返回 HTTP 201。
func (endpoints Endpoints) CreateCharacterCard(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.requireAnchorCardActor(w, r)
	if !ok {
		return
	}
	var req usersdto.SaveCharacterCardRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, maxAnchorCardBodyBytes); err != nil {
		return
	}
	card, err := endpoints.AnchorCardsUseCases.CreateCharacterCard(r.Context(), actor, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	writeCreated(w, card)
}

// GetCharacterCard 读取当前用户的单条角色卡详情。
func (endpoints Endpoints) GetCharacterCard(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.requireAnchorCardActor(w, r)
	if !ok {
		return
	}
	card, err := endpoints.AnchorCardsUseCases.GetCharacterCard(r.Context(), actor, id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, card)
}

// UpdateCharacterCard 乐观锁更新当前用户的单条角色卡。
func (endpoints Endpoints) UpdateCharacterCard(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.requireAnchorCardActor(w, r)
	if !ok {
		return
	}
	var req usersdto.SaveCharacterCardRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, maxAnchorCardBodyBytes); err != nil {
		return
	}
	card, err := endpoints.AnchorCardsUseCases.UpdateCharacterCard(r.Context(), actor, id, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, card)
}

// DeleteCharacterCard 删除当前用户的单条角色卡并清理其资源引用。
func (endpoints Endpoints) DeleteCharacterCard(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.requireAnchorCardActor(w, r)
	if !ok {
		return
	}
	if err := endpoints.AnchorCardsUseCases.DeleteCharacterCard(r.Context(), actor, id); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, deletedAnchorCardResponse{Deleted: true, ID: strings.TrimSpace(id)})
}

// ListProductCards 分页查询当前用户的商品卡库（支持 q/limit/offset）。
func (endpoints Endpoints) ListProductCards(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.requireAnchorCardActor(w, r)
	if !ok {
		return
	}
	limit, offset, err := parseAnchorCardPagination(r)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	q := r.URL.Query()
	res, err := endpoints.AnchorCardsUseCases.ListProductCards(r.Context(), actor, usersdto.ProductCardListFilter{
		Query:  strings.TrimSpace(q.Get("q")),
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, res)
}

// CreateProductCard 创建当前用户的商品卡，成功返回 HTTP 201。
func (endpoints Endpoints) CreateProductCard(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.requireAnchorCardActor(w, r)
	if !ok {
		return
	}
	var req usersdto.SaveProductCardRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, maxAnchorCardBodyBytes); err != nil {
		return
	}
	card, err := endpoints.AnchorCardsUseCases.CreateProductCard(r.Context(), actor, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	writeCreated(w, card)
}

// GetProductCard 读取当前用户的单条商品卡详情。
func (endpoints Endpoints) GetProductCard(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.requireAnchorCardActor(w, r)
	if !ok {
		return
	}
	card, err := endpoints.AnchorCardsUseCases.GetProductCard(r.Context(), actor, id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, card)
}

// UpdateProductCard 乐观锁更新当前用户的单条商品卡。
func (endpoints Endpoints) UpdateProductCard(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.requireAnchorCardActor(w, r)
	if !ok {
		return
	}
	var req usersdto.SaveProductCardRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, maxAnchorCardBodyBytes); err != nil {
		return
	}
	card, err := endpoints.AnchorCardsUseCases.UpdateProductCard(r.Context(), actor, id, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, card)
}

// DeleteProductCard 删除当前用户的单条商品卡并清理其资源引用。
func (endpoints Endpoints) DeleteProductCard(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.requireAnchorCardActor(w, r)
	if !ok {
		return
	}
	if err := endpoints.AnchorCardsUseCases.DeleteProductCard(r.Context(), actor, id); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, deletedAnchorCardResponse{Deleted: true, ID: strings.TrimSpace(id)})
}
