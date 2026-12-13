/**
 * 客户控制台「支持与服务」（views/support：我的工单、工单详情、服务公告、站内信、附件上传）的英文词条。
 *
 * key 是中文原文（和页面里 t('…') 写的一字不差，带 {占位符} 的整句也是）；中文下不查词表，按原文显示。
 * 由 console/i18n.ts 按 glob（console/lang/en-*.ts）加载，选了英文才加载。
 * 菜单项标题（我的工单、站内信、服务公告）在 en-shell.ts，通用词（取消、查看、状态、操作、全部、未知、重试）在 en-common.ts，这里不重复。
 *
 * 不翻的：工单标题和内容、客服的名字、后台配的工单分类名、公告标题和正文、站内信的标题和内容（都是数据）。
 */
const en: Record<string, string> = {
  // ---- 我的工单：页签、表头、状态（api/account.ts 的 TICKET_STATUS / TICKET_PRIORITY） ----
  提交工单: 'New ticket',
  待处理: 'Open',
  处理中: 'In progress',
  已回复: 'Replied',
  已关闭: 'Closed',
  标题: 'Subject',
  分类: 'Category',
  优先级: 'Priority',
  最近回复: 'Last reply',
  未分类: 'Uncategorized',
  低: 'Low',
  中: 'Normal',
  高: 'High',
  紧急: 'Urgent',
  '{n} 条回复': '{n} replies',
  还没有工单: 'No tickets yet',
  这个状态下没有工单: 'No tickets in this status',
  '遇到问题随时提交，我们会尽快回复。':
    'Open a ticket whenever you run into a problem. We will reply as soon as we can.',

  // ---- 提交工单弹窗 ----
  问题分类: 'Category',
  一句话说明问题: 'Summarize the problem in one sentence',
  问题描述: 'Description',
  '写上是哪台实例、什么时候开始的、你做过什么操作、看到的报错原文。不要写密码。':
    'Tell us which instance, when it started, what you did, and the exact error message. Do not include passwords.',
  附件: 'Attachments',
  紧急程度: 'Urgency',
  '标题至少写 4 个字': 'The subject needs at least 4 characters',
  '问题描述至少写 10 个字，写清楚更容易一次解决':
    'The description needs at least 10 characters. Clear details help us solve it in one go.',
  '还有附件没传好：等它传完，或者把传失败的移除':
    'Some attachments are not ready: wait for them to finish, or remove the failed ones',
  '工单已提交，有回复会按你的消息设置通知你':
    'Ticket submitted. We will notify you of replies according to your notification settings.',

  // ---- 工单详情 ----
  没有找到这张工单: 'Ticket not found',
  回到我的工单: 'Back to my tickets',
  提交时间: 'Submitted',
  关闭工单: 'Close ticket',
  沟通记录: 'Conversation',
  我: 'Me',
  客服: 'Staff',
  补充说明或回复: 'Add details or reply',
  发送: 'Send',
  先写点内容再发送: 'Write something before sending',
  '问题解决了就可以关闭。关闭后不能再回复，有新问题请另提工单。':
    'Close the ticket once the problem is solved. You cannot reply after closing; open a new ticket for new problems.',
  先不关: 'Not now',
  工单已关闭: 'Ticket closed',
  '这张工单已关闭。你的评价：': 'This ticket is closed. Your rating:',
  '这张工单已关闭。这次服务怎么样？':
    'This ticket is closed. How was the service?',
  '{n} 星': '{n} star(s)',
  谢谢你的评价: 'Thanks for your rating',

  // ---- 附件上传框、附件列表（parts/attach-box.vue、attach-list.vue；后台也用这两个组件，
  //      英文和后台词表 adm/i18n/lang/en-console.ts 里的保持一样） ----
  上传失败: 'Upload failed',
  '最多带 {v1} 个附件，多出来的没有加':
    'Up to {v1} attachments; the extra ones were not added',
  '「{v1}」的类型不支持': 'The type of "{v1}" is not supported',
  '「{v1}」有 {v2}，超过 {v3} MB 的上限':
    '"{v1}" is {v2}, over the {v3} MB limit',
  '；': '; ',
  '已经加满 {v1} 个附件': 'All {v1} attachment slots are used',
  '把文件拖到这里，或': 'Drop files here, or ',
  点击选择: 'click to choose',
  '；截图可以直接粘贴': '; screenshots can be pasted directly',
  '最多 {v1} 个，单个不超过 {v2} MB。支持图片和 {v3}':
    'Up to {v1} files, {v2} MB each. Images and {v3} are supported.',
  '正在上传…': 'Uploading…',
  '移除 {v1}': 'Remove {v1}',
  这个附件暂时下载不了: 'This attachment cannot be downloaded right now',
  '{v1}，点击放大': '{v1}, click to enlarge',
  '{v1}（看不了）': '{v1} (unavailable)',
  '下载 {v1}': 'Download {v1}',

  // ---- 服务公告（分类是 api/account.ts 的 NOTICE_CATEGORY） ----
  // 「公告」（没有分类时的兜底）在 en-overview.ts 里已有
  活动: 'Promotion',
  维护: 'Maintenance',
  动态: 'News',
  通知: 'Notice',
  产品: 'Product',
  '这条公告没有正文。': 'This announcement has no content.',
  暂时没有公告: 'No announcements yet',

  // ---- 站内信 ----
  全部标为已读: 'Mark all as read',
  未读: 'Unread',
  已全部标为已读: 'All marked as read',
  删除这条: 'Delete this message',
  没有未读的消息: 'No unread messages',
  还没有消息: 'No messages yet',

  // =====================================================================
  // 第 3 批：帮助文档、服务状态、公开的服务状态页
  // =====================================================================
  // ---- 帮助文档 ----
  搜索标题: 'Search by title',
  清除: 'Clear',
  'doc:标题': 'Title',
  浏览: 'Views',
  '浏览 {n}': '{n} views',
  '更新于 {time}': 'Updated {time}',
  没有找到相关文档: 'No matching articles',
  还没有帮助文档: 'No help articles yet',

  // ---- 服务状态（登录后菜单里的） ----
  全部系统运行正常: 'All systems operational',
  部分系统性能下降: 'Some systems are degraded',
  存在服务中断: 'Service disruption',
  '近 90 天可用性 {uptime}% · 更新于 {time}':
    '{uptime}% uptime over the last 90 days · updated {time}',
  组件: 'Component',
  'status:正常': 'Operational',
  降级: 'Degraded',
  故障: 'Outage',
  暂无监控组件: 'No components are being monitored',
  近期事件: 'Recent incidents',

  // ---- 公开的服务状态页 ----
  所有系统运行正常: 'All systems operational',
  部分服务性能下降: 'Some services are degraded',
  部分服务出现故障: 'Some services are down',
  重大故障处理中: 'Major outage, being worked on',
  计划维护中: 'Scheduled maintenance in progress',
  '近 90 天整体可用性 {uptime}%':
    '{uptime}% overall uptime over the last 90 days',
  服务组件: 'Components',
  暂未配置服务组件: 'No components configured yet',
  性能下降: 'Degraded',
  部分故障: 'Partial outage',
  重大故障: 'Major outage',
  维护中: 'Maintenance',
  轻微影响: 'Minor impact',
  服务中断: 'Outage',
  '90 天前': '90 days ago',
  '可用性 {uptime}%': '{uptime}% uptime',
  '近 90 天事件': 'Incidents in the last 90 days',
  '近 90 天无故障记录': 'No incidents in the last 90 days',
  调查中: 'Investigating',
  已定位: 'Identified',
  修复中: 'Fixing',
  已恢复: 'Resolved',
  进行中: 'Ongoing',
  更新: 'Update',
  计划维护: 'Maintenance',
  本页面每分钟自动刷新: 'This page refreshes every minute',
};

export default en;
