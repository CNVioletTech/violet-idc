/**
 * 2.6.3.4 官网内容管理、首页装修、角色权限、开放接口风控这几处新加的英文词条。
 * 词表按 glob 加载（admin/kit/i18n.ts）。公用词条在 en-load-gate.ts / en-replace-confirm.ts。
 */
export default {
  // ---- 官网内容管理：编辑新闻取全文 ----
  '文章全文没取到，不能保存':
    "The full article failed to load, so it can't be saved",
  '支持常用 HTML 排版标签（如 <p>、<h3>、<ul> 等），保存时会自动过滤脚本等不安全标签':
    'Supports common HTML tags (such as <p>, <h3>, <ul>); unsafe tags like scripts are stripped on save',
  'YYYY-MM-DD 或 YYYY-MM-DD HH:mm:ss，留空为当前时间':
    'YYYY-MM-DD or YYYY-MM-DD HH:mm:ss; leave empty for now',

  // ---- 首页装修：load-gate、目录降级提醒、清空确认 ----
  '商品或分类列表没取到（{v1}），下拉里暂选不到商品；已有的官网配置照常能改和保存。':
    'Product or category list failed to load ({v1}), so the dropdowns are unavailable for now; existing storefront settings can still be edited and saved.',
  '确定清空官网商品配置？分类说明、热门推荐和核心产品设置都会删掉，清空后官网将自动展示已上架商品。':
    'Clear all storefront product settings? Category taglines, featured picks and top recommendations will be removed, and the storefront will automatically show published products.',
  '确定清空': 'Clear',

  // ---- 角色权限分配（weba3-02 + 2.12） ----
  '超级管理员不受权限点约束':
    'Super admins are not restricted by permissions',
  '后端对 super_admin 角色整体放行，这里的勾选不会生效。':
    'The backend grants full access to the super_admin role; selections here have no effect.',
  '搜索权限名称或标识': 'Search by permission name or code',
  '全选': 'Select all',
  '项': 'items',
  '权限已保存，该角色下次请求即刻生效':
    "Permissions saved; changes take effect on the role's next request",
  '权限没取到，不能保存':
    "Permissions failed to load, so they can't be saved",
  '只全选搜出来的权限': 'Select only matching permissions',
  '只清空搜出来的权限': 'Clear only matching permissions',
  '已选 {v1} / {v2} 项': '{v1} / {v2} selected',
  '看得见的已选 {v1} / {v2} 项，另有 {v3} 项没显示':
    '{v1} / {v2} visible selected, plus {v3} hidden',
  '本次改动：新增 {v1} 项，去掉 {v2} 项':
    'Changes: +{v1} added, -{v2} removed',
  '本次未改动': 'No changes',
  '当前有搜索词，但以下未显示的权限也被新勾上了：{v1}。确认一并保存？':
    'A search filter is active, yet these hidden permissions were also newly checked: {v1}. Save them as well?',
  '这次保存会把角色「{v2}」现有的 {v1} 项权限全部清空，底下的管理员下次请求起会没有权限。确定要清空吗？':
    'Saving now will clear all {v1} permissions of role "{v2}", leaving its admins without any permissions from their next request. Clear them all?',

  // ---- 开放接口风控：可售商品白名单 ----
  '商品编号，支持逗号、分号或空格分隔；留空 = 不限制':
    'Product IDs separated by commas, semicolons, or spaces; empty = unlimited',
  '可售商品只能填正整数编号（支持逗号、分号、空格分隔），「{v1}」格式不对':
    'Allowed products must be positive integer IDs (separated by commas, semicolons, or spaces); "{v1}" is invalid'
};
