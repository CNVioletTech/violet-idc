import { onBeforeUnmount, ref } from 'vue';

/**
 * 当前是不是窄屏（手机宽度）。页面据此把表格换成更紧凑的排法。
 * onChange 在宽窄切换时调用。
 */
export function useMobile(onChange?: (mobile: boolean) => void) {
  const query = window.matchMedia('(max-width: 768px)');
  const mobile = ref(query.matches);
  const sync = () => {
    mobile.value = query.matches;
    onChange?.(query.matches);
  };
  query.addEventListener('change', sync);
  onBeforeUnmount(() => query.removeEventListener('change', sync));
  return { mobile };
}
