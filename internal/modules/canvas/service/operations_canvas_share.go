package service

import (
	settingssvc "mfncanvas/internal/modules/settings/service"

	gorm "gorm.io/gorm"

	canvasmodel "mfncanvas/internal/modules/canvas/model"

	canvasrepo "mfncanvas/internal/modules/canvas/repository"

	canvasrepository "mfncanvas/internal/modules/canvas/repository"

	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/secret"
	"strings"
	"time"

	"github.com/google/uuid"
)

func CanvasShareStatusForUser(store *gorm.DB, userID, projectID string) (CanvasShareStatus, error) {
	if _, found, err := canvasrepository.NewStore(store).FindUserCanvasProject(userID, projectID); err != nil {
		return CanvasShareStatus{}, err
	} else if !found {
		return CanvasShareStatus{}, kernel.NewAppError(404, "画布不存在")
	}
	share, err := canvasrepository.NewStore(store).CanvasShareForProject(userID, projectID)
	if canvasrepo.IsCanvasShareNotFound(err) {
		return CanvasShareStatus{Enabled: false}, nil
	}
	if err != nil {
		return CanvasShareStatus{}, err
	}
	return CanvasShareStatusView(share)
}

func CreateCanvasShare(store *gorm.DB, userID, projectID string, req CanvasShareRequest) (CanvasShareStatus, error) {
	if req.ExpiresDays < 0 || req.ExpiresDays > 365 {
		return CanvasShareStatus{}, settingssvc.BadRequest("分享有效期必须在 0 到 365 天之间")
	}
	project, found, err := canvasrepository.NewStore(store).FindUserCanvasProject(userID, projectID)
	if err != nil {
		return CanvasShareStatus{}, err
	}
	if !found || project.DeletedAt != "" {
		return CanvasShareStatus{}, kernel.NewAppError(404, "画布不存在")
	}
	share, err := canvasrepository.NewStore(store).CanvasShareForProject(userID, projectID)
	if canvasrepo.IsCanvasShareNotFound(err) {
		share = &canvasmodel.CanvasShare{ID: uuid.NewString(), OwnerKey: userID, ProjectID: projectID}
	} else if err != nil {
		return CanvasShareStatus{}, err
	}
	if req.Rotate || strings.TrimSpace(share.TokenCipher) == "" {
		token, tokenErr := NewCanvasShareToken()
		if tokenErr != nil {
			return CanvasShareStatus{}, tokenErr
		}
		share.TokenHash = CanvasShareTokenHash(token)
		cipher, encErr := secret.EncryptFor(secret.DomainCanvasShareToken, token)
		if encErr != nil {
			return CanvasShareStatus{}, encErr
		}
		share.TokenCipher = cipher
	}
	share.Enabled = true
	share.ExpiresAt = nil
	if req.ExpiresDays > 0 {
		expiresAt := time.Now().Add(time.Duration(req.ExpiresDays) * 24 * time.Hour)
		share.ExpiresAt = &expiresAt
	}
	if err := canvasrepository.NewStore(store).SaveCanvasShare(share); err != nil {
		return CanvasShareStatus{}, err
	}
	return CanvasShareStatusView(share)
}

func DeleteCanvasShare(store *gorm.DB, userID, projectID string) error {
	if _, found, err := canvasrepository.NewStore(store).FindUserCanvasProject(userID, projectID); err != nil {
		return err
	} else if !found {
		return kernel.NewAppError(404, "画布不存在")
	}
	return canvasrepository.NewStore(store).DeleteCanvasShare(userID, projectID)
}

func PublicCanvasShareByToken(store *gorm.DB, token string) (PublicCanvasShare, error) {
	share, project, err := SharedCanvasProject(store, token)
	if err != nil {
		return PublicCanvasShare{}, err
	}
	publicProject, _, err := PublicCanvasProject(project, token)
	if err != nil {
		return PublicCanvasShare{}, err
	}
	return PublicCanvasShare{Project: publicProject, ExpiresAt: share.ExpiresAt}, nil
}
