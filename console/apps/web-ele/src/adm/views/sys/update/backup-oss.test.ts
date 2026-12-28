import { describe, expect, it } from 'vitest';

import {
  backupDownloadUrl,
  backupOssDownloadUrl,
  backupOssState,
} from '@/api/smart/backup';

describe('备份列表：对象存储那一份', () => {
  it('下载走后台转发：本机下载地址后面加 from=oss，不直接用回包里的地址', () => {
    const name = 'smart-20261223-0300.sql.gz';
    expect(backupOssDownloadUrl(name)).toBe(
      `${backupDownloadUrl(name)}?from=oss`,
    );
    expect(backupOssDownloadUrl(name)).toContain(
      '/v1/admin/backups/smart-20261223-0300.sql.gz?from=oss',
    );
  });

  it('没传过、传过且私有、旧版本传的没设私有，三种分得开', () => {
    expect(backupOssState({ oss_url: '' })).toBe('none');
    expect(backupOssState({})).toBe('none');
    expect(backupOssState({ oss_url: '/api/v1/admin/backups/a?from=oss' })).toBe(
      'private',
    );
    expect(
      backupOssState({
        oss_public: true,
        oss_url: '/api/v1/admin/backups/a?from=oss',
      }),
    ).toBe('public');
  });

  it('对照：没传过的就算带着 oss_public 也不标（没有那一份）', () => {
    expect(backupOssState({ oss_public: true })).toBe('none');
  });
});
