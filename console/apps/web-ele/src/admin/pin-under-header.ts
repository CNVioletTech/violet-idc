import { onActivated, onBeforeUnmount, onDeactivated, onMounted } from 'vue';

/**
 * 页面里有「往下滚时固定在顶栏下面」的条（设置总览的搜索栏）时调一下。
 *
 * 光写 position: sticky 不管用（需求表 #21「设置中心页内导航没固定」就是这个原因）：外壳包着内容区的那一层
 * 是 overflow: hidden，浏览器把它当成这根条的滚动容器，而它自己从不滚动，条就永远跟着页面走。
 * 这里在页面挂着的时候给 <html> 加一个类，样式（admin/shell/shell.css 的 .adm-pin-page）把那一层改成
 * overflow: clip——照样裁掉溢出，但不算滚动容器，sticky 就按窗口滚动来算了。离开页面时去掉，别的页面不受影响。
 * 条自己的 top 要让出顶栏和页签栏的高度（外壳写在 --vben-header-height 上），不然会被固定的顶栏盖住。
 */
const CLASS = 'adm-pin-page';

export function usePinUnderHeader() {
  const on = () => document.documentElement.classList.add(CLASS);
  const off = () => document.documentElement.classList.remove(CLASS);
  onMounted(on);
  onActivated(on);
  onDeactivated(off);
  onBeforeUnmount(off);
}
