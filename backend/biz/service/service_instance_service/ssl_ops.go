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
	return o, code.Success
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
	return o, code.Success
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
