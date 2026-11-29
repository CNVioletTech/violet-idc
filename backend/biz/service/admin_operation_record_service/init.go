package admin_operation_record_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *AdminOperationRecordService
	once sync.Once
)

type AdminOperationRecordService struct {
	operation_recordRepo repo.OperationRecordRepo
}

func Get() *AdminOperationRecordService {
	once.Do(func() {
		svc = &AdminOperationRecordService{
			operation_recordRepo: repo.NewOperationRecordRepo(),
		}
	})
	return svc
}
