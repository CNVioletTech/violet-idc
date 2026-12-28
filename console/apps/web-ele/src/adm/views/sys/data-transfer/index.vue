<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <div style="margin-bottom:8px"><el-button type="success" @click="openCreate()">{{ $t('新建模板') }}</el-button><el-button @click="load">{{ $t('刷新') }}</el-button></div>
      <el-table :data="list" border v-loading="loading">
        <el-table-column prop="id" label="ID" width="70" align="center" />
        <el-table-column prop="name" :label="$t('模板名称')" min-width="150" />
        <el-table-column prop="table_name" :label="$t('数据表')" min-width="140" />
        <el-table-column prop="type" :label="$t('类型')" width="100" align="center" />
        <el-table-column :label="$t('操作')" width="180" align="center"><template #default="{ row }">
          <el-link v-if="row.type !== 'import'" type="primary" :underline="false" @click="doExport(row)">{{ $t('导出') }}</el-link>
          <el-link v-else type="warning" :underline="false" @click="openImport(row)">{{ $t('导入') }}</el-link>
          <el-divider direction="vertical" />
          <el-popconfirm :title="$t('确认删除？')" @confirm="rm(row)"><template #reference><el-link type="danger" :underline="false">{{ $t('删除') }}</el-link></template></el-popconfirm>
        </template></el-table-column>
      </el-table>
    </kit-card>
    <!-- 数据导入：上传 → 预览校验 → 确认写入 -->
    <kit-modal v-model="impVisible" :title="'数据导入 — ' + (impTpl?.name || '')" width="720px">
      <el-upload
        v-if="!impRows.length && !impResult"
        drag
        :auto-upload="false"
        :show-file-list="false"
        accept=".xlsx"
        :on-change="onImpFile"
      >
        <div style="padding: 24px 0">{{ $t('将 .xlsx 文件拖到此处，或点击选择（单个不超过 8MB，最多 10000 行）') }}</div>
      </el-upload>
      <template v-else>
        <div style="margin-bottom: 12px; display: flex; align-items: center; gap: 8px">
          <span>{{ $t('归属租户 ID') }}</span>
          <el-input-number v-model="impTenantId" :min="1" :controls="false" style="width: 200px" />
          <span style="color: var(--el-text-color-secondary)">{{ $t('目标表按租户隔离时必填，导入的行将归属该租户') }}</span>
        </div>
        <el-alert
          :type="impErrCount > 0 ? 'warning' : 'success'"
          :closable="false"
          :title="t('共 {v1} 行，{v2} 行有错误{v3}', { v1: impTotal, v2: impErrCount, v3: impErrCount > 0 ? '（仅无错误的行会被导入）' : '' })"
          style="margin-bottom: 10px"
        />
        <!-- 上一次点「确认导入」的结果：有没导入的行就不关窗口，把是哪几行、为什么列出来 -->
        <el-alert
          v-if="impResult"
          :type="impResult.success_count > 0 ? 'warning' : 'error'"
          :closable="false"
          show-icon
          :title="impResult.title"
          style="margin-bottom: 10px"
        >
          <div v-if="impResult.note">{{ impResult.note }}</div>
          <div class="imp-errors">
            <div v-for="(e, i) in impResult.errors" :key="i">{{ e }}</div>
          </div>
        </el-alert>
        <el-table :data="impRows" size="small" border max-height="360">
          <el-table-column prop="row_number" :label="$t('行号')" width="70" align="center" />
          <el-table-column :label="$t('数据')" min-width="300">
            <template #default="{ row }">{{ JSON.stringify(row.data) }}</template>
          </el-table-column>
          <el-table-column :label="$t('校验')" width="200">
            <template #default="{ row }">
              <el-tag v-if="row.has_error" size="small" type="danger">{{ row.error_msg }}</el-tag>
              <el-tag v-else-if="row.import_error !== undefined" size="small" type="warning">{{ $t('没导入') }}{{ row.import_error ? '：' + row.import_error : '' }}</el-tag>
              <el-tag v-else size="small" type="success">{{ $t('通过') }}</el-tag>
            </template>
          </el-table-column>
        </el-table>
      </template>
      <template #footer>
        <el-button @click="impVisible = false">{{ $t('取消') }}</el-button>
        <el-button v-if="impRows.length || impResult" @click="resetImport">{{ $t('重新上传') }}</el-button>
        <el-button
          type="primary"
          :loading="importing"
          :disabled="!impRows.length || impRows.every((r: any) => r.has_error)"
          @click="submitImport"
        >
          {{ $t('确认导入') }}
        </el-button>
      </template>
    </kit-modal>

    <kit-modal v-model="vis" :title="$t('新建导出模板')" width="480px">
      <el-form ref="fr" :model="f" :rules="rules" label-width="90px">
        <el-form-item :label="$t('模板名称')" prop="name"><el-input v-model="f.name" /></el-form-item>
        <el-form-item :label="$t('数据表')" prop="table_name"><el-input v-model="f.table_name" :placeholder="$t('如 orders/products')" /></el-form-item>
        <el-form-item :label="$t('类型')" prop="type"><el-select v-model="f.type" style="width:160px"><el-option value="export" :label="$t('导出')" /><el-option value="import" :label="$t('导入')" /></el-select></el-form-item>
        <el-form-item :label="$t('列(JSON)')" prop="columns"><el-input v-model="f.columns" type="textarea" :rows="3" placeholder='["id","name","created_at"]' /></el-form-item>
      </el-form>
      <template #footer><el-button @click="vis=false">{{ $t('取消') }}</el-button><el-button type="primary" :loading="sv" @click="submit">{{ $t('保存') }}</el-button></template>
    </kit-modal>
  </kit-page>
</template>
<script setup lang="ts">
  import { ref, reactive, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import { download } from '@/utils/common';
  import type { FormInstance, FormRules } from 'element-plus';
  import { listDataTemplates, createDataTemplate, deleteDataTemplate, exportDataFile, importPreview, importConfirm } from '@/api/smart/admin-system';
  import { ApiError } from '#/api/request';
  import { readImportOutcome, remainingRows, submittableRows, type ImportOutcome } from './import-result';
  defineOptions({ name: 'SysDataTransfer' });

  const { t } = useI18n();
  const list = ref<any[]>([]); const loading = ref(false);
  const fr = ref<FormInstance>(); const vis = ref(false); const sv = ref(false);
  const f = reactive<any>({ name: '', table_name: '', type: 'export', columns: '' });
  const rules: FormRules = { name: [{ required: true, message: t('输入名称'), trigger: 'blur' }], table_name: [{ required: true, message: t('输入表名'), trigger: 'blur' }], type: [{ required: true, message: t('选择类型'), trigger: 'change' }], columns: [{ required: true, message: t('输入列定义'), trigger: 'blur' }] };
  const load = async () => { loading.value = true; try { const d = await listDataTemplates({ page: 1, limit: 100 }); list.value = d.list; } catch (e: any) { KitMessage.error(e.message); } finally { loading.value = false; } };
  const openCreate = () => { Object.assign(f, { name: '', table_name: '', type: 'export', columns: '' }); vis.value = true; };
  const submit = () => fr.value?.validate?.((v) => { if (!v) return; try { JSON.parse(f.columns); } catch { KitMessage.error(t('列定义需为合法 JSON')); return; } sv.value = true; createDataTemplate({ name: f.name, table_name: f.table_name, type: f.type, columns: f.columns }).then(() => { KitMessage.success(t('已保存')); vis.value = false; load(); }).catch((e: Error) => KitMessage.error(e.message)).finally(() => (sv.value = false)); });
  const rm = (row: any) => deleteDataTemplate(row.id).then(() => { KitMessage.success(t('已删除')); load(); }).catch((e: Error) => KitMessage.error(e.message));
  // 数据导入
  const impVisible = ref(false);
  const importing = ref(false);
  const impTpl = ref<any>(null);
  const impRows = ref<any[]>([]);
  const impTenantId = ref<number | undefined>(undefined);
  const impTotal = ref(0);
  const impErrCount = ref(0);
  /** 上一次「确认导入」的结果（有没导入的行时显示在弹窗里）；全部成功或还没点过是 null */
  const impResult = ref<(ImportOutcome & { title: string; note: string }) | null>(null);
  const resetImport = () => { impRows.value = []; impResult.value = null; };
  const openImport = (row: any) => { impTpl.value = row; impRows.value = []; impResult.value = null; impTotal.value = 0; impErrCount.value = 0; impTenantId.value = undefined; impVisible.value = true; };
  const onImpFile = async (file: any) => {
    try {
      const d = await importPreview(impTpl.value.id, file.raw);
      impRows.value = d.rows || [];
      impResult.value = null;
      impTotal.value = d.total || impRows.value.length;
      impErrCount.value = d.error_count || 0;
    } catch (e: any) {
      KitMessage.error(e.message || t('解析失败'));
    }
  };
  /**
   * 导入完怎么收尾。以后端回的行数为准，不拿「提交了几行」当「导入了几行」：
   * 全部成功才提示成功并关窗口；有没导入的行就留在窗口里，列出明细，并把已经成功的行从待提交里去掉。
   */
  const settleImport = (sent: any[], outcome: ImportOutcome, message?: string) => {
    if (outcome.fail_count === 0) {
      impVisible.value = false;
      // 回包里没有行数（不该发生）时不编一个数出来
      KitMessage.success(outcome.success_count > 0 ? t('已导入 {v1} 行', { v1: outcome.success_count }) : t('导入完成'));
      return;
    }
    const left = remainingRows(impRows.value, sent, outcome);
    impRows.value = left.rows;
    impTotal.value = left.rows.length;
    impErrCount.value = left.rows.filter((r: any) => r.has_error).length;
    impResult.value = {
      ...outcome,
      // 一行都没写进去时后端那句话里已经写明了原因，直接用
      title:
        outcome.success_count > 0
          ? t('导入了 {v1} 行，{v2} 行没导入', { v1: outcome.success_count, v2: outcome.fail_count })
          : message || t('没有导入任何数据'),
      note: !left.identified
        ? t('认不出是哪几行没导入，已经提交过的行不再重复提交。请照下面的明细核对后重新上传。')
        : outcome.success_count > 0
          ? t('已经导入的行不会再提交；没导入的行还留在下面，处理好原因可以再点一次「确认导入」。')
          : ''
    };
  };
  const submitImport = () => {
    const sent = submittableRows(impRows.value);
    if (!sent.length) { KitMessage.warning(t('没有可导入的行')); return; }
    importing.value = true;
    importConfirm(impTpl.value.id, sent.map((r: any) => r.data), impTenantId.value, sent.map((r: any) => r.row_number))
      .then((d: any) => settleImport(sent, readImportOutcome(d)))
      .catch((e: any) => {
        // 一行都没写进去（60009）：包里同样有行数和明细，不关窗口；别的错误照旧提示一句
        const outcome = e instanceof ApiError ? readImportOutcome(e.data) : null;
        if (outcome && outcome.fail_count > 0) settleImport(sent, outcome, e.message);
        else KitMessage.error(e.message || t('导入失败'));
      })
      .finally(() => (importing.value = false));
  };

  // 后端直接流式回 xlsx，拿到 blob 后本地触发下载
  const doExport = (row: any) =>
    exportDataFile(row.id)
      .then(({ blob, filename }) => {
        download(blob, filename, blob.type);
        KitMessage.success(t('导出完成'));
      })
      .catch((e: Error) => KitMessage.error(e.message || t('导出失败')));
  onMounted(load);
</script>

<style scoped>
  /* 没导入的明细可能有几千行：限高，自己滚 */
  .imp-errors {
    max-height: 160px;
    margin-top: 4px;
    overflow-y: auto;
    overflow-wrap: anywhere;
  }
</style>
