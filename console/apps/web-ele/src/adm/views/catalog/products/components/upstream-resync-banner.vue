<!-- 渠道插件升级后要重新同步的商品：商品列表顶上一条提示 + 一键同步。
     老财务插件 1.0.3 起，数量型配置项（IP 数量、数据盘…）按数量下单、计价；升级前同步的商品
     还是旧规格（取值是子项 id），不同步的话下单会把子项 id 当数量发给上游、价格也对不上。
     一键同步 = 对每个跟随上游的商品走一遍正常的「同步上游」；自定价商品要运营打开商品点「同步上游规格」。
     同步后规格快照里还存着旧取值的实例 / 待支付订单只列出来人工处理，不自动改写。 -->
<template>
  <!-- 弹窗放在条件外：一键同步把待同步清空后提示条消失，同步结果弹窗还要留着给人看 -->
  <div>
    <el-alert
      v-if="pendingCount || legacyCount"
      class="resync-banner"
      type="warning"
      :closable="false"
      show-icon
    >
      <template #title>
        <span class="resync-banner__text">{{
          pendingCount
            ? t('有 {n} 个老财务商品需要重新同步', { n: pendingCount })
            : t(
                '有 {n} 台实例 / 待支付订单的规格还是升级前的旧取值，需要人工处理',
                { n: legacyCount }
              )
        }}</span>
        <el-button
          v-if="report.products.length"
          type="primary"
          size="small"
          :loading="running"
          @click="runAll"
          >{{ $t('一键同步') }}</el-button
        >
        <el-button link type="primary" size="small" @click="visible = true">{{
          $t('查看详情')
        }}</el-button>
      </template>
    </el-alert>

    <kit-modal
      v-model="visible"
      :title="$t('升级后需要处理的老财务商品')"
      width="860px"
    >
      <el-alert
        type="info"
        :closable="false"
        style="margin-bottom: 12px"
        :title="
          $t(
            '老财务插件升级后，IP 数量、数据盘这类数量型配置项改为按数量下单和计价，整机价也补上了默认数量的价。升级前同步的商品要再同步一次上游才会按新口径下单、计价。'
          )
        "
      />

      <template v-if="results.length">
        <div class="resync-sub">{{ $t('同步结果') }}</div>
        <el-table
          :data="results"
          size="small"
          border
          style="margin-bottom: 14px"
        >
          <el-table-column :label="$t('商品')" min-width="200">
            <template #default="{ row }"
              >{{ row.name }}（#{{ row.id }}）</template
            >
          </el-table-column>
          <el-table-column :label="$t('结果')" min-width="320">
            <template #default="{ row }">
              <kit-text v-if="row.ok" type="success">
                {{ $t('已同步') }}，{{
                  t('{n} 处价格变化', { n: row.changes })
                }}
              </kit-text>
              <kit-text v-else type="danger">{{ row.error }}</kit-text>
              <div
                v-for="(w, i) in row.warnings || []"
                :key="i"
                class="resync-warn"
                >{{ w }}</div
              >
            </template>
          </el-table-column>
        </el-table>
      </template>

      <template v-if="report.products.length">
        <div class="resync-sub">
          {{ $t('跟随上游的商品（可一键同步）') }}
          <el-button
            type="primary"
            size="small"
            :loading="running"
            style="margin-left: 8px"
            @click="runAll"
            >{{ $t('一键同步') }}</el-button
          >
        </div>
        <el-table
          :data="report.products"
          size="small"
          border
          style="margin-bottom: 14px"
        >
          <el-table-column :label="$t('商品')" min-width="220">
            <template #default="{ row }"
              >{{ row.name }}（#{{ row.id }}）</template
            >
          </el-table-column>
          <el-table-column :label="$t('上次同步时的插件版本')" width="170">
            <template #default="{ row }">{{
              row.synced_version || $t('升级前')
            }}</template>
          </el-table-column>
          <el-table-column :label="$t('上次同步')" width="180">
            <template #default="{ row }">{{ row.synced_at || '--' }}</template>
          </el-table-column>
        </el-table>
      </template>

      <template v-if="report.custom_products.length">
        <div class="resync-sub">{{
          $t('自定价的商品（请逐个打开商品，点「同步上游规格」）')
        }}</div>
        <el-table
          :data="report.custom_products"
          size="small"
          border
          style="margin-bottom: 14px"
        >
          <el-table-column :label="$t('商品')" min-width="220">
            <template #default="{ row }"
              >{{ row.name }}（#{{ row.id }}）</template
            >
          </el-table-column>
          <el-table-column :label="$t('上次同步时的插件版本')" width="170">
            <template #default="{ row }">{{
              row.synced_version || $t('升级前')
            }}</template>
          </el-table-column>
        </el-table>
      </template>

      <template v-if="legacyCount">
        <div class="resync-sub">{{
          $t('规格还是旧取值的实例 / 待支付订单（需人工处理，系统不会自动改）')
        }}</div>
        <kit-text type="placeholder" size="xs" class="resync-hint">
          {{
            $t(
              '这些实例按旧取值成交：续费按原价不受影响，但升降配会按旧取值算价、发给上游。请核对上游主机的实际配置后，在实例详情里改正规格，或联系客户；待支付订单可取消后让客户重新下单。'
            )
          }}
        </kit-text>
        <el-table
          v-if="report.instances.length"
          :data="report.instances"
          size="small"
          border
          style="margin-bottom: 10px"
        >
          <el-table-column :label="$t('实例')" min-width="180">
            <template #default="{ row }"
              >{{ row.name }}（#{{ row.id }}）</template
            >
          </el-table-column>
          <el-table-column :label="$t('租户 ID')" prop="tenant_id" width="90" />
          <el-table-column
            :label="$t('商品')"
            prop="product_name"
            min-width="160"
          />
          <el-table-column :label="$t('问题')" min-width="240">
            <template #default="{ row }">{{ issueText(row.issues) }}</template>
          </el-table-column>
        </el-table>
        <el-table
          v-if="report.orders.length"
          :data="report.orders"
          size="small"
          border
        >
          <el-table-column
            :label="$t('待支付订单')"
            prop="order_no"
            min-width="180"
          />
          <el-table-column :label="$t('租户 ID')" prop="tenant_id" width="90" />
          <el-table-column
            :label="$t('商品')"
            prop="product_name"
            min-width="160"
          />
          <el-table-column :label="$t('问题')" min-width="240">
            <template #default="{ row }">{{ issueText(row.issues) }}</template>
          </el-table-column>
        </el-table>
      </template>

      <template #footer>
        <el-button @click="visible = false">{{ $t('关闭') }}</el-button>
      </template>
    </kit-modal>
  </div>
</template>

<script setup lang="ts">
  import { ref, computed, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import { ElMessageBox } from 'element-plus';
  import {
    adminPendingUpstreamResync,
    adminRunUpstreamResync,
    type PendingUpstreamResync,
    type UpstreamResyncIssue,
    type UpstreamResyncResult
  } from '@/api/smart/admin-catalog';

  defineOptions({ name: 'UpstreamResyncBanner' });

  const emit = defineEmits<{ (e: 'synced'): void }>();
  const { t } = useI18n();

  const empty = (): PendingUpstreamResync => ({
    products: [],
    custom_products: [],
    instances: [],
    orders: []
  });
  const report = ref<PendingUpstreamResync>(empty());
  const results = ref<UpstreamResyncResult[]>([]);
  const visible = ref(false);
  const running = ref(false);

  const pendingCount = computed(
    () => report.value.products.length + report.value.custom_products.length
  );
  const legacyCount = computed(
    () => report.value.instances.length + report.value.orders.length
  );

  /** 没权限或接口失败就不显示提示，不打扰商品列表本身 */
  const load = () =>
    adminPendingUpstreamResync()
      .then((d) => (report.value = { ...empty(), ...(d || {}) }))
      .catch(() => void 0);

  const issueText = (issues: UpstreamResyncIssue[]) =>
    (issues || [])
      .map((i) =>
        t('{name} 是 {v}，应为 {e}', {
          name: i.spec_name,
          v: i.value,
          e: i.expect
        })
      )
      .join('；');

  const runAll = async () => {
    const ids = report.value.products.map((p) => p.id);
    if (!ids.length) return;
    try {
      await ElMessageBox.confirm(
        t(
          '将对 {n} 个跟随上游的商品逐个执行「同步上游」：规格与价格按上游重建，售价按各自的加价规则重算。确认同步？',
          { n: ids.length }
        ),
        t('一键同步'),
        {
          type: 'warning',
          confirmButtonText: t('确认同步'),
          cancelButtonText: t('取消')
        }
      );
    } catch {
      return;
    }
    running.value = true;
    try {
      results.value = await adminRunUpstreamResync(ids);
      const ok = results.value.filter((r) => r.ok).length;
      const fail = results.value.length - ok;
      (fail ? KitMessage.warning : KitMessage.success)(
        t('同步完成：{ok} 个成功，{fail} 个失败', { ok, fail })
      );
      visible.value = true;
      await load();
      emit('synced');
    } catch (e: any) {
      KitMessage.error(e?.message || t('同步失败'));
    } finally {
      running.value = false;
    }
  };

  onMounted(load);
  defineExpose({ reload: load });
</script>

<style lang="scss" scoped>
  .resync-banner {
    margin-bottom: 8px;
  }
  .resync-banner__text {
    margin-right: 10px;
  }
  .resync-sub {
    font-weight: 600;
    margin: 4px 0 8px;
    display: flex;
    align-items: center;
  }
  .resync-hint {
    display: block;
    margin-bottom: 8px;
  }
  .resync-warn {
    font-size: 12px;
    color: var(--el-text-color-secondary);
  }
</style>
