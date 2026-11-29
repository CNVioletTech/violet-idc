/**
 * 后台观感的开关：给 <html> 加上 / 去掉 adm-ui 类。theme.css 里的规则都挂在这个类下面。
 *
 * 管理后台里一直开着；客户端只有显示那几页沿用的后台旧页面时才开（页面容器挂载时开，
 * 卸载时关），所以客户端自己的页面不会被后台的样式改到。
 * 类加在 <html> 上：弹窗、下拉这些浮层是挂到 body 上的，加在页面容器上管不到它们。
 */
import { isAdminMode } from '#/console/mode';

let holders = 0;
/** 在管理后台里开过一次就一直开着，免得换页的一瞬间（旧页卸了、新页还没挂上）样式闪一下 */
let pinned = false;

function sync() {
  const on = holders > 0 || (pinned && isAdminMode());
  document.documentElement.classList.toggle('adm-ui', on);
}

/** 后台页面的容器挂载时调用；返回的函数在卸载时调用 */
export function holdAdminLook(): () => void {
  if (isAdminMode()) pinned = true;
  holders++;
  sync();
  let released = false;
  return () => {
    if (released) return;
    released = true;
    holders = Math.max(0, holders - 1);
    sync();
  };
}
