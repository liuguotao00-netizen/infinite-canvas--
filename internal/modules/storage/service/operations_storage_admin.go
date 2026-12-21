package service

import (
	storagerepository "mfncanvas/internal/modules/storage/repository"
)

func (svc Service) AdminStorageStats() (AdminStorageStatsResult, error) {
	store := svc.store
	summary, err := storagerepository.NewStore(store).ResourceStorageSummaryStats()
	if err != nil {
		return AdminStorageStatsResult{}, err
	}
	byKind, err := storagerepository.NewStore(store).ResourceKindStats()
	if err != nil {
		return AdminStorageStatsResult{}, err
	}
	byProvider, err := storagerepository.NewStore(store).ResourceProviderStats()
	if err != nil {
		return AdminStorageStatsResult{}, err
	}
	offload, err := storagerepository.NewStore(store).OffloadJobSummary()
	if err != nil {
		return AdminStorageStatsResult{}, err
	}
	return AdminStorageStatsResult{
		ObjectCount: summary.ObjectCount, ResourceCount: summary.ResourceCount, ReadyCount: summary.ReadyCount,
		Bytes: summary.Bytes, LogicalBytes: summary.LogicalBytes, PhysicalBytes: summary.PhysicalBytes,
		LocalBytes: summary.LocalBytes, RemoteBytes: summary.RemoteBytes,
		ByKind: byKind, ByProvider: byProvider, Offload: offload,
	}, nil
}
