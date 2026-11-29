package data_transfer_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *DataTransferService
	once sync.Once
)

type DataTransferService struct {
	templateRepo repo.DataTransferRepo
}

func Get() *DataTransferService {
	once.Do(func() {
		svc = &DataTransferService{
			templateRepo: repo.NewDataTransferRepo(),
		}
	})
	return svc
}
