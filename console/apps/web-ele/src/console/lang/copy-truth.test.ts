import { readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { describe, expect, it } from 'vitest';

import { MEMBER_ROLE } from '#/api/account';

/**
 * 几句对客户的承诺要和程序真做到的一致（2.6.3.4）。这里守着：说过头的旧话不能再写回来，新话里该有的那半句要在。
 * 只查源文件里的字，页面怎么显示由各页自己的单测管。
 */
const SRC = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');
const read = (file: string) => readFileSync(path.join(SRC, file), 'utf8');

describe('对客户说的话要是实话', () => {
  it('退订：程序只终止机器、不动钱，确认框不能说「按退款规则退」（webc1-04）', () => {
    const page = read('views/instance/detail.vue');
    expect(page).not.toContain('退款规则');
    expect(page).toContain('退订不会自动退款');
    expect(page).toContain('需要退款请先联系客服，不要先退订');
    expect(read('api/instance.ts')).not.toContain('按规则退款');
    expect(read('console/lang/en-instance.ts')).not.toContain('refund rules');
  });

  it('开票：现在只有按量、后付费的账单能开，充值页和发票页不能说「按订单开票」（webc1-08）', () => {
    const recharge = read('views/billing/recharge.vue');
    expect(recharge).not.toContain('按订单开票');
    expect(recharge).toContain('按量、后付费的账单');
    expect(recharge).toContain('包年包月的订单要开票，请联系客服');
    const invoices = read('views/billing/invoices.vue');
    expect(invoices).not.toContain("t('还没有已支付的账单可以开票')");
    expect(invoices.match(/只支持按量、后付费的账单开票/g)?.length).toBe(2);
    expect(read('console/lang/en-billing.ts')).not.toContain(
      'invoices are issued per order',
    );
  });

  it('子账号「管理员」：前后端都让它管子账号，说明不能写「除了管理子账号以外」（webc2-05）', () => {
    const desc = MEMBER_ROLE.admin!.desc;
    expect(desc).not.toContain('除了管理子账号以外');
    expect(desc).toContain('管理子账号');
    // 提现只有主账号能做（后端 financeWriteDenyPrefixes、asset_service/withdraw.go）
    expect(desc).toContain('提现');
  });

  it('重装：不打「数据盘不受影响」的包票，也不建议「先创建快照」——有的机型重装是整机重建，快照一起删（webc1-17）', () => {
    const tab = read('views/instance/parts/system-tab.vue');
    expect(tab).not.toContain('数据盘不受影响');
    expect(tab).not.toContain('建议先创建快照');
    expect(tab.match(/快照也会一起删除/g)?.length).toBe(2);
    const en = read('console/lang/en-instance.ts');
    expect(en).not.toContain('data disks are not affected');
    expect(en).not.toContain('Take a snapshot first');
  });

  it('余额提醒：跌破预警线时提醒一次，不是「每天最多一次」（丙路约定第 2 节）', () => {
    const dialog = read('views/billing/parts/balance-alert-dialog.vue');
    expect(dialog).not.toContain('每天最多');
    expect(dialog).toContain('跌破预警线时提醒一次');
    expect(read('console/lang/en-billing.ts')).not.toContain(
      'At most one alert a day',
    );
  });
});
