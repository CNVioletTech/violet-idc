// SSL 证书实例自助动作（plugin.SSLCertOperator）：查订单 / 验证信息 / 触发校验 /
// 取证书 / 下载 zip。与 vm_extras 同款薄封装，动作全部由插件执行。
package service_instance_service

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func sslOperator(ctx context.Context, si *entity.ServiceInstance) (plugin.SSLCertOperator, plugin.ResourceRef, int) {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return nil, ref, ret
	}
	op, ok := pp.(plugin.SSLCertOperator)
	if !ok {
		return nil, ref, code.VMFeatureUnsupported
	}
	return op, ref, code.Success
}

func SSLOrderOf(ctx context.Context, si *entity.ServiceInstance) (*plugin.SSLOrder, int) {
	op, ref, ret := sslOperator(ctx, si)
	if ret != code.Success {
		return nil, ret
	}
	o, err := op.SSLOrder(ctx, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "sslops: order si=%d: %v", si.Id, err)
		return nil, code.SSLOpFailed
	}
	return sslOrderFor(ctx, o), code.Success
}

// sslOrderFor 客户看的证书订单不带渠道原始订单数据 raw（上游的价格、备注、内部编号……，#100 第 5 项），
// 订单号、状态、渠道原始状态、域名、验证方式、到期照旧；管理端（WithAdminOps）照旧全给。
func sslOrderFor(ctx context.Context, o *plugin.SSLOrder) *plugin.SSLOrder {
	if o == nil || IsAdminOps(ctx) {
		return o
	}
	out := *o
	out.Raw = map[string]any{}
	return &out
}

func SSLChallengeOf(ctx context.Context, si *entity.ServiceInstance) (map[string]any, int) {
	op, ref, ret := sslOperator(ctx, si)
	if ret != code.Success {
		return nil, ret
	}
	ch, err := op.SSLChallenge(ctx, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "sslops: challenge si=%d: %v", si.Id, err)
		return nil, code.SSLOpFailed
	}
	return ch, code.Success
}

func SSLVerifyInstance(ctx context.Context, si *entity.ServiceInstance) (*plugin.SSLOrder, int) {
	op, ref, ret := sslOperator(ctx, si)
	if ret != code.Success {
		return nil, ret
	}
	o, err := op.SSLVerify(ctx, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "sslops: verify si=%d: %v", si.Id, err)
		return nil, code.SSLVerifyFailed
	}
	return sslOrderFor(ctx, o), code.Success
}

func SSLCertificateOf(ctx context.Context, si *entity.ServiceInstance) (*plugin.SSLCertificate, int) {
	op, ref, ret := sslOperator(ctx, si)
	if ret != code.Success {
		return nil, ret
	}
	c, err := op.SSLCertificate(ctx, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "sslops: certificate si=%d: %v", si.Id, err)
		return nil, code.SSLNotIssued
	}
	return c, code.Success
}

func SSLDownloadOf(ctx context.Context, si *entity.ServiceInstance) ([]byte, int) {
	op, ref, ret := sslOperator(ctx, si)
	if ret != code.Success {
		return nil, ret
	}
	b, err := op.SSLDownload(ctx, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "sslops: download si=%d: %v", si.Id, err)
		return nil, code.SSLNotIssued
	}
	return b, code.Success
}
