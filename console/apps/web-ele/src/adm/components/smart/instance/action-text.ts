import i18n from '@/i18n';

/**
 * 实例操作动作码 → 自然语言。
 * 动作码由后端按「路由资源.动词」生成（biz/handler/vmops/middleware.go actionName），
 * actions.<key> 是渠道插件的自定义动作（key 见各插件 CustomActionProvider）。
 * 没收录的码原样显示，不丢信息。实例详情页签与日志中心「实例操作日志」共用。
 */
export const ACTION_TEXT: Record<string, string> = {
  'power.start': '开机',
  'power.stop': '关机',
  'power.reboot': '重启',
  'power.hard_stop': '硬关机',
  'power.hard_reboot': '硬重启',
  'console.read': '打开 VNC 控制台',
  'credentials.read': '查看登录凭据',
  'panel-url.read': '打开渠道面板',
  'ssl.download.read': '下载证书',
  'snapshots.create': '创建快照',
  'snapshots.delete': '删除快照',
  'snapshots.rollback': '回滚快照',
  'backups.create': '创建备份',
  'backups.delete': '删除备份',
  'backups.restore': '恢复备份',
  'firewall.create': '添加防火墙规则',
  'firewall.delete': '删除防火墙规则',
  reinstall: '重装系统',
  'reset-password': '重置密码',
  rescue: '救援系统',
  'isos.attach': '挂载 ISO',
  'isos.detach': '卸载 ISO',
  'ips.create': '绑定附加 IP',
  'ips.detach': '解绑附加 IP',
  rdns: '设置反向解析',
  sync: '拉取远端信息',
  provision: '重试开通',
  activate: '手工激活',
  transfer: '转移租户',
  'change-specs': '变更配置',
  'billing.update': '修改财务信息',
  'host.update': '修改主机信息',
  'instance.delete': '删除实例',
  'instance.update': '更新实例',
  // 魔方云自定义动作（plugins/provisioner/mofang_actions.go）
  'actions.traffic_packages': '查询流量包',
  'actions.traffic_package_add': '赠送流量包',
  'actions.nat_acl_list': '查询 NAT 转发',
  'actions.nat_acl_add': '添加 NAT 转发',
  'actions.nat_acl_delete': '删除 NAT 转发',
  'actions.security_group_ensure': '关联安全组',
  'actions.security_group_rules': '查询安全组规则',
  'actions.task_status': '查询渠道任务状态'
};

const t = (k: string) => i18n.global.t(k);

export const actionText = (action: string) => {
  const a = action || '';
  if (ACTION_TEXT[a]) return t(ACTION_TEXT[a]);
  if (a.startsWith('actions.')) {
    return t('插件动作') + ' ' + a.slice('actions.'.length);
  }
  return a || '-';
};

/** 按动作前缀着色，扫一眼就能分出电源/快照/备份/防火墙/重装/凭据 */
export const actionTagType = (action: string) => {
  const a = action || '';
  if (a.startsWith('power.')) return 'primary';
  if (a.startsWith('snapshots.')) return 'success';
  if (a.startsWith('backups.')) return 'success';
  if (a.startsWith('firewall.')) return 'warning';
  if (a.startsWith('reinstall')) return 'danger';
  if (a.startsWith('credentials.') || a.startsWith('rescue')) return 'danger';
  if (a.startsWith('actions.') || a.startsWith('plugin.')) return 'warning';
  return 'info';
};
