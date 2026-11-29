import { reactive } from 'vue';

import { loadSite, site } from '#/console/site';

import request from './request';

/**
 * 站点信息里管理后台页面要用的那几项：站名和功能开关。
 * 站名跟外壳用的是同一份（console/site.ts）；功能开关（后台「站点信息 › 功能开关」）
 * 没配或取不到一律当作开着——别因为一次请求失败把入口藏起来。
 */
export const siteBrand = reactive({
  features: {
    contract: true,
    icp: true,
    invoice: true,
    realname: true,
    reseller: true,
  } as Record<string, boolean>,
  get name() {
    return site.name || '控制台';
  },
});

let pending: Promise<void> | undefined;

export function loadSiteBrand(force = false): Promise<void> {
  if (pending && !force) return pending;
  pending = (async () => {
    // force：后台刚改了站点信息，外壳那份也要重新取（品牌主色当场换上）
    await loadSite(force);
    try {
      const res = await request.get('/v1/site/bootstrap');
      const conf = res.data?.data?.site ?? {};
      for (const k of Object.keys(siteBrand.features)) {
        const v = conf[`features.${k}`];
        if (v !== undefined && v !== null && v !== '') {
          siteBrand.features[k] = String(v).trim() !== 'false';
        }
      }
    } catch {
      /* 保持默认：都开着 */
    }
  })();
  return pending;
}

export const featureOn = (name: string) => siteBrand.features[name] !== false;
