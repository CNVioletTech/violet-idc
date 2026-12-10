<script lang="ts" setup>
import type {
  SetRealNameStatusResult,
  SettableRealNameStatus,
} from '#/api/admin-realname';

import { computed, ref, watch } from 'vue';

import {
  ElButton,
  ElDialog,
  ElForm,
  ElFormItem,
  ElInput,
  ElRadio,
  ElRadioGroup,
  ElTag,
} from 'element-plus';

import { KitMessage, t } from '#/admin/kit';
import {
  checkSetStatus,
  defaultTarget,
  realNameStatusTag,
  realNameStatusText,
  REASON_MAX,
  SETTABLE_STATUS,
  targetAllowed,
  targetHint,
} from '#/admin/realname-status';
import { REALNAME_STATUS_CODE, setRealNameStatus } from '#/api/admin-realname';
import { editionHas } from '#/console/edition';

/**
 * 「设置实名状态」弹窗（2.6.0.0 需求表 #12 第 1 条，两个版本都有）。
 * 租户详情的按钮、商业版「实名认证 › 全部记录」每行的「设置状态」都开它。
 * 只能设成已实名 / 未实名，必须填原因；后端把谁、什么时候、从什么改成什么、原因记进变更记录和操作日志。
 * 设置成功后后端会通知客户新的状态（待定单 #10：站内信一定发，邮件 / 短信按通知模板和发送设置），
 * 通知里不带原因——原因是写给后台看的，弹窗里把这两点都写明。
 */
defineOptions({ name: 'RealnameStatusDialog' });

const props = defineProps<{
  modelValue: boolean;
  /** 要设的是哪个租户：编号、名称、现在的实名状态 */
  tenant?: null | { id: number; name?: string; real_name_status?: number };
}>();

const emit = defineEmits<{
  /** 设好了（或者发现别人刚改过）：页面据此重新取这个租户的状态和变更记录 */
  done: [result: null | SetRealNameStatusResult];
  'update:modelValue': [open: boolean];
}>();

const target = ref<SettableRealNameStatus>(1);
const reason = ref('');
const error = ref('');
const saving = ref(false);

const current = computed(() => Number(props.tenant?.real_name_status ?? 0));
/** 这一版下单按不按实名拦（社区版没有实名认证功能，状态只作记录） */
const gated = computed(() => editionHas('realname'));
const hint = computed(() =>
  targetHint(current.value, target.value, gated.value),
);

// 每次打开：默认选和当前相反的那个，原因清空
watch(
  () => props.modelValue,
  (open) => {
    if (!open) return;
    target.value = defaultTarget(current.value);
    reason.value = '';
    error.value = '';
  },
  { immediate: true },
);

const close = () => emit('update:modelValue', false);

async function submit() {
  const tenant = props.tenant;
  if (!tenant?.id || saving.value) return;
  const why = checkSetStatus(current.value, target.value, reason.value);
  if (why) {
    error.value = t(why);
    return;
  }
  error.value = '';
  saving.value = true;
  try {
    const result = await setRealNameStatus(tenant.id, {
      reason: reason.value.trim(),
      status: target.value,
    });
    KitMessage.success(
      target.value === 1 ? t('已设为已实名') : t('已设为未实名'),
    );
    emit('done', result);
    close();
  } catch (error_: any) {
    if (Number(error_?.code) === REALNAME_STATUS_CODE.unchanged) {
      // 别人刚改过，已经是要设的状态了：关掉弹窗，让页面重新取一次
      KitMessage.warning(error_.message || t('实名状态没有变化'));
      emit('done', null);
      close();
      return;
    }
    error.value = error_?.message || t('设置失败');
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <ElDialog
    append-to-body
    class="rs-dialog"
    :close-on-click-modal="false"
    :model-value="modelValue"
    :title="t('设置实名状态')"
    width="min(480px, 96vw)"
    @update:model-value="(v: boolean) => emit('update:modelValue', v)"
  >
    <p class="rs-who">
      {{ t('客户') }}
      <b>{{ tenant?.name || `#${tenant?.id ?? ''}` }}</b>
      <span v-if="tenant?.name" class="rs-id">#{{ tenant?.id }}</span>
      <span class="rs-now">{{ t('当前状态') }}</span>
      <ElTag
        disable-transitions
        effect="plain"
        size="small"
        :type="realNameStatusTag(current)"
      >
        {{ t(realNameStatusText(current)) }}
      </ElTag>
    </p>
    <ElForm label-position="top" @submit.prevent>
      <ElFormItem :label="t('设为')" required>
        <ElRadioGroup v-model="target">
          <ElRadio
            v-for="o in SETTABLE_STATUS"
            :key="o.value"
            :disabled="!targetAllowed(current, o.value)"
            :value="o.value"
          >
            {{ t(o.text) }}
          </ElRadio>
        </ElRadioGroup>
        <p class="rs-hint">{{ t(hint) }}</p>
      </ElFormItem>
      <ElFormItem :error="error" :label="t('原因')" required>
        <ElInput
          v-model="reason"
          :maxlength="REASON_MAX"
          :placeholder="t('必填，如：线下核对过营业执照原件')"
          :rows="3"
          show-word-limit
          type="textarea"
        />
        <p class="rs-hint rs-reason-hint">
          {{
            t(
              '原因只在后台看得到（操作日志、实名状态变更记录），不会发给客户。',
            )
          }}
        </p>
      </ElFormItem>
    </ElForm>
    <p class="rs-note">
      {{
        t(
          '设置后会通知客户新的实名状态（站内信一定发，邮件、短信按通知模板和发送设置），通知里不带原因。',
        )
      }}
      {{
        t(
          '这次设置会记入操作日志和实名状态变更记录（谁、什么时候、从什么改成什么、原因）。',
        )
      }}
      <template v-if="gated && current === 2">
        {{ t('客户如果正在走在线核验，渠道之后回来的结果仍会覆盖这次设置。') }}
      </template>
    </p>
    <template #footer>
      <ElButton @click="close">{{ t('取消') }}</ElButton>
      <ElButton :loading="saving" type="primary" @click="submit">
        {{ t('确定') }}
      </ElButton>
    </template>
  </ElDialog>
</template>

<style scoped>
.rs-who {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
  margin: 0 0 14px;
  color: var(--el-text-color-regular);
}

.rs-who b {
  color: var(--el-text-color-primary);
}

.rs-id {
  color: var(--el-text-color-placeholder);
}

.rs-now {
  margin-left: 10px;
}

.rs-hint {
  width: 100%;
  margin: 2px 0 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--el-text-color-secondary);
}

.rs-note {
  margin: 0;
  font-size: 12px;
  line-height: 1.7;
  color: var(--el-text-color-secondary);
}
</style>
