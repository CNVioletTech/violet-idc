package plugin

// Configurable 是插件的可选能力：返回一个绑定了指定配置的插件副本。
//
// 背景：插件注册表是单例（一个 name 一份全局配置），但 provisioner 的
// 真实世界里同一种渠道往往有多个接入点——多个 Proxmox 集群、多个魔方云
// 上游。接入点机制（provisioner_endpoints 表）为同一插件保存多份配置，
// 运行时通过 WithConfig 构造出绑定该接入点配置的实例来调用。
//
// 实现约定：返回的副本必须是独立实例（含自己的 token 缓存等内部状态），
// 不得与全局单例或其他副本共享可变状态。
type Configurable interface {
	WithConfig(cfg map[string]string) Plugin
}
