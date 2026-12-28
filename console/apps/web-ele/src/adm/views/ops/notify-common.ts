/**
 * 邮件模板 / 短信模板 / 发送设置 三页共用：事件目录拉取与分组。
 * 目录来自后端 notify_service.Catalog()，前端不写死事件清单。
 */
import { ref } from 'vue';
import {
  getNotifyCatalog,
  type NotifyCategoryDef,
  type NotifyEventDef
} from '@/api/smart/admin-system';

const categories = ref<NotifyCategoryDef[]>([]);
const events = ref<NotifyEventDef[]>([]);
let loaded: Promise<void> | null = null;

/** 供需要感知失败（放进 load-gate）的页面用：没取到时不吞错 */
export async function ensureNotifyCatalog(): Promise<void> {
  if (categories.value.length > 0 && events.value.length > 0) return;
  const d = await getNotifyCatalog();
  categories.value = d.categories || [];
  events.value = d.events || [];
}

/** 目录只拉一次（三个页面共享缓存，目录本身是代码常量不会变） */
export function useNotifyCatalog() {
  if (!loaded) {
    loaded = ensureNotifyCatalog().catch(() => {
      loaded = null;
    });
  }
  const eventOf = (key: string) => events.value.find((e) => e.key === key);
  const eventLabel = (key: string) => eventOf(key)?.label || key;
  const categoryLabel = (key: string) =>
    categories.value.find((c) => c.key === key)?.label || key || '其它';
  return {
    categories,
    events,
    ready: loaded,
    eventOf,
    eventLabel,
    categoryLabel
  };
}

/** 复制文本（用于变量占位符 chip） */
export async function copyText(s: string) {
  try {
    await navigator.clipboard.writeText(s);
    return true;
  } catch {
    return false;
  }
}
