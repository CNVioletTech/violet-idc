/**
 * 「设置总览」点「去修改」带着 ?key=配置键 过来：把那一项滚到眼前、亮一下，不用在一长页里找。
 * 原来的设置页（内容管理 › 站点信息、登录注册设置）给每一项的格子标上 data-cfg-key，取到配置以后调这里。
 * 找不到（这一项不在这一页、键写错了）就什么都不做，返回 false。
 */
export function focusConfigField(
  key: unknown,
  root: ParentNode = document,
): boolean {
  const wanted = String(key ?? '').trim();
  if (!wanted) return false;
  const el = [...root.querySelectorAll<HTMLElement>('[data-cfg-key]')].find(
    (x) => x.dataset.cfgKey === wanted,
  );
  if (!el) return false;
  el.scrollIntoView?.({ block: 'center' });
  // 亮一下：样式在 admin/kit/kit.css 的 .cfg-focus
  el.classList.add('cfg-focus');
  setTimeout(() => el.classList.remove('cfg-focus'), 2600);
  return true;
}
