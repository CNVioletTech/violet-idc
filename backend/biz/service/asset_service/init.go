package asset_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *AssetService
	once sync.Once
)

type AssetService struct {
	assetRepo repo.AssetRepo
}

func Get() *AssetService {
	once.Do(func() {
		svc = &AssetService{
			assetRepo: repo.NewAssetRepo(),
		}
	})
	return svc
}
