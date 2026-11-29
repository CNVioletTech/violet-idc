import { accessKeyAvailable } from '#/api/access-key';

import { edition, editionHas, loadEdition } from './edition';
import { isAdminMode } from './mode';
import { loadSite, site, siteKeys } from './site';

/**
 * 这一版有没有商业版的功能，给菜单和按钮用。口径只有一个：console/edition.ts 的 editionHas
 * （构建期 VITE_SMART_EDITION + 后端 /site/version 的 features）。
 *
 * 后端没报 features 时（2.5 之前的后端，只在本地开发时会碰到）退回原来的探测办法：
 *  - 实例过户：站点信息里有 features.instance_transfer 这一项才算有；
 *  - 访问密钥：登录后探一次列表接口，接口在就算有。
 *
 * 实例过户另有后台开关（站点信息 features.instance_transfer 的值，console/site.ts 读的）：
 * 关着的时候客户端不显示发起入口，管理后台照样要能看记录、把它重新打开。
 * 访问密钥没有后台开关，这一版有就是开着。
 *
 * 登录后生成菜单之前调一次（router/guard.ts），客户端和管理后台都调。
 */
let pending: Promise<void> | undefined;

export function loadEditionFeatures(): Promise<void> {
  pending ??= Promise.all([loadSite(), loadEdition()]).then(async () => {
    if (!edition.reported) {
      const ok = await accessKeyAvailable(isAdminMode());
      edition.features.access_key = ok;
      edition.features.instance_transfer = siteKeys.value.has(
        'features.instance_transfer',
      );
    }
    // 客户端的菜单和按钮看 site.features：访问密钥没有后台开关，这一版有就是开着
    site.features.access_key = editionHas('access_key');
  });
  return pending;
}

export { editionHas } from './edition';
