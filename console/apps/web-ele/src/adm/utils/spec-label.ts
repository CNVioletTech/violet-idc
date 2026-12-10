/**
 * 实例规格的展示文案。
 *
 * 实例上的 specs 是 `{cpu: 2, memory_gb: 4}` 这种以规格编码为键的 JSON，
 * 编码是给计价引擎看的，直接显示成 "memory_gb=4" 用户看不懂。
 * 这里把常见编码翻成「内存 4 GB」；没收录的编码退回原样，不会丢信息。
 *
 * 为什么不去查商品的规格模板：实例详情不一定能拿到当时的模板（商品可能已改/下架），
 * 而且列表页一行一查太重。编码集合很稳定，查表足够。
 */
import i18n from '@/i18n';
import { getLoginMode } from '@/utils/login-mode';

interface SpecMeta {
  /** 中文名；英文名从语言包取，缺省用 key */
  zh: string;
  en: string;
  unit?: string;
}

const SPEC_META: Record<string, SpecMeta> = {
  cpu: { zh: 'CPU', en: 'CPU', unit: '核' },
  vcpu: { zh: 'CPU', en: 'vCPU', unit: '核' },
  memory_gb: { zh: '内存', en: 'Memory', unit: 'GB' },
  memory: { zh: '内存', en: 'Memory', unit: 'GB' },
  disk_gb: { zh: '系统盘', en: 'Disk', unit: 'GB' },
  disk: { zh: '系统盘', en: 'Disk', unit: 'GB' },
  // 魔方云商品默认的规格键（plugins/provisioner/mofang.go spec_*_key 缺省值）
  system_disk: { zh: '系统盘', en: 'System disk', unit: 'GB' },
  data_disk: { zh: '数据盘', en: 'Data disk', unit: 'GB' },
  bw: { zh: '带宽', en: 'Bandwidth', unit: 'Mbps' },
  ip_num: { zh: 'IP 数量', en: 'Public IPs', unit: '个' },
  image: { zh: '镜像', en: 'Image' },
  data_disk_gb: { zh: '数据盘', en: 'Data disk', unit: 'GB' },
  bandwidth_mbps: { zh: '带宽', en: 'Bandwidth', unit: 'Mbps' },
  bandwidth: { zh: '带宽', en: 'Bandwidth', unit: 'Mbps' },
  traffic_limit_mbps: { zh: '限速', en: 'Rate limit', unit: 'Mbps' },
  traffic_quota_gb: { zh: '流量配额', en: 'Traffic quota', unit: 'GB' },
  traffic_over_action: { zh: '超量处理', en: 'Over-quota action' },
  ip_limit: { zh: '公网 IP', en: 'Public IPs', unit: '个' },
  snapshot_limit: { zh: '快照数', en: 'Snapshots', unit: '个' },
  gpu: { zh: 'GPU', en: 'GPU', unit: '卡' },
  os: { zh: '镜像', en: 'Image' },
  region: { zh: '区域', en: 'Region' },
  node: { zh: '节点', en: 'Node' },
  line: { zh: '线路', en: 'Line' },
  ipv6_num: { zh: 'IPv6 数量', en: 'IPv6 addresses', unit: '个' },
  backup_num: { zh: '备份数', en: 'Backups', unit: '个' },
  snap_num: { zh: '快照数', en: 'Snapshots', unit: '个' }
};

/** 计量项编码 → 名称（用量记录里只存编码） */
const METRIC_META: Record<string, { zh: string; en: string }> = {
  cpu_hours: { zh: 'CPU 小时', en: 'CPU hours' },
  bandwidth_gb: { zh: '带宽流量', en: 'Bandwidth' },
  traffic_gb: { zh: '流量', en: 'Traffic' },
  requests: { zh: '请求数', en: 'Requests' },
  storage_gb: { zh: '存储', en: 'Storage' },
  storage_gb_hours: { zh: '存储·小时', en: 'Storage GB-hours' },
  instance_hours: { zh: '实例小时', en: 'Instance hours' },
  gpu_hours: { zh: 'GPU 小时', en: 'GPU hours' }
};

const UNIT_EN: Record<string, string> = {
  核: 'core',
  个: '',
  卡: 'card'
};

const isZh = () => String(i18n.global.locale.value || '').startsWith('zh');

/** 规格名（按当前语言） */
export function specName(code: string): string {
  const m = SPEC_META[code];
  if (!m) return code;
  return isZh() ? m.zh : m.en;
}

/** 规格单位（按当前语言；英文下中文量词翻成英文或省略） */
export function specUnit(code: string): string {
  const u = SPEC_META[code]?.unit || '';
  if (!u || isZh()) return u;
  return u in UNIT_EN ? UNIT_EN[u] : u;
}

/** 单条：「内存 4 GB」 */
export function specItem(code: string, value: unknown): string {
  const v = value == null ? '' : String(value);
  const unit = specUnit(code);
  return unit ? `${specName(code)} ${v} ${unit}` : `${specName(code)} ${v}`;
}

/** 整组：「CPU 2 核 / 内存 4 GB」，列表页用 */
export function specsText(specs: unknown, sep = ' / '): string {
  if (!specs || typeof specs !== 'object') return '';
  return Object.entries(specs as Record<string, unknown>)
    .filter(([k]) => !isInternalSpecKey(k))
    .map(([k, v]) => specItem(k, v))
    .join(sep);
}

/** 详情页用的键值对：[{label:'内存', value:'4 GB'}] */
export function specEntries(
  specs: unknown
): { key: string; label: string; value: string }[] {
  if (!specs || typeof specs !== 'object') return [];
  return Object.entries(specs as Record<string, unknown>)
    .filter(([k]) => !isInternalSpecKey(k))
    .map(([k, v]) => {
      const unit = specUnit(k);
      const val = v == null ? '' : String(v);
      return { key: k, label: specName(k), value: unit ? `${val} ${unit}` : val };
    });
}

/** 计量项名称；未知编码原样返回 */
export function metricName(code: string): string {
  const m = METRIC_META[code];
  if (!m) return code;
  return isZh() ? m.zh : m.en;
}

/* ------------------------------------------------------------------ */
/* 按商品规格模板翻译（2026-09-13 内测反馈：魔方 V10 通用产品的规格键是上游   */
/* 配置项 id，值是子项 id，查表翻不出来，页面上只剩「338454 1604301」）        */
/* ------------------------------------------------------------------ */

/** 一个商品的规格翻译表：code → 名称/单位/选项值→选项文案 */
export interface SpecLabelMap {
  [code: string]: {
    name: string;
    unit: string;
    options: Record<string, string>;
  };
}

const labelCache = new Map<string, Promise<SpecLabelMap>>();

/**
 * 拉商品的规格模板做成翻译表，按商品 id 缓存（同一页里多台实例通常同一个商品）。
 * 用户端走公开商品接口；管理端 token 打不通公开接口，改走管理端模板/选项接口。
 * 拉不到（商品已删、无权限）返回空表，调用方回退到查表/原样，不会报错。
 * api 模块动态引入：本文件被列表/详情/弹窗到处引用，静态引入会把 request → i18n 绕成环。
 */
export function loadSpecLabels(productId: unknown): Promise<SpecLabelMap> {
  const pid = Number(productId);
  if (!pid) return Promise.resolve({});
  // 同一浏览器里管理端/用户端两种身份的接口不同，缓存键带上身份
  const mode = getLoginMode();
  const cacheKey = `${mode}:${pid}`;
  const hit = labelCache.get(cacheKey);
  if (hit) return hit;
  const p = (async (): Promise<SpecLabelMap> => {
    try {
      const map: SpecLabelMap = {};
      if (mode === 'admin') {
        const { adminListSpecTemplates, adminListSpecOptions } = await import(
          '@/api/smart/admin-catalog'
        );
        const tpls: any[] = (await adminListSpecTemplates(pid)).list || [];
        await Promise.all(
          tpls.map(async (t: any) => {
            const options: Record<string, string> = {};
            if (t.input_type === 'select' || t.input_type === 'radio') {
              try {
                for (const o of (await adminListSpecOptions(t.id)).list || []) {
                  options[String(o.value)] = String(o.label ?? o.value);
                }
              } catch {
                /* 选项拉不到就只翻名称 */
              }
            }
            map[String(t.code)] = {
              name: String(t.name || ''),
              unit: String(t.unit || ''),
              options
            };
          })
        );
      } else {
        const { getProductDetail } = await import('@/api/smart/market');
        const d = await getProductDetail(pid);
        for (const t of d.spec_templates || []) {
          const options: Record<string, string> = {};
          for (const o of t.options || []) {
            options[String(o.value)] = String(o.label ?? o.value);
          }
          map[String(t.code)] = {
            name: String(t.name || ''),
            unit: String(t.unit || ''),
            options
          };
        }
      }
      return map;
    } catch {
      return {};
    }
  })();
  labelCache.set(cacheKey, p);
  return p;
}

/** 单条翻译：模板有名就用模板名和选项文案，没有再退回查表 */
function resolveOne(
  code: string,
  value: unknown,
  map?: SpecLabelMap | null
): { label: string; value: string } {
  const raw = value == null ? '' : String(value);
  const m = map?.[code];
  if (m) {
    const label = m.name || specName(code);
    const text = m.options[raw] ?? raw;
    const unit = m.options[raw] ? '' : m.unit || specUnit(code);
    return { label, value: unit ? `${text} ${unit}` : text };
  }
  const unit = specUnit(code);
  return { label: specName(code), value: unit ? `${raw} ${unit}` : raw };
}

/**
 * 规格里后端自己用的内部键（下划线开头：`_route_id`、`_domain_id`、`_addons`…），显示规格时一律不列。
 * **这个过滤必须留着**：后端 971cc1aa 起订单、实例、开通结果页返回的规格里又有 `_addons` 了
 * （增值服务明细，一个 {id, name, price} 的数组；它是已发布的开发者文档里的字段，40cf487 去掉过、这次恢复），
 * 不过滤的话规格里会多出一项「_addons [object Object]」。`_route_id` / `_domain_id` 后端照旧不返回
 * （线路、可用区用单独的 route_id / domain_id 等字段），老后端、原样搬表的数据还会带，一并过滤。
 * 前端不从规格里读这些键；增值服务目前只在购物车（车行的 addons 字段）和选购页显示，
 * 订单 / 实例详情没有单独的一栏。单测 spec-label.test.ts（放在这个目录是因为这里的代码不过主工程的严格类型检查）。
 */
export const isInternalSpecKey = (k: string) => k.startsWith('_');

/** 整组（带模板）：「CPU 2 核 / 线路 CN2」，列表页用 */
export function specsTextWith(
  specs: unknown,
  map?: SpecLabelMap | null,
  sep = ' / '
): string {
  if (!specs || typeof specs !== 'object') return '';
  return Object.entries(specs as Record<string, unknown>)
    .filter(([k]) => !isInternalSpecKey(k))
    .map(([k, v]) => {
      const r = resolveOne(k, v, map);
      return `${r.label} ${r.value}`;
    })
    .join(sep);
}

/** 详情页键值对（带模板） */
export function specEntriesWith(
  specs: unknown,
  map?: SpecLabelMap | null
): { key: string; label: string; value: string }[] {
  if (!specs || typeof specs !== 'object') return [];
  return Object.entries(specs as Record<string, unknown>)
    .filter(([k]) => !isInternalSpecKey(k))
    .map(([k, v]) => ({
      key: k,
      ...resolveOne(k, v, map)
    }));
}
