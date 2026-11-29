<!-- 插件自定义动作按钮条：GET {prefix}/{id}/actions 里 enabled 的动作渲染成按钮。
     列表为空时不渲染任何东西。 -->
<template>
  <template v-if="actions.length">
    <el-button
      v-for="a in actions"
      :key="a.key"
      plain
      :type="a.danger ? 'danger' : 'default'"
      :loading="running === a.key"
      @click="onClick(a)"
      >{{ a.label }}</el-button
    >

    <!-- 带参数的动作：按 PluginConfigField 渲染表单 -->
    <kit-modal
      v-model="formVisible"
      :title="current?.label || ''"
      width="480px"
    >
      <el-form label-width="110px">
        <el-form-item
          v-for="f in current?.params || []"
          :key="f.key"
          :label="f.label || f.key"
          :required="!!f.required"
        >
          <el-select
            v-if="f.type === 'select'"
            v-model="form[f.key]"
            clearable
            style="width: 100%"
          >
            <el-option
              v-for="o in f.options || []"
              :key="o.value"
              :label="o.label"
              :value="o.value"
            />
          </el-select>
          <el-input
            v-else-if="f.type === 'password'"
            v-model="form[f.key]"
            type="password"
            show-password
          />
          <el-input-number
            v-else-if="f.type === 'number'"
            v-model="form[f.key]"
            style="width: 100%"
          />
          <el-switch v-else-if="f.type === 'switch'" v-model="form[f.key]" />
          <el-input
            v-else-if="f.type === 'textarea'"
            v-model="form[f.key]"
            type="textarea"
            :rows="4"
          />
          <el-input v-else v-model="form[f.key]" />
          <div v-if="f.help" class="action-help">{{ f.help }}</div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="formVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          :type="current?.danger ? 'danger' : 'primary'"
          :loading="!!running"
          @click="submitForm"
          >{{ $t('执行') }}</el-button
        >
      </template>
    </kit-modal>
  </template>
</template>

<script setup lang="ts">
  import { ref, reactive, computed, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { ElMessage, ElMessageBox } from 'element-plus';
  import type { ActionSpec, VmOpsApi } from '@/api/smart/vm-ops';
  import type { PluginConfigField } from '@/api/smart/admin-system';

  defineOptions({ name: 'InstancePluginActionsBar' });

  const props = defineProps<{
    instanceId: number;
    api: VmOpsApi;
    scope: 'admin' | 'user';
  }>();
  const emit = defineEmits<{ (e: 'changed'): void }>();

  const { t } = useI18n();

  const all = ref<ActionSpec[]>([]);
  // 后端已按前缀过滤过 scope；这里再按同一口径兜底（空=admin，both 两端都有）
  const actions = computed(() =>
    all.value.filter((a) => {
      if (!a.enabled) return false;
      const s = a.scope || 'admin';
      return s === 'both' || s === props.scope;
    })
  );

  const load = () => {
    if (!props.instanceId) return;
    props.api
      .listActions(props.instanceId)
      .then((d) => (all.value = d.list || []))
      .catch(() => (all.value = []));
  };
  onMounted(load);

  const running = ref('');
  const current = ref<ActionSpec | null>(null);
  const formVisible = ref(false);
  const form = reactive<Record<string, any>>({});

  const defaultValue = (f: PluginConfigField) => {
    if (f.type === 'switch') return f.default === 'true' || f.default === '1';
    if (f.type === 'number')
      return f.default !== undefined && f.default !== ''
        ? Number(f.default)
        : undefined;
    return f.default ?? '';
  };

  const onClick = async (a: ActionSpec) => {
    if (a.confirm) {
      try {
        await ElMessageBox.confirm(a.confirm, a.label, {
          type: a.danger ? 'warning' : 'info'
        });
      } catch {
        return;
      }
    }
    if (a.params && a.params.length) {
      current.value = a;
      Object.keys(form).forEach((k) => delete form[k]);
      a.params.forEach((f) => (form[f.key] = defaultValue(f)));
      formVisible.value = true;
      return;
    }
    run(a);
  };

  const submitForm = () => {
    const a = current.value;
    if (!a) return;
    for (const f of a.params || []) {
      const v = form[f.key];
      if (f.required && (v === undefined || v === null || v === '')) {
        ElMessage.warning(t('请填写 {name}', { name: f.label || f.key }));
        return;
      }
    }
    run(a, { ...form });
  };

  const run = (a: ActionSpec, params?: Record<string, any>) => {
    running.value = a.key;
    props.api
      .runAction(props.instanceId, a.key, params)
      .then((r) => {
        formVisible.value = false;
        if (r.open_url) window.open(r.open_url, '_blank');
        if (r.message) ElMessage.success(r.message);
        if (r.data && Object.keys(r.data).length) {
          const text = Object.entries(r.data)
            .map(
              ([k, v]) =>
                `${k}: ${typeof v === 'object' ? JSON.stringify(v) : String(v)}`
            )
            .join('\n');
          if (r.secret) {
            // 只展示一次的敏感结果，用不会自动消失的弹窗兜住
            ElMessageBox.alert(text, a.label, {
              confirmButtonText: t('我已保存'),
              customStyle: { whiteSpace: 'pre-wrap' } as any,
              dangerouslyUseHTMLString: false
            }).catch(() => {});
          } else {
            ElMessage({ message: text, type: 'info', duration: 6000 });
          }
        }
        if (!r.open_url && !r.message && !(r.data && Object.keys(r.data).length)) {
          ElMessage.success(t('已执行'));
        }
        emit('changed');
        // 动作可能改变了实例状态（enabled 会变），刷新一次列表
        load();
      })
      .catch((e: any) => ElMessage.error(e?.message || t('操作失败')))
      .finally(() => (running.value = ''));
  };

  defineExpose({ reload: load });
</script>

<style lang="scss" scoped>
  .action-help {
    width: 100%;
    font-size: 12px;
    line-height: 1.5;
    color: var(--el-text-color-secondary);
  }
</style>
