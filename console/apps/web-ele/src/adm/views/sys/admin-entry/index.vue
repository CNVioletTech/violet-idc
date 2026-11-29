<!-- 管理后台入口 -->
<template>
  <kit-page>
    <kit-card :header="$t('管理后台入口')">
      <el-alert
        type="warning"
        :closable="false"
        show-icon
        style="margin-bottom: 18px"
      >
        <template #title>{{ $t('这是管理后台唯一的登录入口') }}</template>
        <div style="line-height: 1.8">
          {{
            $t(
              '公开的 /console/login 只能登录普通用户。管理员必须从下面这个地址登录；地址里的入口码安装时随机生成，改了之后旧地址立刻失效，请先把新地址记下来再改。'
            )
          }}
        </div>
      </el-alert>

      <el-descriptions :column="1" border v-loading="loading">
        <el-descriptions-item :label="$t('当前入口码')">
          <span class="mono" style="font-size: 16px">{{
            info?.code || '-'
          }}</span>
        </el-descriptions-item>
        <el-descriptions-item :label="$t('后台登录地址')">
          <span class="mono">{{ fullUrl }}</span>
          <el-link
            type="primary"
            :underline="false"
            style="margin-left: 10px"
            @click="copy(fullUrl)"
          >
            {{ $t('复制') }}
          </el-link>
        </el-descriptions-item>
      </el-descriptions>

      <div style="margin-top: 22px">
        <el-form inline @submit.prevent>
          <el-form-item :label="$t('新入口码')">
            <el-input
              v-model="draft"
              :placeholder="$t('留空则随机生成')"
              class="mono"
              style="width: 260px"
            />
          </el-form-item>
          <el-form-item>
            <el-button type="primary" :loading="saving" @click="confirmChange">
              {{ draft.trim() ? $t('修改入口码') : $t('随机生成新入口码') }}
            </el-button>
          </el-form-item>
        </el-form>
        <kit-text type="placeholder" size="xs">
          {{ $t('4-32 位小写字母或数字。建议 6 位以上，不要用容易猜到的词。') }}
        </kit-text>
      </div>
    </kit-card>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, computed, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import { ElMessageBox } from 'element-plus';
  import {
    getEntryCode,
    setEntryCode,
    type EntryCode
  } from '@/api/smart/admin-entry';
  import { ADMIN_ENTRY_PREFIX } from '@/config/setting';

  defineOptions({ name: 'SysAdminEntry' });

  const { t } = useI18n();
  const info = ref<EntryCode | null>(null);
  const loading = ref(true);
  const saving = ref(false);
  const draft = ref('');

  // 完整地址：当前站点 origin + /console/e/<code>。控制台部署在 /console/ 子路径下，
  // 直接拼 location.origin 即可；不用后端回的 path 里猜域名。
  // /e/ 前缀来自 ADMIN_ENTRY_PREFIX，和路由定义保持同一处来源
  const entryUrl = (code: string) =>
    `${location.origin}${import.meta.env.BASE_URL.replace(/\/$/, '')}${ADMIN_ENTRY_PREFIX}${code}`;
  const fullUrl = computed(() =>
    info.value?.code ? entryUrl(info.value.code) : '-'
  );

  const load = () =>
    getEntryCode()
      .then((d) => (info.value = d))
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (loading.value = false));

  const copy = async (v: string) => {
    try {
      await navigator.clipboard.writeText(v);
      KitMessage.success(t('已复制'));
    } catch {
      KitMessage.info(v);
    }
  };

  const confirmChange = () => {
    ElMessageBox.confirm(
      t('修改后旧地址立刻失效，当前已登录的会话不受影响。确认继续？'),
      t('修改入口码'),
      { type: 'warning' }
    )
      .then(() => {
        saving.value = true;
        return setEntryCode(draft.value.trim());
      })
      .then((d) => {
        info.value = d;
        draft.value = '';
        // 新地址必须让人看见并记下来 —— 关掉这个弹窗就没有第二次提醒了
        ElMessageBox.alert(entryUrl(d.code), t('新的后台登录地址'), {
          confirmButtonText: t('我已记下'),
          type: 'success'
        });
      })
      .catch((e: any) => {
        if (e?.message) KitMessage.error(e.message);
      })
      .finally(() => (saving.value = false));
  };

  onMounted(load);
</script>

<style scoped>
  .mono {
    font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  }
</style>
