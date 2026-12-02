/**
 * 认操作系统族：选购页的系统镜像、选购页里「操作系统」这类规格、实例的重装系统页共用。
 *
 * 各个来源的系统名写法不一样：
 *  - 魔方老财务上游：同步时把族名拼进了选项名，「AlmaLinux AlmaLinux-8.8-x64」「TencentOS-Server TencentOS-Server-3.1-x86_64」；
 *  - 魔方云直连：「CentOS-7.6.1810-x64」，或者「Windows / Windows-2019-Datacenter-cn」；
 *  - 魔方 V10、PVE：只有镜像名或管理员起的名字，「debian-12-cloudinit (9001)」「win2019-template」。
 *
 * 规则：
 *  1. 能从名称里可靠拆出上游的族名就拆（「族 族-版本」要求后半段以族名开头；「组 / 名」按斜杠拆），版本只留后半段；
 *  2. 族名、名称按内置词表认（不分大小写），认得出就用统一的写法（OpenEuler、openEuler 都是 openEuler）；
 *  3. 都认不出：有上游族名就用上游族名，没有就归到「其他」。
 * 后端不存族名（主人 12-01 定），全靠这里认。
 */

/** 内置词表：前缀的写法、统一的显示名。写在前面的优先 */
const FAMILIES: Array<[string, string]> = [
  [String.raw`win(?:dows)?(?:\s*server)?(?=[\s\d_\-/.]|$)`, 'Windows'],
  [String.raw`centos`, 'CentOS'],
  [String.raw`ubuntu`, 'Ubuntu'],
  [String.raw`debian`, 'Debian'],
  [String.raw`rocky`, 'Rocky Linux'],
  [String.raw`alma`, 'AlmaLinux'],
  [String.raw`fedora`, 'Fedora'],
  [String.raw`open\s?euler`, 'openEuler'],
  [String.raw`tencent\s?os`, 'TencentOS'],
  [String.raw`open\s?cloud\s?os`, 'OpenCloudOS'],
  [String.raw`anolis|龙蜥`, 'Anolis OS'],
  [
    String.raw`alinux|alibaba\s?cloud\s?linux|aliyun\s?linux`,
    'Alibaba Cloud Linux',
  ],
  [String.raw`kylin|麒麟`, '麒麟'],
  [String.raw`uos(?=[\s\d_\-/.]|$)|统信`, '统信 UOS'],
  [String.raw`oracle`, 'Oracle Linux'],
  [String.raw`rhel|red\s?hat`, 'Red Hat'],
  [String.raw`(?:open)?suse|sles`, 'openSUSE'],
  [String.raw`freebsd`, 'FreeBSD'],
  [String.raw`arch(?:\s?linux)?(?=[\s\d_\-/.]|$)`, 'Arch Linux'],
  [String.raw`alpine`, 'Alpine'],
  [String.raw`kali`, 'Kali'],
];

/** 开头就是族名的 */
const PREFIX = FAMILIES.map(
  ([p, name]) => [new RegExp(`^(?:${p})`, 'i'), name] as const,
);
/** 名称中间出现族名的（「【推荐】CentOS 7.9」）：左边不能紧挨字母，免得 darwin 认成 Windows */
const INSIDE = FAMILIES.map(
  ([p, name]) => [new RegExp(`(?:^|[^a-z])(?:${p})`, 'i'), name] as const,
);

export const OTHER_FAMILY = '其他';

function known(s: string): string {
  if (!s) return '';
  return (
    PREFIX.find(([re]) => re.test(s))?.[1] ??
    INSIDE.find(([re]) => re.test(s))?.[1] ??
    ''
  );
}

export interface OsName {
  /** 系统族的显示名（Windows、CentOS、其他……） */
  family: string;
  /** 去掉重复族名后的版本名（AlmaLinux-8.8-x64）；拆不出时就是原名 */
  version: string;
}

/**
 * 一个系统名属于哪一族、版本按钮上写什么。
 * group：来源自己给的组名（魔方云镜像的 group_name），没有就留空。
 */
export function osFamily(label: string, group = ''): OsName {
  const s = String(label ?? '').trim();
  let upstream = String(group ?? '').trim();
  let version = s;
  const slash = s.split(/\s+\/\s+/);
  if (slash.length === 2 && slash[0] && slash[1]) {
    upstream ||= slash[0];
    version = slash[1];
  } else {
    const i = s.search(/\s/);
    const head = i > 0 ? s.slice(0, i) : '';
    const tail = i > 0 ? s.slice(i).trim() : '';
    if (head && tail.toLowerCase().startsWith(head.toLowerCase())) {
      upstream ||= head;
      version = tail;
    }
  }
  const family = known(upstream) || known(version) || upstream || OTHER_FAMILY;
  return { family, version: version || s };
}

/** 名称里的数字串，拿来比版本新旧：8.10 比 8.9 新，2022 比 2019 新 */
const numbers = (s: string) =>
  (s.match(/\d+/g) ?? []).map((n) => Number.parseInt(n, 10));

/** 版本从新到旧：先比名称里的数字（逐段），数字一样再按名称排 */
export function compareVersionDesc(a: string, b: string): number {
  const x = numbers(a);
  const y = numbers(b);
  for (let i = 0; i < Math.max(x.length, y.length); i++) {
    const d = (y[i] ?? -1) - (x[i] ?? -1);
    if (d !== 0) return d;
  }
  return a.localeCompare(b);
}

export interface OsGroup<T> {
  family: string;
  /** 这一族的版本，从新到旧 */
  items: Array<{ item: T; version: string }>;
}

/**
 * 按系统族分组。族的顺序按第一次出现的先后（后台排好的顺序），「其他」放最后；
 * 族内版本从新到旧。
 */
export function groupByFamily<T>(
  list: T[],
  nameOf: (item: T) => string,
  groupOf: (item: T) => string = () => '',
): OsGroup<T>[] {
  const map = new Map<string, OsGroup<T>>();
  for (const item of list) {
    const { family, version } = osFamily(nameOf(item), groupOf(item));
    let g = map.get(family);
    if (!g) {
      g = { family, items: [] };
      map.set(family, g);
    }
    g.items.push({ item, version });
  }
  const out = [...map.values()].map((g) => ({
    ...g,
    items: g.items.toSorted((a, b) => compareVersionDesc(a.version, b.version)),
  }));
  return out.toSorted(
    (a, b) =>
      Number(a.family === OTHER_FAMILY) - Number(b.family === OTHER_FAMILY),
  );
}

/** 规格是不是「操作系统」：按名称或编码认 */
export function isOsSpec(t: { code?: string; name?: string }): boolean {
  const name = String(t.name ?? '')
    .replaceAll(/\s/g, '')
    .toLowerCase();
  const code = String(t.code ?? '').toLowerCase();
  return (
    /^(?:操作系统|系统|镜像|系统镜像|操作系统镜像|os|image)$/.test(name) ||
    /^(?:os|os_id|image|image_id|system|operating_system)$/.test(code)
  );
}

/** 选项少于这个数就照旧平铺：只有三四个系统时不必多点一下 */
export const OS_GROUP_MIN = 8;

/** 一组系统选项值不值得分组：不少于 OS_GROUP_MIN 个，而且分得出至少 2 族 */
export function worthGrouping(labels: string[]): boolean {
  if (labels.length < OS_GROUP_MIN) return false;
  return new Set(labels.map((l) => osFamily(l).family)).size >= 2;
}
