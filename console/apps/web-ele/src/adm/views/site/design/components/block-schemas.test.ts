import { describe, expect, it } from 'vitest';

import { enBiz } from '#/adm/i18n/lang/en-biz';
import { enConsole } from '#/adm/i18n/lang/en-console';

import { BLOCK_SCHEMAS, checkLines } from './block-schemas';

/**
 * 首页装修 › 更多栏目 ›「官网固定文案」（2.6.0.0，block_key = home_copy）的字段定义。
 * 后端 biz/handler/sitecms/storefront_blocks.go 的 homeCopyBlock / normalizeHomeCopy 是准绳：
 * 键名对不上的格子存不进去（后端丢掉不认识的键），字数上限写大了会被后端悄悄截断。
 */
const schema = BLOCK_SCHEMAS.find((s) => s.key === 'home_copy')!;
const field = (key: string) => schema.fields.find((f) => f.key === key)!;

describe('官网固定文案（home_copy）的字段定义', () => {
  it('单个对象；留空 = 出厂文字，所以没有必填项', () => {
    expect(schema.name).toBe('官网固定文案');
    expect(schema.single).toBe(true);
    expect(schema.factory).toBe(true);
    expect(schema.fields.filter((f) => f.required)).toEqual([]);
  });

  it('键名、类型、字数上限和后端一一对应', () => {
    expect(
      schema.fields.map((f) => [f.key, f.type, f.max ?? null] as const),
    ).toEqual([
      ['products_sub', 'text', 60],
      ['products_hero', 'text', 60],
      ['console_hidden', 'switch', null],
      ['console_title', 'text', 30],
      ['console_desc', 'text', 60],
      ['console_points', 'textarea', null],
      ['steps_hidden', 'switch', null],
      ['steps_title', 'text', 20],
      ['steps_desc', 'text', 60],
      ['step1_title', 'text', 10],
      ['step1_desc', 'text', 30],
      ['step2_title', 'text', 10],
      ['step2_desc', 'text', 30],
      ['step3_title', 'text', 10],
      ['step3_desc', 'text', 30],
      ['step4_title', 'text', 10],
      ['step4_desc', 'text', 30],
      ['lead_placeholder', 'text', 60],
    ]);
    // 要点：一行一条，最多 8 行、每行 20 字
    expect(field('console_points').lines).toEqual({ count: 8, length: 20 });
  });

  it('灰字（placeholder）就是官网的出厂文字，也都在字数上限以内', () => {
    expect(field('console_title').placeholder).toBe(
      '买完之后，在控制台里全都自己来',
    );
    expect(field('console_desc').placeholder).toBe(
      '不用发工单等人处理，常用操作在控制台点一下就完成。',
    );
    expect(field('console_points').placeholder?.split('\n')).toEqual([
      '开机、关机、重启',
      '重装系统',
      '网页远程控制台',
      '修改密码',
      '用量监控图表',
      '续费、升级配置',
      '工单与发票',
      '余额与账单',
    ]);
    expect(field('steps_title').placeholder).toBe('四步上云');
    expect(field('steps_desc').placeholder).toBe(
      '不用联系销售，也不用等人工，全程自己在线完成',
    );
    expect(
      [1, 2, 3, 4].map((n) => [
        field(`step${n}_title`).placeholder,
        field(`step${n}_desc`).placeholder,
      ]),
    ).toEqual([
      ['注册账号', '手机号或邮箱注册，几十秒完成'],
      ['选择配置', '选好规格和时长，价格实时计算'],
      ['在线支付', '在线付款或用账户余额支付'],
      ['自动开通', '系统自动开通，在控制台里管理'],
    ]);
    expect(field('products_hero').placeholder).toBe(
      '共 {n} 款在售，在线下单，系统自动开通。',
    );
    // 关于我们留言框：新的中性说法，不再提具体产品
    expect(field('lead_placeholder').placeholder).toBe(
      '简单说说你的需求，比如产品类型、数量、配置要求和预算',
    );
    for (const f of schema.fields) {
      if (!f.placeholder) continue;
      if (f.max) expect([...f.placeholder].length).toBeLessThanOrEqual(f.max);
      if (f.lines) expect(checkLines(f.placeholder, f.lines)).toBeNull();
    }
  });

  it('字段按显示的地方分成 4 组，同一组的排在一起', () => {
    const groups = schema.fields.map((f) => f.group);
    expect(groups.every(Boolean)).toBe(true);
    const order = groups.filter((g, i) => g !== groups[i - 1]);
    expect(order).toHaveLength(4);
    expect(new Set(order).size).toBe(4);
  });

  it('界面文字（栏目名、位置、提示、分组、字段名、字段说明）都有英文词条，占位符不少不多', () => {
    const dict: Record<string, string> = { ...enBiz, ...enConsole };
    const texts = new Set(
      [
        schema.name,
        schema.where,
        schema.tip,
        ...schema.fields.flatMap((f) => [f.group, f.label, f.help]),
      ].filter((x): x is string => !!x),
    );
    expect(texts.size).toBeGreaterThan(25);
    const holders = (s: string) =>
      [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).toSorted();
    const bad = [...texts].filter(
      (k) =>
        !dict[k]?.trim() ||
        /[一-鿿]/.test(dict[k]) ||
        holders(k).join(',') !== holders(dict[k]).join(','),
    );
    expect(bad).toEqual([]);
  });
});

describe('checkLines：「一行一条」的格子超没超限', () => {
  const limit = { count: 3, length: 5 };

  it('没超：空行、行首尾空白、Windows 换行都不算', () => {
    expect(checkLines('', limit)).toBeNull();
    expect(checkLines(undefined, limit)).toBeNull();
    expect(checkLines('一二三四五\r\n\r\n  六七八九十  \n\n甲', limit)).toBeNull();
  });

  it('行数超了', () => {
    expect(checkLines('a\nb\nc\nd', limit)).toEqual({ over: 'count' });
  });

  it('某一行太长：说出是第几行（不数空行）', () => {
    expect(checkLines('甲\n\n一二三四五六', limit)).toEqual({
      line: 2,
      over: 'length',
    });
  });

  it('字数按字符算，和后端一样：表情算 1 个字', () => {
    expect(checkLines('😀😀😀😀😀', limit)).toBeNull();
    expect(checkLines('😀😀😀😀😀😀', limit)).toEqual({
      line: 1,
      over: 'length',
    });
  });
});
