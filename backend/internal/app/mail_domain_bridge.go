package app

// 企业邮箱 ↔ 域名的桥：邮箱绑定的域名在本平台、注册商支持解析记录时，「一键添加解析」直接经由
// 域名业务替客户加 MX / SPF / CNAME。两个模块都在时才需要本文件；剔除其中任何一个，把本文件一起剔除
// （邮箱那边没有桥时只展示要加的记录，让客户自己去加）。

import (
	"context"
	"errors"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/domain_service"
	"Printf/backend_template/biz/service/mail_service"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
)

func init() { mail_service.SetDomainBridge(mailDomainBridge{}) }

type mailDomainBridge struct{}

func (mailDomainBridge) Lookup(ctx context.Context, tenantID int64, name string) (*mail_service.DomainRef, bool) {
	list, _ := domain_service.ListDomains(ctx, domain_service.DomainFilter{TenantID: tenantID, Keyword: name, Limit: 50})
	for _, d := range list {
		if !strings.EqualFold(d.Name, name) {
			continue
		}
		switch d.Status {
		case entity.DomainStatusFailed, entity.DomainStatusDeleted:
			continue
		}
		return &mail_service.DomainRef{
			ID: d.Id, Name: d.Name, Status: d.Status, Registrar: d.Registrar,
			Active:     d.Status == entity.DomainStatusActive || d.Status == entity.DomainStatusExpired,
			Pending:    d.Status == entity.DomainStatusPending || d.Status == entity.DomainStatusTransferring,
			DNS:        d.Features.DNS,
			DefaultDNS: d.DnsMode == "" || d.DnsMode == "default",
		}, true
	}
	return nil, false
}

func (mailDomainBridge) ListRecords(ctx context.Context, tenantID, domainID int64) ([]plugin.DNSRecord, error) {
	list, e := domain_service.ListRecords(ctx, tenantID, domainID)
	if e != nil {
		return nil, bridgeErr(e)
	}
	return list, nil
}

func (mailDomainBridge) AddRecord(ctx context.Context, tenantID, domainID int64, rec plugin.DNSRecord) error {
	if _, e := domain_service.AddRecord(ctx, tenantID, domainID, rec); e != nil {
		return bridgeErr(e)
	}
	return nil
}

func bridgeErr(e *domain_service.Err) error {
	if e.Detail != "" {
		return errors.New(e.Detail)
	}
	switch e.Code {
	case code.DomainFeatureUnsupported:
		return errors.New("注册商不支持解析记录")
	case code.DomainStatusInvalid:
		return errors.New("域名当前状态不能改解析")
	case code.DomainRecordInvalid:
		return errors.New("解析记录不合法")
	}
	return errors.New("域名操作失败")
}
