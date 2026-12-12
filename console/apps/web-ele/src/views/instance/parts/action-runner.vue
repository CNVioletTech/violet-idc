<script lang="ts" setup>
import type { ActionResult, ActionSpec } from '#/api/instance';

import { reactive, ref } from 'vue';

import { ElDialog, ElMessage, ElMessageBox } from 'element-plus';

import { runAction } from '#/api/instance';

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
        cancelButtonText: '取消',
        confirmButtonText: '确定',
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
    ElMessage.warning(`请填写${miss.label || miss.key}`);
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
    else ElMessage.warning('浏览器拦下了新窗口，请允许本站弹出窗口后再试');
  }
  if (r.message) ElMessage.success(r.message);
  const txt = resultText(r.data);
  if (txt) {
    ElMessageBox.alert(
      r.secret ? `${txt}\n\n只显示这一次，请立即保存。` : txt,
      a.label,
      {
        confirmButtonText: r.secret ? '我已保存' : '知道了',
        customStyle: { whiteSpace: 'pre-wrap' } as any,
      },
    ).catch(() => {});
  }
  if (!url && !r.message && !txt) ElMessage.success('已执行');
}

defineExpose({ start });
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
            <option v-if="!f.required" value="">不选</option>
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
          取消
        </button>
        <button
          class="sc-btn"
          :class="current.danger ? 'ar-danger' : 'sc-btn--pri'"
          :disabled="running"
          type="submit"
        >
          执行
        </button>
      </div>
    </form>
  </ElDialog>
</template>

<style scoped>
.ar {
  font-size: 14px;
}

.ar-row {
  display: grid;
  grid-template-columns: 96px 1fr;
  gap: 12px;
  align-items: start;
  margin-bottom: 14px;
}

.ar-row > span:first-child {
  padding-top: 7px;
  color: hsl(var(--muted-foreground));
}

.ar-req {
  margin-left: 2px;
  color: #c62f2f;
}

.ar-field {
  display: grid;
  gap: 4px;
}

.ar-field input:not(.ar-check),
.ar-field select,
.ar-field textarea {
  min-height: 34px;
  padding: 0 10px;
  color: inherit;
  outline: 0;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.ar-field textarea {
  padding: 6px 10px;
}

.ar-field input:focus,
.ar-field select:focus,
.ar-field textarea:focus {
  border-color: hsl(var(--primary));
}

.ar-check {
  justify-self: start;
  width: 16px;
  height: 16px;
  margin-top: 9px;
}

.ar-foot {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
  margin-top: 20px;
}

.ar-danger,
.ar-danger:hover {
  color: #fff;
  background: #c62f2f;
  border-color: #c62f2f;
}
</style>
