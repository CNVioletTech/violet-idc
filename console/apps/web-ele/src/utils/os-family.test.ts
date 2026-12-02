import { describe, expect, it } from 'vitest';

import {
  compareVersionDesc,
  groupByFamily,
  isOsSpec,
  osFamily,
  worthGrouping,
} from './os-family';

/** 主人 12-01 截图里老财务上游的 62 个系统选项（「族 族-版本」） */
const FINANCE =
  `AlmaLinux AlmaLinux-8.8-x64|AlmaLinux AlmaLinux-9.2-x64|CentOS CentOS-7.6.1810-x64|CentOS CentOS-8.1.1911-x64|CentOS CentOS-7.0.1406-x64|CentOS CentOS-7.1.1503-x64|CentOS CentOS-7.2.1511-x64|CentOS CentOS-7.3.1611-x64|CentOS CentOS-7.4.1708-x64|CentOS CentOS-7.5.1804-x64|CentOS CentOS-7.7.1908-x64|CentOS CentOS-7.8.2003-x64|CentOS CentOS-8.0.1905-x64|CentOS CentOS-8.2.2004-x64|CentOS CentOS-6.8.1607-x64|CentOS CentOS-6.10.1907-x64|CentOS CentOS-6.3.1206-x64|CentOS CentOS-6.7.1504-x64|CentOS CentOS-6.9.1704-x64|CentOS CentOS-6.10.1907-x32|CentOS CentOS-8-Stream-x64|CentOS CentOS-7.9.2111-x64|CentOS CentOS-8.3.2011-x64|CentOS CentOS-8.4.2105-x64|CentOS CentOS-9-Stream-x64|CentOS CentOS-8.5.2111-x64|Debian Debian-9.12.1-x64|Debian Debian-10.3.3-x64|Debian Debian-11.1-x64|Debian Debian-12.0_x64|Fedora Fedora-25-x64|Fedora Fedora-26-x64|Fedora Fedora-27-x64|Fedora Fedora-28-x64|Fedora Fedora-29-x64|Fedora Fedora-30-x64|Fedora Fedora-31-x64|Fedora Fedora-32-x64|OpenEuler OpenEuler-22.03-LTS-SP1-x64|OpenEuler openEuler-22.03-LTS-SP2|OpenEuler openEuler-24.03-LTS|Rocky Rocky-linux-8.8-x64|Rocky Rocky-linux-9.2-x64|TencentOS-Server TencentOS-Server-2.4-x86_64|TencentOS-Server TencentOS-Server-3.1-x86_64|TencentOS-Server TencentOS-Server-3.3-x86_64|TencentOS-Server TencentOS-Server-4.0-x86_64|TencentOS-Server TencentOS-Server-4.2-x86_64|Ubuntu Ubuntu-16.04-x64|Ubuntu Ubuntu-18.04-x64|Ubuntu Ubuntu-20.04.1-x64|Ubuntu Ubuntu-22.04-x64|Ubuntu Ubuntu-24.04.1-x64|Windows Windows-2008R2-Datacenter-cn|Windows Windows-2012R2-Datacenter-cn|Windows Windows-2016-Datacenter-cn|Windows Windows-2019-Datacenter-cn|Windows Windows-2003-Enterprise-cn|Windows Windows7_enterprise-cn|Windows Windows10-cn|Windows Windows-2008R2-Enterprise-cn|Windows Windows-2022-Datacenter-cn`.split(
    '|',
  );

function count(list: string[]) {
  const out: Record<string, number> = {};
  for (const k of list) out[k] = (out[k] ?? 0) + 1;
  return out;
}

describe('osFamily', () => {
  it('老财务的 62 个选项分成 9 族，没有落到「其他」的', () => {
    expect(FINANCE).toHaveLength(62);
    expect(count(FINANCE.map((l) => osFamily(l).family))).toEqual({
      AlmaLinux: 2,
      CentOS: 24,
      Debian: 4,
      Fedora: 8,
      openEuler: 3,
      'Rocky Linux': 2,
      TencentOS: 5,
      Ubuntu: 5,
      Windows: 9,
    });
  });

  it('「族 族-版本」去掉重复的族名', () => {
    expect(osFamily('AlmaLinux AlmaLinux-8.8-x64')).toEqual({
      family: 'AlmaLinux',
      version: 'AlmaLinux-8.8-x64',
    });
    expect(osFamily('TencentOS-Server TencentOS-Server-3.1-x86_64')).toEqual({
      family: 'TencentOS',
      version: 'TencentOS-Server-3.1-x86_64',
    });
    expect(osFamily('OpenEuler openEuler-24.03-LTS').version).toBe(
      'openEuler-24.03-LTS',
    );
  });

  it('魔方云直连的写法', () => {
    expect(osFamily('Windows / Windows-2019-Datacenter-cn')).toEqual({
      family: 'Windows',
      version: 'Windows-2019-Datacenter-cn',
    });
    expect(osFamily('CentOS-7.6.1810-x64').family).toBe('CentOS');
    // 以前按第一个横线拆：Windows7_enterprise、Windows10 各成一族，OpenEuler / openEuler 分成两族
    expect(osFamily('Windows7_enterprise-cn').family).toBe('Windows');
    expect(osFamily('Windows10-cn').family).toBe('Windows');
    expect(osFamily('OpenEuler-22.03-LTS-SP1-x64').family).toBe('openEuler');
    expect(osFamily('openEuler-24.03-LTS').family).toBe('openEuler');
    expect(osFamily('Rocky-linux-9.2-x64').family).toBe('Rocky Linux');
  });

  it('组名单独给的（魔方云镜像的 group_name）', () => {
    expect(osFamily('2019 数据中心版', 'Windows').family).toBe('Windows');
    expect(osFamily('v3', 'MyOS')).toEqual({ family: 'MyOS', version: 'v3' });
  });

  it('pve 模板、V10 镜像名', () => {
    expect(osFamily('debian-12-cloudinit (9001)').family).toBe('Debian');
    expect(osFamily('win2019-template (9002)').family).toBe('Windows');
    expect(osFamily('ubuntu22 (9003)').family).toBe('Ubuntu');
    expect(osFamily('tpl-base (9004)').family).toBe('其他');
    expect(osFamily('CentOS 7.9')).toEqual({
      family: 'CentOS',
      version: 'CentOS 7.9',
    });
    expect(osFamily('Windows Server 2019 数据中心版').family).toBe('Windows');
  });

  it('国产系统和其他常见系统', () => {
    const cases: Array<[string, string]> = [
      ['Anolis-8.6-x64', 'Anolis OS'],
      ['龙蜥 8.8', 'Anolis OS'],
      ['Alibaba Cloud Linux 3.2104', 'Alibaba Cloud Linux'],
      ['OpenCloudOS-9.0', 'OpenCloudOS'],
      ['Kylin-V10-SP3', '麒麟'],
      ['统信 UOS 20', '统信 UOS'],
      ['UOS-20-1060e', '统信 UOS'],
      ['Oracle-Linux-9', 'Oracle Linux'],
      ['RHEL-9.2', 'Red Hat'],
      ['openSUSE-Leap-15.5', 'openSUSE'],
      ['FreeBSD-14.0', 'FreeBSD'],
      ['Arch-Linux-2024', 'Arch Linux'],
      ['Alpine-3.19', 'Alpine'],
      ['Kali-2024.1', 'Kali'],
      ['【推荐】CentOS 7.9 宝塔版', 'CentOS'],
      ['Fedora-39', 'Fedora'],
    ];
    for (const [name, family] of cases)
      expect([name, osFamily(name).family]).toEqual([name, family]);
    // 不把别的词认成系统
    expect(osFamily('darwin10').family).toBe('其他');
    expect(osFamily('archive-tool').family).toBe('其他');
  });
});

describe('groupByFamily', () => {
  it('族内从新到旧，「其他」放最后', () => {
    const groups = groupByFamily(
      [
        'tpl-base',
        'Ubuntu Ubuntu-18.04-x64',
        'Ubuntu Ubuntu-24.04.1-x64',
        'Ubuntu Ubuntu-22.04-x64',
        'CentOS CentOS-6.10.1907-x64',
        'CentOS CentOS-6.9.1704-x64',
      ],
      (s) => s,
    );
    expect(groups.map((g) => g.family)).toEqual(['Ubuntu', 'CentOS', '其他']);
    expect(groups[0]!.items.map((i) => i.version)).toEqual([
      'Ubuntu-24.04.1-x64',
      'Ubuntu-22.04-x64',
      'Ubuntu-18.04-x64',
    ]);
    // 6.10 比 6.9 新
    expect(groups[1]!.items.map((i) => i.version)).toEqual([
      'CentOS-6.10.1907-x64',
      'CentOS-6.9.1704-x64',
    ]);
  });

  it('compareVersionDesc', () => {
    expect(
      ['Windows-2012R2', 'Windows-2022', 'Windows-2019'].toSorted(
        compareVersionDesc,
      ),
    ).toEqual(['Windows-2022', 'Windows-2019', 'Windows-2012R2']);
  });
});

describe('什么时候分组', () => {
  it('认规格名、编码', () => {
    expect(isOsSpec({ code: 'os', name: '' })).toBe(true);
    expect(isOsSpec({ code: 'image_id', name: '镜像' })).toBe(true);
    expect(isOsSpec({ code: 'xx', name: '操作系统' })).toBe(true);
    expect(isOsSpec({ code: 'xx', name: 'OS' })).toBe(true);
    expect(isOsSpec({ code: 'cpu', name: 'CPU' })).toBe(false);
    expect(isOsSpec({ code: 'bw', name: '系统盘' })).toBe(false);
  });

  it('不少于 8 个、分得出 2 族才分组', () => {
    expect(worthGrouping(FINANCE)).toBe(true);
    expect(worthGrouping(FINANCE.slice(0, 3))).toBe(false);
    // 8 个全是 CentOS：只有一族，照旧平铺
    expect(worthGrouping(FINANCE.slice(2, 10))).toBe(false);
  });
});
