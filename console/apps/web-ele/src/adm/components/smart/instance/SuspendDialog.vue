<!--
  后台暂停实例的弹窗（待办 #100；后端 48330ceb / 77906c01，对接说明 delivery-frontend-api.md 4.8）。实例列表、实例详情共用。

  mode = suspend（默认）：暂停。能填两段话，去处不一样，分成两栏、各自标明客户看不看得到：
    · 内部备注 → reason：后端写进实例的管理员备注，只在后台显示。它会覆盖原来的备注，所以不填就不传、原来的备注留着。
    · 给客户看的说明 → customer_reason：客户控制台的实例列表、详情原样显示。选填，最多 200 字；
      不填客户看到「管理员已暂停这台实例，请联系客服」。
    两栏都可以不填，直接确认就是原来的「确认暂停」。

  mode = reason：已暂停的实例单独改「给客户看的说明」（PUT …/suspend-reason）。只改说明：不操作机器（上游不会开机再停机）、
    不改状态、不动管理员备注，所以这时没有「内部备注」一栏。输入框预填管理员自己写过的那段（实例 extra.suspension.text）；
    现在显示的是默认说明时不预填，把那句放在占位里；清空再保存 = 恢复默认说明。
-->
<template>
  <kit-modal
    :model-value="modelValue"
    :title="
      editing
        ? t('修改给客户看的说明 {v1}', { v1: instance?.name || '' })
        : t('暂停实例 {v1}', { v1: instance?.name || '' })
    "
    width="560px"
    @update:model-value="onToggle"
  >
    <el-alert
      v-if="editing"
      class="susp-only-text"
      type="info"
      :closable="false"
      show-icon
      :title="
        $t(
          '只改给客户看的说明，不会操作机器：实例保持暂停，上游不会开机再停机，管理员备注也不动。'
        )
      "
    />
    <!-- 代理商自己停着的：再暂停一次就换成平台停的 -->
    <el-alert
      v-else-if="byDownstream"
      class="susp-downstream"
      type="warning"
      :closable="false"
      show-icon
      :title="
        $t(
          '现在是代理商自己停的，确认后改为平台暂停，代理商不能自己恢复。下面两栏都是选填，可以直接确认。'
        )
      "
    />
    <el-alert
      v-else
      type="warning"
      :closable="false"
      show-icon
      :title="$t('暂停后会同步通知渠道停机。下面两栏都是选填，可以直接确认。')"
    />
    <el-form label-position="top" class="susp-form" @submit.prevent>
      <el-form-item v-if="!editing" class="susp-item susp-item--note">
        <template #label>
          <span class="susp-label">{{ $t('内部备注') }}</span>
          <el-tag size="small" type="info" effect="plain">{{
            $t('客户看不到')
          }}</el-tag>
        </template>
        <el-input
          v-model="form.reason"
          type="textarea"
          :rows="2"
          maxlength="200"
          :placeholder="$t('选填。写给管理员自己看的，比如为什么暂停、谁要求的')"
        />
        <div class="susp-help">
          {{
            $t(
              '只在后台显示。填了会覆盖这台实例原来的管理员备注；不填就保留原来的备注。'
            )
          }}
          <div v-if="currentRemark" class="susp-current">
            {{ t('现在的管理员备注：{v1}', { v1: currentRemark }) }}
          </div>
        </div>
      </el-form-item>
      <el-form-item class="susp-item susp-item--customer">
        <template #label>
          <span class="susp-label">{{ $t('给客户看的说明') }}</span>
          <el-tag size="small" type="warning">{{ $t('客户看得到') }}</el-tag>
        </template>
        <!-- 改说明时先写出客户现在看到的是哪句；是默认说明的标出来（这时输入框是空的） -->
        <div v-if="editing && visibleReason" class="susp-now">
          {{ t('客户现在看到的：{v1}', { v1: visibleReason }) }}
          <el-tag v-if="!currentCustom" size="small" type="info" effect="plain">{{
            $t('默认说明')
          }}</el-tag>
        </div>
        <el-input
          v-model="form.customer_reason"
          type="textarea"
          :rows="3"
          :maxlength="CUSTOMER_REASON_MAX"
          show-word-limit
          :placeholder="customerPlaceholder"
        />
        <div class="susp-help">
          {{
            t(
              '会原样显示在客户控制台的实例列表和实例详情里，对接接口也会返回，内部情况别写在这里。选填，最多 {v1} 字。',
              { v1: CUSTOMER_REASON_MAX }
            )
          }}
          <div v-if="editing">
            {{
              t(
                '清空再保存，就去掉自己写的说明，恢复默认的那句（管理员暂停的是「{v1}」，欠费、流量超额暂停的是各自的固定说明）。',
                { v1: CUSTOMER_REASON_DEFAULT }
              )
            }}
          </div>
          <div v-else>
            {{ t('不填就显示：{v1}', { v1: CUSTOMER_REASON_DEFAULT }) }}
          </div>
        </div>
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="onToggle(false)">{{ $t('取消') }}</el-button>
      <el-button
        v-if="editing"
        type="primary"
        :loading="saving"
        @click="submitReason"
        >{{ $t('保存说明') }}</el-button
      >
      <el-button v-else type="warning" :loading="saving" @click="submit">{{
        $t('确认暂停')
      }}</el-button>
    </template>
  </kit-modal>
</template>

<script setup lang="ts">
  import { computed, reactive, ref, watch } from 'vue';
  import { KitMessage, useI18n } from '#/admin/kit';
  import { showSyncResult } from '#/admin/sync-notice';
  import {
    CUSTOMER_REASON_DEFAULT,
    CUSTOMER_REASON_MAX,
    customerReasonTooLong,
    customReasonOf,
    INSTANCE_NOT_FOUND,
    INVALID_REQUEST,
    NOT_SUSPENDED,
    reasonLength,
    suspendedByDownstream
  } from '#/admin/suspend-form';
  import {
    adminSuspendInstance,
    adminUpdateSuspendReason
  } from '@/api/smart/finance';

  defineOptions({ name: 'SuspendDialog' });

  const props = defineProps<{
    modelValue: boolean;
    /** suspend（默认）= 暂停；reason = 已暂停的实例只改给客户看的说明 */
    mode?: 'suspend' | 'reason';
    /**
     * 要操作的实例。remark 是它现在的管理员备注；suspend_reason 是客户现在看到的暂停原因，
     * extra.suspension.text 是管理员自己写的那段说明（都是管理端接口返回的）
     */
    instance?: {
      id: number;
      name?: string;
      remark?: string;
      status?: number;
      suspend_reason?: string;
      extra?: unknown;
    } | null;
  }>();
  const emit = defineEmits<{
    (e: 'update:modelValue', v: boolean): void;
    /**
     * 做完了，页面该刷新了。暂停成功不带参数（上游没当场同步上的提示弹窗自己给了）；
     * 改说明成功带着客户现在看到的说明，页面可以先回填；改说明时发现实例已经不在暂停中（或不存在）也发，不带参数。
     */
    (e: 'done', result?: { suspend_reason: string }): void;
  }>();

  const { t } = useI18n();
  const saving = ref(false);
  const form = reactive({ reason: '', customer_reason: '' });
  const editing = computed(() => props.mode === 'reason');
  const byDownstream = computed(() => suspendedByDownstream(props.instance));
  const currentRemark = computed(() =>
    String(props.instance?.remark ?? '').trim()
  );
  /** 客户现在看到的暂停原因 */
  const visibleReason = computed(() =>
    String(props.instance?.suspend_reason ?? '').trim()
  );
  /** 管理员自己写过的那段说明；没写过（现在显示的是默认说明）是空串 */
  const currentCustom = computed(() => customReasonOf(props.instance));
  const customerPlaceholder = computed(() => {
    if (!editing.value) return CUSTOMER_REASON_DEFAULT;
    // 现在显示的就是默认说明：占位写那一句；写过自己的说明：提示清空就恢复默认
    return currentCustom.value
      ? t('清空再保存，就恢复默认说明')
      : visibleReason.value || CUSTOMER_REASON_DEFAULT;
  });

  // 每次打开：暂停是空的（上一台填的不带到下一台）；改说明预填管理员自己写过的那段
  watch(
    () => props.modelValue,
    (open) => {
      if (!open) return;
      form.reason = '';
      form.customer_reason = editing.value ? currentCustom.value : '';
    }
  );

  const onToggle = (v: boolean) => {
    // 提交中不让关：请求已经发出去了，关掉以后结果没地方提示
    if (!v && saving.value) return;
    emit('update:modelValue', v);
  };

  /** 输入框的 maxlength 已经拦了；输入法、粘贴绕过去的在这里再拦一次，按后端的算法数 */
  const tooLong = () => {
    if (!customerReasonTooLong(form.customer_reason)) return false;
    KitMessage.warning(
      t('「给客户看的说明」最多 {v1} 字，现在是 {v2} 字，请删短一些', {
        v1: CUSTOMER_REASON_MAX,
        v2: reasonLength(form.customer_reason)
      })
    );
    return true;
  };
  const tooLongText = (e: any) =>
    t('{v1}：「给客户看的说明」最多 {v2} 字', {
      v1: e?.message || t('请求参数错误'),
      v2: CUSTOMER_REASON_MAX
    });

  const submit = async () => {
    const id = props.instance?.id;
    if (!id || saving.value || tooLong()) return;
    saving.value = true;
    try {
      const notice = await adminSuspendInstance(
        id,
        form.reason,
        form.customer_reason
      );
      emit('update:modelValue', false);
      // 上游没当场同步上时（回包带 notice）给提示和任务链接，不当成报错
      showSyncResult(notice, t('已暂停'));
      emit('done');
    } catch (e: any) {
      // 失败了弹窗不关，填的话留着
      KitMessage.error(
        e?.code === INVALID_REQUEST
          ? tooLongText(e)
          : e?.message || t('暂停失败')
      );
    } finally {
      saving.value = false;
    }
  };

  /** 只改给客户看的说明（已暂停的实例）：不操作机器、不动管理员备注 */
  const submitReason = async () => {
    const id = props.instance?.id;
    if (!id || saving.value || tooLong()) return;
    const next = form.customer_reason.trim();
    if (next === currentCustom.value) {
      // 没改：不发请求（后端每改一次记一条操作日志）
      emit('update:modelValue', false);
      KitMessage.info(t('说明没有改动'));
      return;
    }
    saving.value = true;
    try {
      const now = await adminUpdateSuspendReason(id, next);
      emit('update:modelValue', false);
      if (!now) KitMessage.success(t('说明已修改'));
      else if (next)
        KitMessage.success(t('说明已修改，客户现在看到：{v1}', { v1: now }));
      else
        KitMessage.success(
          t('已恢复默认说明，客户现在看到：{v1}', { v1: now })
        );
      emit('done', { suspend_reason: now });
    } catch (e: any) {
      if (e?.code === NOT_SUSPENDED || e?.code === INSTANCE_NOT_FOUND) {
        // 实例已经不在暂停中（刚好被解除了），或者没了：说明没改成。关掉弹窗，让页面刷新成现在的状态
        emit('update:modelValue', false);
        KitMessage.warning(
          t('{v1}，说明没有改。页面已按现在的状态刷新。', {
            v1: e?.message || t('这台实例已经不在暂停中')
          })
        );
        emit('done');
        return;
      }
      // 别的失败弹窗不关，填的话留着
      KitMessage.error(
        e?.code === INVALID_REQUEST
          ? tooLongText(e)
          : e?.message || t('修改失败')
      );
    } finally {
      saving.value = false;
    }
  };
</script>

<style lang="scss" scoped>
  .susp-form {
    margin-top: 14px;
  }
  .susp-item :deep(.el-form-item__label) {
    display: flex;
    gap: 8px;
    align-items: center;
  }
  .susp-label {
    font-weight: 600;
  }
  .susp-help {
    width: 100%;
    margin-top: 4px;
    font-size: 12px;
    line-height: 1.6;
    color: var(--el-text-color-secondary);
  }
  .susp-current {
    color: var(--el-text-color-regular);
    white-space: pre-line;
    word-break: break-all;
  }
  .susp-now {
    width: 100%;
    margin-bottom: 6px;
    font-size: 13px;
    line-height: 1.6;
    color: var(--el-text-color-regular);
    white-space: pre-line;
    word-break: break-all;
  }
</style>
