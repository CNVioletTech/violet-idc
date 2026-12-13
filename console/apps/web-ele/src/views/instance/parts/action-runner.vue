<script lang="ts" setup>
import type { ActionResult, ActionSpec } from '#/api/instance';

import { reactive, ref } from 'vue';

import { ElDialog, ElMessage, ElMessageBox } from 'element-plus';

import { runAction } from '#/api/instance';
import { t } from '#/console/i18n';

import {
  collectParams,
  fieldDefault,
  missingField,
  resultText,
  safeUrl,
} from './plugin-actions';

/**
 * 执行插件自定义动作（#110 A12）：有确认语先确认 → 有参数先填表 → 执行 → 显示结果。
 * 菜单项在 detail.vue 的「更多」里，点了调这里的 start()。口径参考管理端 PluginActionsBar.vue。
 */
const props = defineProps<{ id: number }>();
const emit = defineEmits<{ done: [] }>();

const current = ref<ActionSpec | null>(null);
const dialog = ref(false);
/** 表单值：开关是 true / false，其余是字 */
const form = reactive<Record<string, any>>({});
const running = ref(false);

async function start(a: ActionSpec) {
  if (running.value || !a.enabled) return;
  if (a.confirm) {
    try {
      await ElMessageBox.confirm(a.confirm, a.label, {
        cancelButtonText: t('取消'),
        confirmButtonText: t('确定'),
        type: a.danger ? 'warning' : 'info',
      });
    } catch {
      return;
    }
  }
  if (a.params?.length) {
    current.value = a;
    for (const k of Object.keys(form)) delete form[k];
    for (const f of a.params) form[f.key] = fieldDefault(f);
    dialog.value = true;
    return;
  }
  await run(a);
}

async function submit() {
  const a = current.value;
  if (!a) return;
  const fields = a.params ?? [];
  const miss = missingField(fields, form);
  if (miss) {
    ElMessage.warning(t('请填写{name}', { name: miss.label || miss.key }));
    return;
  }
  if (await run(a, collectParams(fields, form))) dialog.value = false;
}

async function run(a: ActionSpec, params?: Record<string, unknown>) {
  running.value = true;
  try {
    show(a, await runAction(props.id, a.key, params));
    emit('done');
    return true;
  } catch {
    return false; // 失败原因请求层已提示
  } finally {
    running.value = false;
  }
}

function show(a: ActionSpec, r: ActionResult) {
  const url = safeUrl(r.open_url);
  if (url) {
    const win = window.open(url, '_blank');
    if (win) win.opener = null;
    else ElMessage.warning(t('浏览器拦下了新窗口，请允许本站弹出窗口后再试'));
  }
  if (r.message) ElMessage.success(r.message);
  const txt = resultText(r.data);
  if (txt) {
    ElMessageBox.alert(
      r.secret ? `${txt}\n\n${t('只显示这一次，请立即保存。')}` : txt,
      a.label,
      {
        confirmButtonText: r.secret ? t('我已保存') : t('知道了'),
        customStyle: { whiteSpace: 'pre-wrap' } as any,
      },
    ).catch(() => {});
  }
  if (!url && !r.message && !txt) ElMessage.success(t('已执行'));
}

/** 把参数表单收起来（详情页被页签缓存到后台时调：弹窗挂在 body 上，不收会盖在别的页面上） */
function close() {
  dialog.value = false;
}

defineExpose({ close, start });
</script>

<template>
  <ElDialog
    v-model="dialog"
    append-to-body
    :title="current?.label || ''"
    width="460px"
  >
    <form v-if="current" class="ar" @submit.prevent="submit">
      <label v-for="f in current.params" :key="f.key" class="ar-row">
        <span>
          {{ f.label || f.key }}<b v-if="f.required" class="ar-req">*</b>
        </span>
        <span class="ar-field">
          <select v-if="f.type === 'select'" v-model="form[f.key]">
            <option v-if="!f.required" value="">{{ t('不选') }}</option>
            <option
              v-for="o in f.options || []"
              :key="o.value"
              :value="o.value"
            >
              {{ o.label }}
            </option>
          </select>
          <input
            v-else-if="f.type === 'switch'"
            v-model="form[f.key]"
            class="ar-check"
            type="checkbox"
          />
          <textarea
            v-else-if="f.type === 'textarea'"
            v-model="form[f.key]"
            rows="4"
          ></textarea>
          <input
            v-else
            v-model="form[f.key]"
            :inputmode="f.type === 'number' ? 'decimal' : undefined"
            :type="f.type === 'password' ? 'password' : 'text'"
          />
          <small v-if="f.help" class="sc-muted">{{ f.help }}</small>
        </span>
      </label>
      <div class="ar-foot">
        <button class="sc-btn" type="button" @click="dialog = false">
          {{ t('取消') }}
        </button>
        <button
          class="sc-btn"
          :class="current.danger ? 'ar-danger' : 'sc-btn--pri'"
          :disabled="running"
          type="submit"
        >
          {{ t('执行') }}
        </button>
      </div>
    </form>
  </ElDialog>
</template>

<style scoped>
/* 参数表单：照用户端的表单件（Ant Design 的输入框：直角、灰边、聚焦主色光晕） */
.ar {
  font-size: 14px;
}

.ar-row {
  display: grid;
  grid-template-columns: 96px 1fr;
  gap: 12px;
  align-items: start;
  margin-bottom: 16px;
}

.ar-row > span:first-child {
  padding-top: 5px;
  color: rgb(0 0 0 / 88%);
  overflow-wrap: anywhere;
}

.ar-req {
  margin-left: 2px;
  color: #ff4d4f;
}

.ar-field {
  display: grid;
  gap: 4px;
  min-width: 0;
}

.ar-field input:not(.ar-check),
.ar-field select,
.ar-field textarea {
  width: 100%;
  min-height: 32px;
  padding: 4px 11px;
  font: inherit;
  color: inherit;
  outline: 0;
  background: #fff;
  border: 1px solid #d9d9d9;
  border-radius: 2px;
  transition:
    border-color 0.2s,
    box-shadow 0.2s;
}

.ar-field input:not(.ar-check):hover,
.ar-field select:hover,
.ar-field textarea:hover {
  border-color: hsl(var(--primary) / 80%);
}

.ar-field input:not(.ar-check):focus,
.ar-field select:focus,
.ar-field textarea:focus {
  border-color: hsl(var(--primary));
  box-shadow: 0 0 0 2px hsl(var(--primary) / 12%);
}

.ar-field small {
  font-size: 12px;
}

.ar-check {
  justify-self: start;
  width: 16px;
  height: 16px;
  margin-top: 8px;
  accent-color: hsl(var(--primary));
}

.ar-foot {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
  margin-top: 24px;
}

.ar-danger,
.ar-danger:hover {
  color: #fff;
  background: #ff4d4f;
  border-color: #ff4d4f;
}

.ar-danger:hover {
  background: #ff7875;
  border-color: #ff7875;
}

/* 英文标签长、手机上窄：标签放到输入框上面 */
:global(html[lang^='en']) .ar-row {
  grid-template-columns: 1fr;
  gap: 4px;
}

@media (width <= 640px) {
  .ar-row {
    grid-template-columns: 1fr;
    gap: 4px;
  }

  .ar-row > span:first-child {
    padding-top: 0;
  }
}
</style>
