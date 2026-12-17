import { describe, expect, it } from 'vitest';

import {
  infoBrief,
  infoRows,
  recordQuery,
  statusTabs,
  totalOf,
} from './realname-records';

/**
 * 「实名认证 › 全部记录」页面背后的小算法（2.6.0.0 需求表 #12 第 3 条）。
 * 样例照后端 realname_service/records.go 的出参：real_name_info / extra 是 JSON 原文字符串，证件号已经打码，
 * 键被后端按字母重新排过。
 */
describe('实名材料拆成一行一行（infoRows）', () => {
  it('姓名排在证件号前面（后端回来时键是按字母排的）；常见的键换成中文', () => {
    expect(infoRows('{"id_card":"110***********1234","name":"张三"}')).toEqual([
      { key: 'name', label: '姓名', value: '张三' },
      { key: 'id_card', label: '证件号', value: '110***********1234' },
    ]);
    expect(
      infoRows(
        '{"business_license":"911***********0000","company_name":"示例科技有限公司","legal_person":"钱八"}',
      ).map((r) => r.label),
    ).toEqual(['企业名称', '法定代表人', '营业执照号']);
  });

  it('客户自己提交的那种材料（real_name + id_card，联系人在 extra 里）：姓名、证件号、联系人都有中文名', () => {
    expect(
      infoRows('{"id_card":"110***********6789","real_name":"陈九"}'),
    ).toEqual([
      { key: 'real_name', label: '姓名', value: '陈九' },
      { key: 'id_card', label: '证件号', value: '110***********6789' },
    ]);
    expect(
      infoRows('{"contact_phone":"13800000009","contact_name":"陈九"}'),
    ).toEqual([
      { key: 'contact_name', label: '联系人', value: '陈九' },
      { key: 'contact_phone', label: '联系电话', value: '13800000009' },
    ]);
  });

  it('不认识的键原样显示，排在认识的后面、彼此保持原来的先后', () => {
    expect(
      infoRows('{"zz":"1","aa":"2","name":"张三"}').map((r) => [
        r.key,
        r.label,
      ]),
    ).toEqual([
      ['name', '姓名'],
      ['zz', 'zz'],
      ['aa', 'aa'],
    ]);
  });

  it('密文（_enc 结尾）、空值不显示；值是对象的转成 JSON 文字', () => {
    expect(
      infoRows(
        '{"name":"张三","id_card_enc":"AAAA","note":"","more":null,"address":{"city":"北京"}}',
      ),
    ).toEqual([
      { key: 'name', label: '姓名', value: '张三' },
      { key: 'address', label: 'address', value: '{"city":"北京"}' },
    ]);
  });

  it('空串、空对象、不是对象的都算没有；不是 JSON 的整段当一行', () => {
    for (const raw of [undefined, null, '', '   ', '{}', '[]', '"abc"', '12'])
      expect(infoRows(raw)).toEqual([]);
    expect(infoRows('不是 JSON')).toEqual([
      { key: '', label: '', value: '不是 JSON' },
    ]);
  });
});

describe('列表里「实名信息」一格（infoBrief）', () => {
  it('材料里的头两项：姓名 · 打码的证件号', () => {
    expect(
      infoBrief({
        company_name: '',
        real_name_info: '{"id_card":"110***********1234","name":"张三"}',
      }),
    ).toBe('张三 · 110***********1234');
  });

  it('没提交过材料：企业显示企业名称，个人是空串', () => {
    expect(
      infoBrief({ company_name: '示例科技有限公司', real_name_info: '' }),
    ).toBe('示例科技有限公司');
    expect(infoBrief({ company_name: '', real_name_info: '' })).toBe('');
  });
});

describe('状态页签（statusTabs / totalOf）', () => {
  const text = (s: number) => ['未实名', '已实名', '审核中', '认证失败'][s]!;

  it('四个状态按状态值排，带上接口回的人数；0 人也写出来', () => {
    const tabs = statusTabs({ '0': 120, '1': 35, '2': 3, '3': 0 }, text);
    expect(Object.entries(tabs)).toEqual([
      ['0', '未实名 (120)'],
      ['1', '已实名 (35)'],
      ['2', '审核中 (3)'],
      ['3', '认证失败 (0)'],
    ]);
  });

  it('接口没回人数（还没取到、取失败）：只有状态的名字', () => {
    expect(Object.values(statusTabs(undefined, text))).toEqual([
      '未实名',
      '已实名',
      '审核中',
      '认证失败',
    ]);
    // 只回了一部分：没回的不带数字
    expect(statusTabs({ '2': 3 }, text)[2]).toBe('审核中 (3)');
    expect(statusTabs({ '2': 3 }, text)[0]).toBe('未实名');
  });

  it('「全部」的人数是各状态加起来；没回人数时没有', () => {
    expect(totalOf({ '0': 120, '1': 35, '2': 3, '3': 1 })).toBe(159);
    expect(totalOf({ '0': 0, '1': 0, '2': 0, '3': 0 })).toBe(0);
    expect(totalOf(undefined)).toBeUndefined();
    expect(totalOf({})).toBeUndefined();
  });
});

describe('筛选条件 → 接口参数（recordQuery）', () => {
  it('什么都没筛：只有页码和每页条数', () => {
    expect(recordQuery({}, 1, 20)).toEqual({ limit: 20, page: 1 });
    expect(
      recordQuery(
        { keyword: '  ', status: undefined, tenant_type: undefined },
        2,
        10,
      ),
    ).toEqual({ limit: 10, page: 2 });
  });

  it('状态 0（未实名）是有效的筛选，要带上；关键词去掉首尾空白', () => {
    expect(recordQuery({ keyword: ' 示例 ', status: 0 }, 1, 20)).toEqual({
      keyword: '示例',
      limit: 20,
      page: 1,
      status: 0,
    });
    expect(recordQuery({ status: 3 }, 1, 20).status).toBe(3);
  });

  it('类型只认 1（个人）、2（企业）；负的状态（全部）不带', () => {
    expect(recordQuery({ tenant_type: 2 }, 1, 20).tenant_type).toBe(2);
    expect(recordQuery({ tenant_type: 0 }, 1, 20)).toEqual({
      limit: 20,
      page: 1,
    });
    expect(recordQuery({ status: -1 }, 1, 20)).toEqual({ limit: 20, page: 1 });
  });
});
