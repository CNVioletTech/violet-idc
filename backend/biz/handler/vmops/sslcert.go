package vmops

import (
	"context"
	"fmt"
	"strings"

	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// ==================== SSL 证书（plugin.SSLCertOperator） ====================

// SSLOrder GET /v1/service-instances/:id/ssl
func SSLOrder(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	o, ret := service_instance_service.SSLOrderOf(ctx, si)
	if ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, o)
}

// SSLChallenge GET /v1/service-instances/:id/ssl/challenge
func SSLChallenge(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	ch, ret := service_instance_service.SSLChallengeOf(ctx, si)
	if ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, ch)
}

// SSLVerify POST /v1/service-instances/:id/ssl/verify
func SSLVerify(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	o, ret := service_instance_service.SSLVerifyInstance(ctx, si)
	if ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, o)
}

// SSLCertificate GET /v1/service-instances/:id/ssl/certificate
func SSLCertificate(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	cert, ret := service_instance_service.SSLCertificateOf(ctx, si)
	if ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, cert)
}

// SSLDownload GET /v1/service-instances/:id/ssl/download  → zip 附件
func SSLDownload(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	b, ret := service_instance_service.SSLDownloadOf(ctx, si)
	if ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	name := strings.ReplaceAll(si.Name, "/", "_")
	if name == "" {
		name = fmt.Sprintf("instance-%d", si.Id)
	}
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-ssl.zip"`, name))
	c.Data(200, "application/zip", b)
}
