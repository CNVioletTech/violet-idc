/**
 * 同一个浏览器换了管理员登录以后，先开着的后台标签页整页重进时那句说明（store/auth.ts）的英文词条。
 * 词表按 glob 加载（admin/kit/i18n.ts）。客户端的那一份在 console/lang/en-shell.ts。
 */
export default {
  账号已切换: 'Account switched',
  '这个浏览器已经换成另一个账号登录，页面已按现在登录的账号「{name}」重新打开。之前那个页面上还没提交的内容没有保存。':
    'This browser is now signed in to a different account, so the page was reopened as "{name}". Anything you had not submitted on the previous page was not saved.',
};
