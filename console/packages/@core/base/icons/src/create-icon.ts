import { defineComponent, h } from 'vue';

// 离线版：只渲染本地登记过的图标（addIcon / addCollection），不会去 Iconify 的公共接口取图标。
// 控制台是客户自己部署的，不能在运行时向外部服务发请求。
import { Icon } from '@iconify/vue/offline';

function createIconifyIcon(icon: string) {
  return defineComponent({
    name: `Icon-${icon}`,
    setup(props, { attrs }) {
      return () => h(Icon, { icon, ...props, ...attrs });
    },
  });
}

export { createIconifyIcon };
