<!-- 服务状态管理（管理端）：组件维护 + 故障/维护公告 -->
<template>
  <kit-page :flex-table="true">
    <kit-card :flex-table="true" :body-style="{ paddingTop: '8px' }">
      <el-tabs v-model="tab">
        <el-tab-pane :label="$t('服务组件')" name="components" />
        <el-tab-pane :label="$t('故障与维护')" name="incidents" />
      </el-tabs>

      <!-- 组件 -->
      <template v-if="tab === 'components'">
        <smart-stat-grid
          :items="compStats"
          :loading="loading"
          min-width="160px"
        />
        <el-space wrap style="margin-bottom: 10px">
          <el-button type="success" @click="openComp()">{{ $t('新建组件') }}</el-button>
          <kit-text type="placeholder" size="sm">{{ $t('公开状态页地址') }}</kit-text>
          <el-link
            type="primary"
            :underline="false"
            :href="publicUrl"
            target="_blank"
            >{{ publicUrl }}</el-link
          >
        </el-space>
        <el-table :data="components" border v-loading="loading">
          <el-table-column
            prop="name"
            :label="$t('组件')"
            min-width="150"
            show-overflow-tooltip
          />
          <el-table-column
            prop="description"
            :label="$t('描述')"
            min-width="200"
            show-overflow-tooltip
            :formatter="(r: any) => r.description || '-'"
          />
          <el-table-column :label="$t('状态')" width="120" align="center">
            <template #default="{ row }">
              <el-tag
                size="small"
                :type="(COMP_STATUS[row.status]?.type as any) || 'info'"
              >
                {{ COMP_STATUS[row.status]?.text }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column :label="$t('公开展示')" width="90" align="center">
            <template #default="{ row }">
              <el-tag size="small" :type="row.visible ? 'success' : 'info'">{{
                row.visible ? t('是') : t('否')
              }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column :label="$t('操作')" width="110" align="center">
            <template #default="{ row }">
              <el-link type="primary" :underline="false" @click="openComp(row)"
                >{{ $t('编辑') }}</el-link
              >
              <el-divider direction="vertical" />
              <el-popconfirm
                :width="240"
                :title="t('删除组件「{v1}」？删除后公开状态页不再展示', { v1: row.name })"
                @confirm="delComp(row)"
              >
                <template #reference
                  ><el-link type="danger" :underline="false"
                    >{{ $t('删除') }}</el-link
                  ></template
                >
              </el-popconfirm>
            </template>
          </el-table-column>
          <template #empty>
            <el-empty
              :image-size="60"
              :description="$t('还没有服务组件，新建后会展示在公开状态页')"
            />
          </template>
        </el-table>
      </template>

      <!-- 公告 -->
      <template v-else>
        <smart-stat-grid
          :items="incidentStats"
          :loading="loading"
          min-width="160px"
        />
        <el-space wrap style="margin-bottom: 10px">
          <el-button type="danger" @click="openIncident"
            >{{ $t('发布故障/维护') }}</el-button
          >
          <kit-text type="placeholder" size="sm"
            >{{ $t('发布后立即对所有客户公开') }}</kit-text
          >
        </el-space>
        <el-table :data="incidents" border v-loading="loading">
          <el-table-column
            prop="title"
            :label="$t('标题')"
            min-width="200"
            show-overflow-tooltip
          />
          <el-table-column :label="$t('类型')" width="100" align="center">
            <template #default="{ row }">
              <el-tag
                size="small"
                :type="row.incident_type === 2 ? 'info' : 'danger'"
              >
                {{ row.incident_type === 2 ? t('计划维护') : t('故障') }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column :label="$t('状态')" width="100" align="center">
            <template #default="{ row }">
              <el-tag
                size="small"
                :type="(INCIDENT_STATUS[row.status]?.type as any) || 'info'"
              >
                {{ INCIDENT_STATUS[row.status]?.text }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="started_at" :label="$t('开始')" width="160" />
          <el-table-column
            prop="resolved_at"
            :label="$t('恢复')"
            width="160"
            :formatter="(r: any) => r.resolved_at || '-'"
          />
          <el-table-column :label="$t('操作')" width="110" align="center">
            <template #default="{ row }">
              <el-link
                v-if="row.status !== 4"
                type="primary"
                :underline="false"
                @click="openUpdate(row)"
                >{{ $t('追加进展') }}</el-link
              >
              <span v-else>-</span>
            </template>
          </el-table-column>
          <template #empty>
            <el-empty
              :image-size="60"
              :description="$t('暂无故障与维护记录，服务一直正常')"
            />
          </template>
        </el-table>
      </template>
    </kit-card>

    <!-- 组件编辑 -->
    <kit-modal
      v-model="compVisible"
      :title="compForm.id ? t('编辑组件') : t('新建组件')"
      width="460px"
    >
      <el-form label-width="90px">
        <el-form-item :label="$t('名称')" required
          ><el-input v-model="compForm.name" :placeholder="$t('如 香港节点 / 控制台')"
        /></el-form-item>
        <el-form-item :label="$t('描述')"
          ><el-input v-model="compForm.description"
        /></el-form-item>
        <el-form-item :label="$t('状态')">
          <el-select v-model="compForm.status" style="width: 100%">
            <el-option
              v-for="(s, k) in COMP_STATUS"
              :key="k"
              :label="s.text"
              :value="Number(k)"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('排序')"
          ><el-input-number v-model="compForm.sort_order" :min="0"
        /></el-form-item>
        <el-form-item :label="$t('公开展示')"
          ><el-switch v-model="compForm.visible"
        /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="compVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          type="primary"
          :disabled="!compForm.name.trim()"
          @click="saveComp"
          >{{ $t('保存') }}</el-button
        >
      </template>
    </kit-modal>

    <!-- 发布公告 -->
    <kit-modal
      v-model="incidentVisible"
      :title="$t('发布故障 / 计划维护')"
      width="520px"
    >
      <el-form label-width="100px">
        <el-form-item :label="$t('标题')" required
          ><el-input v-model="incForm.title"
        /></el-form-item>
        <el-form-item :label="$t('类型')">
          <el-radio-group v-model="incForm.incident_type">
            <el-radio-button :value="1">{{ $t('故障') }}</el-radio-button>
            <el-radio-button :value="2">{{ $t('计划维护') }}</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('影响级别')">
          <el-radio-group v-model="incForm.impact">
            <el-radio-button :value="1">{{ $t('轻微') }}</el-radio-button>
            <el-radio-button :value="2">{{ $t('中等') }}</el-radio-button>
            <el-radio-button :value="3">{{ $t('严重') }}</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('影响组件')">
          <el-select
            v-model="incForm.component_ids"
            multiple
            style="width: 100%"
            :placeholder="$t('选择受影响组件')"
          >
            <el-option
              v-for="c in components"
              :key="c.id"
              :label="c.name"
              :value="c.id"
            />
          </el-select>
          <kit-text type="placeholder" size="xs"
            >{{ $t('发布后所选组件状态会自动置位，恢复时自动回正') }}</kit-text
          >
        </el-form-item>
        <el-form-item :label="$t('说明')"
          ><el-input v-model="incForm.content" type="textarea" :rows="3"
        /></el-form-item>
        <el-form-item :label="$t('通知客户')">
          <el-switch v-model="incForm.notify_users" />
          <!-- 发给谁、会不会花钱要写清楚：不按受影响组件筛，短信按条计费 -->
          <kit-text type="placeholder" size="xs" style="display: block">{{
            $t(
              '打开后会通知所有名下有在用机器的客户，不按上面选的受影响组件筛选。站内信人人都有；邮件和短信按已启用的渠道发，短信会产生费用。'
            )
          }}</kit-text>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="incidentVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          type="danger"
          :disabled="!incForm.title.trim()"
          @click="createIncident"
          >{{ $t('发布') }}</el-button
        >
      </template>
    </kit-modal>

    <!-- 追加进展 -->
    <kit-modal v-model="updateVisible" :title="$t('追加进展')" width="460px">
      <el-form label-width="80px">
        <el-form-item :label="$t('当前状态')">
          <el-select v-model="updForm.status" style="width: 100%">
            <el-option
              v-for="(s, k) in INCIDENT_STATUS"
              :key="k"
              :label="s.text"
              :value="Number(k)"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('说明')"
          ><el-input v-model="updForm.content" type="textarea" :rows="3"
        /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="updateVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" @click="submitUpdate">{{ $t('提交') }}</el-button>
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, reactive, computed, watch, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import {
    Grid,
    CircleCheck,
    WarningFilled,
    Tickets
  } from '@element-plus/icons-vue';
  import request from '@/utils/request';
  import type { ApiResult } from '@/api';
  import SmartStatGrid, {
    type StatItem
  } from '@/components/smart/StatGrid.vue';

  defineOptions({ name: 'AdminStatusPage' });

  const { t } = useI18n();

  const COMP_STATUS: Record<number, { text: string; type: string }> = {
    1: { text: '正常', type: 'success' },
    2: { text: '性能下降', type: 'warning' },
    3: { text: '部分故障', type: 'danger' },
    4: { text: '重大故障', type: 'danger' },
    5: { text: '维护中', type: 'warning' }
  };
  const INCIDENT_STATUS: Record<number, { text: string; type: string }> = {
    1: { text: '调查中', type: 'danger' },
    2: { text: '已定位', type: 'warning' },
    3: { text: '修复中', type: 'warning' },
    4: { text: '已恢复', type: 'success' }
  };

  const tab = ref('components');
  const loading = ref(false);
  const components = ref<any[]>([]);
  const incidents = ref<any[]>([]);
  const publicUrl = `${location.origin}${import.meta.env.BASE_URL}status`;

  const compVisible = ref(false);
  const compForm = reactive<any>({
    id: 0,
    name: '',
    description: '',
    status: 1,
    sort_order: 0,
    visible: true
  });
  const incidentVisible = ref(false);
  const incForm = reactive<any>({
    title: '',
    incident_type: 1,
    impact: 2,
    component_ids: [],
    content: '',
    notify_users: false
  });
  const updateVisible = ref(false);
  const updForm = reactive<any>({ id: 0, status: 2, content: '' });

  // 状态页首屏要回答的只有两个问题：有几个组件不正常、有没有还没恢复的事件
  const compStats = computed<StatItem[]>(() => {
    const total = components.value.length;
    const normal = components.value.filter(
      (c) => Number(c.status) === 1
    ).length;
    const shown = components.value.filter((c) => !!c.visible).length;
    const abnormal = total - normal;
    return [
      {
        label: t('服务组件'),
        value: total,
        unit: t('个'),
        icon: Grid,
        tone: 'primary',
        sub: t('对外展示 {v1} 个', { v1: shown })
      },
      {
        label: t('运行正常'),
        value: normal,
        unit: t('个'),
        icon: CircleCheck,
        tone: 'success'
      },
      {
        label: t('异常 / 维护中'),
        value: abnormal,
        unit: t('个'),
        icon: WarningFilled,
        tone: abnormal > 0 ? 'danger' : 'info',
        emphasis: true,
        sub: abnormal > 0 ? t('客户在状态页可见') : t('全部服务可用')
      }
    ];
  });
  const incidentStats = computed<StatItem[]>(() => {
    const total = incidents.value.length;
    const open = incidents.value.filter((i) => Number(i.status) !== 4).length;
    return [
      {
        label: t('进行中'),
        value: open,
        unit: t('起'),
        icon: WarningFilled,
        tone: open > 0 ? 'danger' : 'success',
        emphasis: true,
        sub: open > 0 ? t('需持续追加进展') : t('暂无未恢复事件')
      },
      {
        label: t('已恢复'),
        value: total - open,
        unit: t('起'),
        icon: CircleCheck,
        tone: 'success'
      },
      {
        label: t('累计公告'),
        value: total,
        unit: t('起'),
        icon: Tickets,
        tone: 'info'
      }
    ];
  });

  const loadComponents = async () => {
    loading.value = true;
    try {
      const r = await request.get<ApiResult<any>>(
        '/v1/admin/status/components'
      );
      components.value =
        r.data.code === 0 && r.data.data ? (r.data.data.list ?? []) : [];
    } finally {
      loading.value = false;
    }
  };
  const loadIncidents = async () => {
    loading.value = true;
    try {
      const r = await request.get<ApiResult<any>>('/v1/admin/status/incidents');
      incidents.value =
        r.data.code === 0 && r.data.data ? (r.data.data.list ?? []) : [];
    } finally {
      loading.value = false;
    }
  };

  const openComp = (row?: any) => {
    if (row) Object.assign(compForm, { ...row });
    else
      Object.assign(compForm, {
        id: 0,
        name: '',
        description: '',
        status: 1,
        sort_order: 0,
        visible: true
      });
    compVisible.value = true;
  };
  const saveComp = async () => {
    const r = await request.post<ApiResult<any>>(
      '/v1/admin/status/components',
      { ...compForm, id: compForm.id || undefined }
    );
    if (r.data.code === 0) {
      KitMessage.success(t('已保存'));
      compVisible.value = false;
      loadComponents();
    } else KitMessage.error(r.data.message);
  };
  const delComp = async (row: any) => {
    const r = await request.delete<ApiResult<any>>(
      `/v1/admin/status/components/${row.id}`
    );
    if (r.data.code === 0) {
      KitMessage.success(t('已删除'));
      loadComponents();
    } else KitMessage.error(r.data.message);
  };

  const openIncident = () => {
    Object.assign(incForm, {
      title: '',
      incident_type: 1,
      impact: 2,
      component_ids: [],
      content: '',
      notify_users: false
    });
    incidentVisible.value = true;
  };
  const createIncident = async () => {
    const r = await request.post<ApiResult<any>>('/v1/admin/status/incidents', {
      ...incForm
    });
    if (r.data.code === 0) {
      KitMessage.success(t('已发布'));
      incidentVisible.value = false;
      loadComponents();
      if (tab.value === 'incidents') loadIncidents();
    } else KitMessage.error(r.data.message);
  };

  const openUpdate = (row: any) => {
    Object.assign(updForm, {
      id: row.id,
      status: Math.min(4, (row.status || 1) + 1),
      content: ''
    });
    updateVisible.value = true;
  };
  const submitUpdate = async () => {
    const r = await request.post<ApiResult<any>>(
      `/v1/admin/status/incidents/${updForm.id}/update`,
      {
        status: updForm.status,
        content: updForm.content
      }
    );
    if (r.data.code === 0) {
      KitMessage.success(t('已追加'));
      updateVisible.value = false;
      loadIncidents();
      loadComponents();
    } else KitMessage.error(r.data.message);
  };

  watch(tab, (v) => (v === 'incidents' ? loadIncidents() : loadComponents()));
  onMounted(loadComponents);
</script>
