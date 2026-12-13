/**
 * 客户控制台各页面都会用到的通用词条（按钮、表头、翻页、常见提示）。
 *
 * key 是中文原文；由 console/i18n.ts 按 glob（console/lang/en-*.ts）加载，选了英文才加载。
 * 各中心自己的词条放各自的文件（en-billing.ts、en-account.ts、en-support.ts……）。
 * 同一个 key 可以在几个文件里都出现，但英文必须一样（console/lang/coverage.test.ts 会查）。
 */
const en: Record<string, string> = {
  // ---- 按钮 ----
  确定: 'OK',
  取消: 'Cancel',
  保存: 'Save',
  提交: 'Submit',
  关闭: 'Close',
  返回: 'Back',
  删除: 'Delete',
  修改: 'Edit',
  编辑: 'Edit',
  查看: 'View',
  详情: 'Details',
  新建: 'New',
  添加: 'Add',
  复制: 'Copy',
  刷新: 'Refresh',
  重试: 'Retry',
  搜索: 'Search',
  重置: 'Reset',
  下载: 'Download',
  上传: 'Upload',
  打印: 'Print',
  启用: 'Enable',
  停用: 'Disable',
  知道了: 'Got it',
  下一步: 'Next',
  上一步: 'Back',
  完成: 'Done',

  // ---- 表头、常见字段 ----
  全部: 'All',
  操作: 'Actions',
  状态: 'Status',
  时间: 'Time',
  金额: 'Amount',
  名称: 'Name',
  备注: 'Note',
  类型: 'Type',
  说明: 'Description',
  创建时间: 'Created',
  更新时间: 'Updated',
  未知: 'Unknown',
  无: 'None',
  是: 'Yes',
  否: 'No',

  // ---- 翻页（views/billing/parts/pager.vue） ----
  '共 {n} 条': '{n} total',
  上一页: 'Previous',
  下一页: 'Next',
  '第 {page} / {pages} 页': 'Page {page} of {pages}',

  // ---- 常见提示 ----
  已复制: 'Copied',
  '复制失败，请手动选择复制':
    'Copy failed. Select the text and copy it manually',
  保存成功: 'Saved',
  已保存: 'Saved',
  已删除: 'Deleted',
  已提交: 'Submitted',
  操作成功: 'Done',
  '加载中…': 'Loading…',
  '加载失败，请稍后重试': 'Failed to load. Please try again later.',
  提示: 'Notice',
  请输入: 'Please enter',
  请选择: 'Please select',
  选填: 'Optional',
  必填: 'Required',
};

export default en;
