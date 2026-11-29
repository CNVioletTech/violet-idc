import { listIcons } from '@vben/icons';

/**
 * 图标选择器要列的图标名。
 *
 * 原来是去 Iconify 的公共接口取整套图标集的名单；控制台是客户自己部署的，
 * 不能在运行时向外部服务发请求，图标也只渲染本地登记过的（见 @vben-core/icons 的 registry.ts），
 * 所以这里只列本地登记过的、这个前缀下的图标。
 * @param prefix 图标集名称
 * @returns 图标集中包含的所有图标名称
 */
export async function fetchIconsData(prefix: string): Promise<string[]> {
  return listIcons('', prefix);
}
