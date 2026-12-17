package fapiao_service

import (
	"sync"

	"Printf/backend_template/biz/model/repo"
)

var (
	svc  *FapiaoService
	once sync.Once
)

type FapiaoService struct {
	titleRepo   repo.InvoiceTitleRepo
	requestRepo repo.FapiaoRequestRepo
	invoiceRepo repo.InvoiceRepo
}

func Get() *FapiaoService {
	once.Do(func() {
		svc = &FapiaoService{
			titleRepo:   repo.NewInvoiceTitleRepo(),
			requestRepo: repo.NewFapiaoRequestRepo(),
			invoiceRepo: repo.NewInvoiceRepo(),
		}
	})
	return svc
}
