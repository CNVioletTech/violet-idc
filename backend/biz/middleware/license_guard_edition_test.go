package middleware

import (
	"context"
	"testing"

	"Printf/backend_template/pkg/edition"
	"Printf/backend_template/pkg/license"

	"github.com/cloudwego/hertz/pkg/app"
)

// 社区版不激活也能用全部开源功能：LicenseGuard 在社区版构建里什么都不拦；商业版照旧拦。
func TestLicenseGuardByEdition(t *testing.T) {
	defer license.SetStatusForTest(nil)
	for _, st := range []license.State{license.StateUnlicensed, license.StateReadOnly} {
		license.SetStatusForTest(&license.Status{State: st})
		c := app.NewContext(0)
		c.Request.SetRequestURI("/api/v1/orders")
		c.Request.Header.SetMethod("POST")
		LicenseGuard()(context.Background(), c)
		if c.IsAborted() == edition.IsCommunity() {
			t.Errorf("状态 %s：社区版应放行、商业版应拦截（当前构建 %s，aborted=%v）", st, edition.Name(), c.IsAborted())
		}
	}
}
