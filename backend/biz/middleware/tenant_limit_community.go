package middleware

import "context"

// LicenseAllowsNewTenant 社区版不限租户数（多租户上限是商业版功能，见 tenant_limit_pro.go）。
func LicenseAllowsNewTenant(context.Context) bool { return true }
