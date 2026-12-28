<!-- 发送设置：事件 × 渠道 → 用哪个模板、发不发 -->
<template>
  <kit-page>
    <kit-card>
      <kit-text type="secondary" size="sm">
        {{
          $t(
            '配置各业务事件发送的邮件/短信模板，可开启或关闭某个事件的发送。未单独设置的事件默认使用「系统默认」模板并开启发送；客户还可在自己的通知偏好里进一步关闭。'
          )
        }}
      </kit-text>
      <el-tabs v-model="channel" class="ns-tabs" @tab-change="load">
        <el-tab-pane :label="$t('邮件')" name="email" />
        <el-tab-pane :label="$t('短信')" name="sms" />
      </el-tabs>

      <div class="ns-channel-row">
        <span class="ns-channel-label">{{
          channel === 'email' ? $t('邮件渠道') : $t('短信渠道')
        }}</span>
        <el-tag
          v-if="channelState === 'on'"
          type="success"
          effect="plain"
          size="small"
          >{{ $t('已启用') }}</el-tag
        >
        <el-tag
          v-else-if="channelState === 'off'"
          type="danger"
          effect="plain"
          size="small"
        >
          {{ $t('未启用') }}
        </el-tag>
        <el-button
          text
          type="primary"
          size="small"
          @click="$router.push('/platform/plugins')"
        >
          {{ $t('插件管理') }}
        </el-button>
      </div>

      <!-- 切渠道或首次取数失败时必须清空表格并拦保存，免得把上一个渠道的行按新渠道存进去（2.13 / weba3-08） -->
      <LoadGateNotice
        :failed="gate.failed.value"
        :reason="gate.error.value"
        @retry="load"
      />

      <div v-loading="gate.loading.value">
        <div v-for="c in visibleCategories" :key="c.key" class="ns-group">
          <div class="ns-group-title">{{ c.label }}</div>
          <div class="ns-grid">
            <div v-for="row in rowsOf(c.key)" :key="row.event" class="ns-item">
              <span class="ns-item-label" :title="row.event">{{
                eventLabel(row.event)
              }}</span>
              <el-select
                v-model="row.template_id"
                size="default"
                class="ns-select"
                :placeholder="$t('系统默认')"
              >
                <el-option :value="0" :label="$t('系统默认')" />
                <el-option
                  v-for="t in templateOptions(row.event)"
                  :key="t.id"
                  :value="t.id"
                  :label="t.name + (t.enabled ? '' : tr('（已停用）'))"
                />
              </el-select>
              <el-switch v-model="row.enabled" />
            </div>
          </div>
        </div>
      </div>

      <div class="ns-footer">
        <el-button
          type="primary"
          :loading="saving"
          :disabled="!gate.canSave.value"
          @click="save"
          >{{ $t('提交') }}</el-button
        >
        <el-button @click="load">{{ $t('重置') }}</el-button>
        <el-button
          type="success"
          plain
          :disabled="!gate.canSave.value"
          @click="testVisible = true"
          >{{ $t('测试发送') }}</el-button
        >
      </div>
    </kit-card>

    <kit-modal v-model="testVisible" :title="$t('测试发送')" width="460px">
      <kit-text
        type="secondary"
        size="sm"
        style="display: block; margin-bottom: 12px"
      >
        {{
          $t(
            '按当前（已保存的）设置解析事件对应的模板，用示例数据发送到你自己的邮箱/手机号。'
          )
        }}
      </kit-text>
      <el-select
        v-model="testEvent"
        filterable
        style="width: 100%"
        :placeholder="$t('选择事件')"
      >
        <el-option-group
          v-for="c in visibleCategories"
          :key="c.key"
          :label="c.label"
        >
          <el-option
            v-for="r in rowsOf(c.key)"
            :key="r.event"
            :value="r.event"
            :label="eventLabel(r.event)"
          />
        </el-option-group>
      </el-select>
      <template #footer>
        <el-button @click="testVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          type="primary"
          :loading="testing"
          :disabled="!testEvent"
          @click="sendTest"
        >
          {{ $t('发送') }}
        </el-button>
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, computed, onMounted, onActivated } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import LoadGateNotice from '#/admin/load-gate-notice.vue';
  import { createLoadGate } from '#/utils/load-gate';
  import {
    listNotifySettings,
    saveNotifySettings,
    listNotifyTpls,
    testNotifyTpl,
    listPlugins,
    type NotifyEventSetting,
    type NotifyTemplate
  } from '@/api/smart/admin-system';
  import { ensureNotifyCatalog, useNotifyCatalog } from '../notify-common';

  defineOptions({ name: 'OpsNotifySettings' });

  const { t: tr } = useI18n();
  const { categories, events, eventLabel } = useNotifyCatalog();
  const channel = ref<'email' | 'sms'>('email');
  const rows = ref<NotifyEventSetting[]>([]);
  const templates = ref<NotifyTemplate[]>([]);
  const saving = ref(false);
  const channelState = ref<'unknown' | 'on' | 'off'>('unknown');
  const testVisible = ref(false);
  const testEvent = ref('');
  const testing = ref(false);

  interface LoadedChannel {
    channel: 'email' | 'sms';
    rows: NotifyEventSetting[];
    templates: NotifyTemplate[];
    channelState: 'unknown' | 'on' | 'off';
  }
  const gate = createLoadGate<LoadedChannel>({
    onBlocked: (why) => KitMessage.error(why || tr('数据没取到，不能保存'))
  });

  const visibleCategories = computed(() =>
    categories.value.filter((c) => rowsOf(c.key).length > 0)
  );
  const rowsOf = (cat: string) =>
    rows.value.filter(
      (r) => events.value.find((e) => e.key === r.event)?.category === cat
    );

  /** 下拉里：绑定了本事件的模板排前面，其余同渠道模板跟在后面 */
  const templateOptions = (event: string) => {
    const mine = templates.value.filter(
      (t) => t.event === event && !t.is_system
    );
    const others = templates.value.filter(
      (t) => t.event !== event && !t.is_system
    );
    return [...mine, ...others];
  };

  const load = async () => {
    // 切换渠道或重新加载前先清掉上一个渠道的行，取数失败时不会残留旧渠道数据
    const target = channel.value;
    rows.value = [];
    templates.value = [];
    channelState.value = 'unknown';
    const r = await gate.load(async () => {
      await ensureNotifyCatalog();
      const [s, t, ps] = await Promise.all([
        listNotifySettings(target),
        listNotifyTpls({ channel: target }),
        listPlugins('notification').catch(() => [] as any[])
      ]);
      const p = (ps as any[]).find((x) => x.name === target);
      return {
        channel: target,
        rows: (s.list || []).map((x) => ({ ...x })),
        templates: t.list || [],
        channelState: ps.length ? (p?.enabled ? 'on' : 'off') : 'unknown'
      };
    });
    if (r.status === 'stale') return;
    if (r.status === 'failed') {
      KitMessage.error(r.message);
      return;
    }
    rows.value = r.data.rows;
    templates.value = r.data.templates;
    channelState.value = r.data.channelState;
  };

  const save = async () => {
    if (!gate.assertReady()) return;
    const loaded = gate.data.value;
    if (!loaded || loaded.channel !== channel.value) {
      KitMessage.error(tr('数据没取到，不能保存'));
      return;
    }
    saving.value = true;
    try {
      await saveNotifySettings(
        rows.value.map((r) => ({
          event: r.event,
          channel: loaded.channel,
          template_id: r.template_id || 0,
          enabled: r.enabled
        }))
      );
      KitMessage.success(tr('保存成功'));
      load();
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      saving.value = false;
    }
  };

  /** 解析当前事件实际会用的模板：指定模板 → 系统默认模板 */
  const resolveTemplateId = (event: string) => {
    const r = rows.value.find((x) => x.event === event);
    if (r?.template_id) return r.template_id;
    return (
      templates.value.find((t) => t.is_system && t.event === event)?.id || 0
    );
  };
  const sendTest = async () => {
    const id = resolveTemplateId(testEvent.value);
    if (!id) {
      KitMessage.warning(tr('该事件没有可用模板：会直接使用系统内置文案发送'));
      return;
    }
    testing.value = true;
    try {
      const r: any = await testNotifyTpl(id);
      const to = channel.value === 'email' ? r?.to?.email : r?.to?.phone;
      let msg = tr('测试已发送至 {v1}', { v1: to || '' });
      // 短信模板没填渠道模板ID 时插件回落到「默认模板码」，要让管理员知道测的是哪个
      if (r?.default_template_code) {
        msg +=
          '；' +
          tr('本次使用的是插件默认模板码 {v1}', {
            v1: r.default_template_code
          });
      }
      KitMessage.success({ message: msg, duration: 6000 });
      testVisible.value = false;
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      testing.value = false;
    }
  };

  onMounted(load);
  let activatedOnce = false;
  onActivated(() => {
    if (activatedOnce) load();
    activatedOnce = true;
  });
</script>

<style scoped>
  .ns-tabs {
    margin-top: 8px;
  }
  .ns-channel-row {
    display: flex;
    align-items: center;
    gap: 8px;
    margin: 4px 0 12px;
  }
  .ns-channel-label {
    font-weight: 500;
  }
  .ns-group {
    border: 1px solid var(--el-border-color-lighter);
    border-radius: 6px;
    margin-bottom: 14px;
    overflow: hidden;
  }
  .ns-group-title {
    background: var(--el-fill-color-light);
    padding: 8px 14px;
    font-weight: 600;
    font-size: 13px;
  }
  .ns-grid {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 10px 24px;
    padding: 12px 14px;
  }
  .ns-item {
    display: flex;
    align-items: center;
    gap: 10px;
    min-width: 0;
  }
  .ns-item-label {
    flex: 0 0 120px;
    text-align: right;
    font-size: 13px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .ns-select {
    flex: 1;
    min-width: 0;
  }
  .ns-footer {
    display: flex;
    gap: 8px;
    margin-top: 8px;
  }
  @media (max-width: 1400px) {
    .ns-grid {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
  @media (max-width: 900px) {
    .ns-grid {
      grid-template-columns: 1fr;
    }
  }
</style>
