import type { PreviewRow } from './import-result';

import { describe, expect, it } from 'vitest';

import {
  failedRows,
  readImportOutcome,
  remainingRows,
  submittableRows,
} from './import-result';

/** 预览出来的四行：第 3 行预览就标错了，不会提交 */
const preview = (): PreviewRow[] => [
  { data: { name: 'a' }, row_number: 2 },
  { data: { name: '' }, error_msg: '名称必填', has_error: true, row_number: 3 },
  { data: { name: 'b' }, row_number: 4 },
  { data: { name: 'c' }, row_number: 5 },
];

describe('数据导入：确认导入之后怎么收尾', () => {
  it('回包整理：缺字段按 0 和空列表算', () => {
    expect(readImportOutcome({ fail_count: 1, success_count: 2 })).toEqual({
      errors: [],
      fail_count: 1,
      success_count: 2,
    });
    expect(readImportOutcome('导入完成')).toEqual({
      errors: [],
      fail_count: 0,
      success_count: 0,
    });
  });

  it('只提交预览没标错的行', () => {
    expect(submittableRows(preview()).map((r) => r.row_number)).toEqual([
      2, 4, 5,
    ]);
  });

  it('从明细里认出行号和原因；提交的第 N 行按这次提交的顺序认', () => {
    const sent = submittableRows(preview());
    expect([...failedRows(['第 4 行: 数据重复'], sent)!]).toEqual([
      [4, '数据重复'],
    ]);
    expect([...failedRows(['提交的第 3 行: 约束校验失败'], sent)!]).toEqual([
      [5, '约束校验失败'],
    ]);
    expect(failedRows(['导入出错了'], sent)).toBeNull();
  });

  it('导入了一部分：成功的行从待提交里去掉，没导入的留着并标上原因', () => {
    const rows = preview();
    const left = remainingRows(rows, submittableRows(rows), {
      errors: ['第 4 行: 数据重复'],
      fail_count: 1,
      success_count: 2,
    });
    expect(left.identified).toBe(true);
    expect(left.rows.map((r) => r.row_number)).toEqual([3, 4]);
    expect(left.rows[1]?.import_error).toBe('数据重复');
    // 没导入的那一行还能再提交；预览标错的照旧不提交
    expect(submittableRows(left.rows).map((r) => r.row_number)).toEqual([4]);
  });

  it('一行都没写进去：提交过的行全留着', () => {
    const rows = preview();
    const left = remainingRows(rows, submittableRows(rows), {
      errors: ['第 2 行: 数据重复', '第 4 行: 数据重复', '第 5 行: 数据重复'],
      fail_count: 3,
      success_count: 0,
    });
    expect(left.rows.map((r) => r.row_number)).toEqual([2, 3, 4, 5]);
  });

  it('对照：全部成功，只剩预览就标错的那一行', () => {
    const rows = preview();
    const left = remainingRows(rows, submittableRows(rows), {
      errors: [],
      fail_count: 0,
      success_count: 3,
    });
    expect(left.identified).toBe(true);
    expect(left.rows.map((r) => r.row_number)).toEqual([3]);
  });

  it('明细和失败行数对不上：认不出是哪几行，提交过的都去掉，不让再点一次重复写', () => {
    const rows = preview();
    const left = remainingRows(rows, submittableRows(rows), {
      errors: ['第 4 行: 数据重复'],
      fail_count: 2,
      success_count: 1,
    });
    expect(left.identified).toBe(false);
    expect(left.rows.map((r) => r.row_number)).toEqual([3]);
  });
});
