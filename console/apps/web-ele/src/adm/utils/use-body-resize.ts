import { onBeforeUnmount, onMounted } from 'vue';

/** 窗口大小变了以后调用 hook（图表要跟着重排） */
export function useBodyResize(hook: () => void) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const onResize = () => {
    clearTimeout(timer);
    timer = setTimeout(hook, 150);
  };
  onMounted(() => window.addEventListener('resize', onResize));
  onBeforeUnmount(() => {
    clearTimeout(timer);
    window.removeEventListener('resize', onResize);
  });
}
