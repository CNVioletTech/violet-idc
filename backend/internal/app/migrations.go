package app

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/pkg/postgres/migrate"
)

// NotificationMigrationEntities 返回 notification 域所需的迁移实体集合。
func NotificationMigrationEntities() []migrate.Entity {
	return []migrate.Entity{
		&entity.NotificationConfig{},
		&entity.NotificationPushRecord{},
		&entity.NotificationTemplate{},
	}
}

// IamMigrationEntities 返回 iam 域（管理后台/RBAC）所需的迁移实体集合。
func IamMigrationEntities() []migrate.Entity {
	return []migrate.Entity{
		&entity.Admin{},
		&entity.Role{},
		&entity.Menu{},
		&entity.MenuForm{},
		&entity.Organization{},
		&entity.OperationRecord{},
		&entity.LoginRecord{},
		&entity.Message{},
		&entity.Config{},
		&entity.Real{},
	}
}

// DataTransferMigrationEntities 返回 data-transfer 域所需的迁移实体集合。
func DataTransferMigrationEntities() []migrate.Entity {
	return []migrate.Entity{
		&entity.DataTemplate{},
	}
}

// IdentityMigrationEntities 返回 identity 域（认证/用户/实名）所需的迁移实体集合。
func IdentityMigrationEntities() []migrate.Entity {
	return []migrate.Entity{
		&entity.User{},
		&entity.UserOauth{},
		&entity.LoginRecord{},
		&entity.Real{},
	}
}

// FullMigrationEntities 返回单体模式的全量迁移实体集合（与 tools/migrate 保持一致）。
// 单体默认只迁移平台基础实体，空库首次部署会缺计费域全部表——
// main.go 必须显式传入本集合。
func FullMigrationEntities() []migrate.Entity {
	return append([]migrate.Entity{
		&entity.Admin{},
		&entity.Announcement{},
		&entity.AssetAccount{},
		&entity.AssetTransaction{},
		&entity.CloudResourceType{},
		&entity.Config{},
		&entity.Currency{},
		&entity.Coupon{},
		&entity.CouponTemplate{},
		&entity.DataTemplate{},
		&entity.FapiaoRequest{},
		&entity.InstanceMetric{},
		&entity.Invoice{},
		&entity.InvoiceTitle{},
		&entity.KbArticle{},
		&entity.InvoiceItem{},
		&entity.LevelProductDiscount{},
		&entity.Log{},
		&entity.LoginRecord{},
		&entity.MembershipLevel{},
		&entity.Menu{},
		&entity.MenuForm{},
		&entity.Message{},
		&entity.NotificationLog{},
		&entity.NotificationConfig{},
		&entity.NotificationPushRecord{},
		&entity.NotificationTemplate{},
		&entity.OauthApp{},
		&entity.OauthAuthorizationCode{},
		&entity.OauthRefreshToken{},
		&entity.OperationRecord{},
		&entity.OptimizationAdvice{},
		&entity.Order{},
		&entity.OrderItem{},
		&entity.Organization{},
		&entity.Payment{},
		&entity.PricingItem{},
		&entity.PricingPlan{},
		&entity.PricingSnapshot{},
		&entity.PricingTier{},
		&entity.Product{},
		&entity.ProductCategory{},
		&entity.ProductCompliance{}, // 2.6.0.0 商品实名要求（商业版读写）
		&entity.TenantRealNameLog{}, // 2.6.0.0 实名状态手工变更记录
		&entity.Referral{},
		&entity.ReferralCommission{},
		&entity.ApiKey{},
		&entity.Reseller{},
		&entity.ResellerLevel{},
		&entity.PromotionCampaign{},
		&entity.CartItem{},
		&entity.CartExtItem{},
		&entity.ProductAddon{},
		&entity.Real{},
		&entity.RealNameVerification{},
		&entity.Refund{},
		&entity.ResourceDomain{},
		&entity.ResourceInstance{},
		&entity.ResourcePool{},
		&entity.Role{},
		&entity.ServiceInstance{},
		&entity.SiteArticle{},
		&entity.SiteBanner{},
		&entity.SiteBlock{},
		&entity.SiteConfig{},
		&entity.SiteLead{},
		&entity.SiteSolution{},
		&entity.SiteTemplate{},
		&entity.ServiceInstanceConfig{},
		&entity.SpecOption{},
		&entity.SpecTemplate{},
		&entity.SpecRule{},
		&entity.TaxRate{},
		&entity.ExchangeRate{},
		&entity.ApiCallLog{},
		&entity.ChannelCode{},
		&entity.ChannelBinding{},
		&entity.PlatformApiKey{},
		&entity.PlatformApiCallLog{},
		&entity.JobRun{},
		&entity.ResellerStatement{},
		&entity.OemWebhook{},
		&entity.OemWebhookDelivery{},
		&entity.StatusComponent{},
		&entity.StatusIncident{},
		&entity.Tenant{},
		&entity.TenantMember{},
		&entity.TenantMessage{},
		&entity.TenantMessageHide{},
		&entity.ExternalPlugin{},
		&entity.WasmPlugin{},
		&entity.PluginKv{},
		&entity.TenantNotifyPref{},
		&entity.NotifyTemplate{},
		&entity.NotifyEventSetting{},
		&entity.RiskBlacklist{},
		&entity.RiskEvent{},
		&entity.Contract{},
		&entity.IcpFiling{},
		&entity.ProvisionerEndpoint{},
		&entity.ProvisionerAccount{},
		&entity.ServiceInstanceHost{},
		&entity.ServiceInstanceUpstreamExpiry{},
		&entity.ServiceInstanceCustomerNote{},
		&entity.ProvisionTask{},
		&entity.InstanceActionLog{},
		&entity.TenantHealthScore{},
		&entity.CustomerGroup{},
		&entity.TenantNote{},
		&entity.MigrationJob{},
		&entity.MigrationLink{},
		&entity.LegacyRecord{},
		&entity.Ticket{},
		&entity.TicketCategory{},
		&entity.TicketReply{},
		&entity.TransactionRecord{},
		&entity.UsageRecord{},
		&entity.User{},
		&entity.UserOauth{},
		&entity.Withdrawal{},
	}, optionalMigrationEntities()...)
}
