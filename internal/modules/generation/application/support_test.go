package application

import (
	"context"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	storageMod "mfncanvas/internal/modules/storage"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/outbound"
)

func openTestStore(t testing.TB) *gorm.DB {
	t.Helper()
	return testdb.OpenTestDB(t)
}

func setTestPrivateUpstreams(t *testing.T) {
	t.Helper()
	prev := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1,localhost,::1"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = prev })
}

type mediaSettingsStubGateway struct{}

func (mediaSettingsStubGateway) LoadStorageSettings() (storagedto.PrivateStorageSetting, error) {
	return storagedto.PrivateStorageSetting{}, nil
}
func (mediaSettingsStubGateway) LoadRuntimePolicy(*gorm.DB) (storagedto.RuntimePolicy, error) {
	return storagesvc.DefaultRuntimePolicy(), nil
}
func (mediaSettingsStubGateway) SaveStorageSettings(_ *gorm.DB, value storagedto.PrivateStorageSetting) (storagedto.PrivateStorageSetting, error) {
	return value, nil
}

func testService(t testing.TB, store *gorm.DB) Service {
	t.Helper()
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	storageService := storagesvc.NewService(store, storagesvc.ServiceDeps{
		Settings: mediaSettingsStubGateway{}, Runtime: storageMod.NewRuntime(),
		OutboundPool: pool, GoAsync: func(fn func(context.Context)) { fn(context.Background()) },
	})
	return New(store, Deps{
		Logs: LogDeps{
			LogUpstreamCall: func(ctx context.Context, entry generationdto.TaskLogEntry) {},
		},
		Media: MediaDeps{
			ProviderResourceURL: func(tx *gorm.DB, object generationsvc.GenerationMediaObject) (string, error) {
				resource, err := storageService.WithStore(tx).GetReadyResource(object.OwnerID, object.ID)
				if err != nil {
					return "", err
				}
				return storageService.WithStore(tx).ProviderResourceURL(resource, time.Time{})
			},
		},
		Runtime: RuntimeDeps{
			Pool: pool,
		},
	})
}
