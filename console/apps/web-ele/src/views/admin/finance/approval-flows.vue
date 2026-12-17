<script lang="ts" setup>
/**
 * 审批流程：审批中心每一类单据审几步（1 到 3 步）、每一步哪些角色能审、同一个人能不能连审。
 * 入口在审批中心页右上角，「设置总览」里也指到这里，不单独占菜单（菜单表里是隐藏页，见 admin/menu.ts）。
 *
 * 只有超级管理员能改（后端也只认超管）；有查看权限的人能看，页面只读、没有保存按钮。
 * 改配置只影响还没开始审的单据：已经开始审的按开始时的配置走完（接口回的 in_progress 是这种单据有几张）。
 * 某一步不指定角色 = 谁能审跟原来一样（持有这一类原「通过 / 驳回」权限点的人）。超级管理员不受步骤角色限制，
 * 但受「能否连审」限制。接口见 smart 仓库 docs/finance-frontend-api.md 第 3 节。
 */
import type { ApprovalFlow } from '#/api/admin-approval-flows';

import { computed, onMounted, reactive, ref } from 'vue';
import { useRouter } from 'vue-router';

import {
  ElAlert,
  ElButton,
  ElInput,
  ElMessageBox,
  ElOption,
  ElSelect,
  ElSwitch,
  ElTag,
} from 'element-plus';

import { approvalKindEnabled } from '#/admin/finance-edition';
import { isSuperAdmin, KitCard, KitMessage, KitPage, t } from '#/admin/kit';
import {
  listApprovalFlows,
  listRoleOptions,
  saveApprovalFlow,
} from '#/api/admin-approval-flows';
import { FinanceError } from '#/api/admin-finance';

defineOptions({ name: 'AdminApprovalFlows' });

const router = useRouter();
/**
 * 能不能改：以后端返回的 can_edit 为准（只有超级管理员是 true，对接说明 3.1）；老后端不回时按是不是超管判断。
 * 不能改的只读：能看，没有保存等按钮。万一保存被拒（73016），也改成只读。
 */
const canEdit = ref<boolean | undefined>(undefined);
const canSave = computed(() => canEdit.value ?? isSuperAdmin());

/** 原权限点的叫法：步骤不指定角色时按它们判断，页面上写给人看 */
const AUTHORITY_NAME: Record<string, string> = {
  'admin:fapiao-requests::issue:post': '开票-开具',
  'admin:fapiao-requests::reject:post': '开票-驳回',
  'admin:payments::confirm:post': '支付-确认收款',
  'admin:refunds::approve:post': '退款-通过',
  'admin:refunds::reject:post': '退款-拒绝',
  'admin:withdrawals::approve:post': '提现-放款',
  'admin:withdrawals::reject:post': '提现-驳回',
};

interface EditStep {
  name: string;
  role_ids: number[];
}
interface EditFlow {
  allow_same_approver: boolean;
  steps: EditStep[];
}

const loading = ref(false);
const flows = ref<ApprovalFlow[]>([]);
const roles = ref<{ id: number; name: string }[]>([]);
const edit = reactive<Record<string, EditFlow>>({});
const saving = reactive<Record<string, boolean>>({});

function reset(f: ApprovalFlow) {
  edit[f.type] = {
    allow_same_approver: f.allow_same_approver,
    steps: f.steps.map((s) => ({ name: s.name, role_ids: [...s.role_ids] })),
  };
}

async function load() {
  loading.value = true;
  try {
    const { canEdit: can, list } = await listApprovalFlows();
    canEdit.value = can;
    flows.value = list.filter((f) => approvalKindEnabled(f.type));
    flows.value.forEach((f) => reset(f));
  } catch (error: any) {
    KitMessage.error(error?.message || t('加载失败'));
  } finally {
    loading.value = false;
  }
}

/** 角色候选：现有的角色列表；取不到时只有已经配上的那几个 */
async function loadRoles() {
  try {
    roles.value = await listRoleOptions();
  } catch {
    /* 没有「角色-查看」权限 */
  }
}

function roleOptions(f: ApprovalFlow) {
  const known = new Map(roles.value.map((r) => [r.id, r.name]));
  for (const s of f.steps) {
    for (const r of s.roles) {
      if (!known.has(r.id))
        known.set(r.id, r.deleted ? `${r.name}（${t('已删除')}）` : r.name);
    }
  }
  return [...known].map(([id, name]) => ({ id, name }));
}

const deletedRoles = (f: ApprovalFlow) =>
  f.steps.flatMap((s) =>
    s.roles
      .filter((r) => r.deleted)
      .map((r) => `${t('第 {v1} 步', { v1: s.step })}「${r.name}」`),
  );

function addStep(type: string) {
  const e = edit[type]!;
  if (e.steps.length >= 3) return;
  // 新建多步配置（原来存的是 1 步）：「同一个人可以审多步」默认不勾（后端 1319ae9 多步不传时也是不允许）；
  // 原来就是多步的，保留存着的值
  const saved = flows.value.find((f) => f.type === type);
  if (e.steps.length === 1 && (saved?.steps.length ?? 1) <= 1)
    e.allow_same_approver = false;
  e.steps.push({ name: '', role_ids: [] });
}

function removeStep(type: string, i: number) {
  const e = edit[type]!;
  if (e.steps.length <= 1) return;
  e.steps.splice(i, 1);
}

function restoreDefault(type: string) {
  edit[type] = {
    allow_same_approver: true,
    steps: [{ name: '', role_ids: [] }],
  };
}

async function save(f: ApprovalFlow) {
  const e = edit[f.type]!;
  if (e.steps.some((s) => s.name.trim().length > 32)) {
    KitMessage.warning(t('步骤名称不能超过 32 个字'));
    return;
  }
  if (f.in_progress > 0) {
    try {
      await ElMessageBox.confirm(
        t(
          '有 {v1} 张{v2}单据已经开始审，它们仍按原来的配置走完；新的配置只影响还没开始审的单据。',
          {
            v1: f.in_progress,
            v2: t(f.title),
          },
        ),
        t('保存「{v1}」的审批流程', { v1: t(f.title) }),
        {
          cancelButtonText: t('取消'),
          confirmButtonText: t('保存'),
          type: 'warning',
        },
      );
    } catch {
      return;
    }
  }
  saving[f.type] = true;
  try {
    const saved = await saveApprovalFlow(f.type, {
      allow_same_approver: e.allow_same_approver,
      steps: e.steps.map((s) => ({
        name: s.name.trim(),
        role_ids: s.role_ids,
      })),
    });
    const i = flows.value.findIndex((x) => x.type === f.type);
    if (i !== -1) flows.value[i] = saved;
    reset(saved);
    KitMessage.success(t('已保存'));
  } catch (error: any) {
    if (error instanceof FinanceError && error.code === 73_016) {
      // 只有超级管理员能改：页面改成只读，改了没保存的恢复成库里的
      canEdit.value = false;
      reset(f);
      KitMessage.warning(
        t('只有超级管理员能修改审批流程，这次没有保存，配置没变。'),
      );
      return;
    }
    KitMessage.error(error?.message || t('保存失败'));
  } finally {
    saving[f.type] = false;
  }
}

onMounted(() => Promise.all([load(), loadRoles()]));
</script>

<template>
  <KitPage>
    <template #actions>
      <ElButton @click="router.push('/finance/approvals')">{{
        t('回到审批中心')
      }}</ElButton>
    </template>
    <ElAlert
      class="flw-alert"
      :closable="false"
      show-icon
      :title="
        t(
          '改配置只影响还没开始审的单据：已经开始审的单据按开始时的配置走完。前面的步骤通过只流转到下一步，最后一步通过才执行原来的退款 / 放款 / 入账 / 开票；任一步驳回即结束（线下入款里网关渠道的单子不能驳回，见线下入款一栏）。',
        )
      "
      type="info"
    />
    <ElAlert
      v-if="!canSave"
      class="flw-alert"
      :closable="false"
      show-icon
      :title="t('只有超级管理员可以修改审批流程')"
      type="warning"
    />
    <div v-loading="loading" class="flw-list">
      <KitCard v-for="f in flows" :key="f.type">
        <template #header>
          <span class="flw-title">{{ t(f.title) }}</span>
          <ElTag
            v-if="f.is_default"
            class="flw-gap"
            disable-transitions
            size="small"
            type="info"
          >
            {{ t('出厂配置') }}
          </ElTag>
          <ElTag
            v-if="f.in_progress > 0"
            class="flw-gap"
            disable-transitions
            size="small"
            type="warning"
          >
            {{ t('{v1} 张审批中', { v1: f.in_progress }) }}
          </ElTag>
          <span v-if="f.updated_at" class="flw-sub flw-gap">{{
            t('上次修改 {v1}', { v1: f.updated_at })
          }}</span>
        </template>
        <template v-if="edit[f.type]">
          <ElAlert
            v-if="deletedRoles(f).length > 0"
            class="flw-alert"
            :closable="false"
            show-icon
            :title="
              t(
                '{v1} 配的角色已被删除：这一步除了超级管理员没人能审，请改掉。',
                { v1: deletedRoles(f).join('、') },
              )
            "
            type="error"
          />
          <div v-for="(s, i) in edit[f.type]!.steps" :key="i" class="flw-step">
            <span class="flw-no">{{ t('第 {v1} 步', { v1: i + 1 }) }}</span>
            <ElInput
              v-model="s.name"
              :disabled="!canSave"
              maxlength="32"
              :placeholder="
                edit[f.type]!.steps.length === 1
                  ? t('审核')
                  : t('第 {v1} 步', { v1: i + 1 })
              "
              style="width: 180px"
            />
            <ElSelect
              v-model="s.role_ids"
              clearable
              collapse-tags
              collapse-tags-tooltip
              :disabled="!canSave"
              filterable
              multiple
              :placeholder="t('不指定：有原审批权限的人都能审')"
              style="width: 320px"
            >
              <ElOption
                v-for="r in roleOptions(f)"
                :key="r.id"
                :label="r.name"
                :value="r.id"
              />
            </ElSelect>
            <ElButton
              v-if="canSave && edit[f.type]!.steps.length > 1"
              link
              type="danger"
              @click="removeStep(f.type, i)"
            >
              {{ t('删除这一步') }}
            </ElButton>
            <span class="flw-sub">
              {{
                i === edit[f.type]!.steps.length - 1
                  ? t('最后一步：通过后执行原动作')
                  : t('通过后交给下一步')
              }}
            </span>
          </div>
          <div class="flw-row">
            <ElButton
              v-if="canSave && edit[f.type]!.steps.length < 3"
              size="small"
              @click="addStep(f.type)"
            >
              + {{ t('加一步') }}
            </ElButton>
            <label class="flw-switch">
              <ElSwitch
                v-model="edit[f.type]!.allow_same_approver"
                :disabled="!canSave"
              />
              {{ t('同一个人可以审同一张单据的多步') }}
            </label>
            <span class="flw-sub">{{
              t('不勾的话，审过前面任何一步的人不能再审后面的步骤。')
            }}</span>
          </div>
          <!-- 能否驳回按单据：线下入款里只有对公转账、USDT 的单子能驳回（对接说明第 1 节、2.4） -->
          <p v-if="f.type === 'offline_payment'" class="flw-sub">
            {{
              t(
                '驳回：只有对公转账、USDT 的待支付单能驳回，驳回就是关掉这张待支付单，驳回原因客户能看到。支付宝、微信等网关渠道的单子只能通过（人工确认收款），不能驳回——客户可能正在付，关掉后付成功的钱入不了账；没人确认时由网关回调或超时自己关闭。',
              )
            }}
          </p>
          <p class="flw-sub">
            {{
              t(
                '不指定角色的步骤：有「{v1}」{v2}权限点的人都能审（超级管理员不受角色限制，但受「能否连审」限制）。',
                {
                  v1: t(
                    AUTHORITY_NAME[f.approve_authority] ?? f.approve_authority,
                  ),
                  // 驳回和通过是同一个权限点时（线下入款：能确认收款的人也能驳回）只写一个
                  v2:
                    f.reject_supported &&
                    f.reject_authority &&
                    f.reject_authority !== f.approve_authority
                      ? t('或「{v1}」', {
                          v1: t(
                            AUTHORITY_NAME[f.reject_authority] ??
                              f.reject_authority,
                          ),
                        })
                      : '',
                },
              )
            }}
          </p>
          <div v-if="canSave" class="flw-foot">
            <ElButton size="small" @click="restoreDefault(f.type)">{{
              t('改回出厂配置')
            }}</ElButton>
            <ElButton size="small" @click="reset(f)">{{
              t('撤销修改')
            }}</ElButton>
            <ElButton
              :loading="saving[f.type]"
              size="small"
              type="primary"
              @click="save(f)"
            >
              {{ t('保存') }}
            </ElButton>
          </div>
        </template>
      </KitCard>
    </div>
  </KitPage>
</template>

<style scoped>
.flw-alert {
  margin-bottom: 12px;
}

.flw-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.flw-title {
  font-weight: 600;
}

.flw-gap {
  margin-left: 8px;
}

.flw-sub {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.flw-step {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  padding: 6px 0;
}

.flw-no {
  width: 56px;
  font-size: 13px;
  font-weight: 600;
}

.flw-row {
  display: flex;
  gap: 16px;
  align-items: center;
  padding: 8px 0;
}

.flw-switch {
  display: inline-flex;
  gap: 8px;
  align-items: center;
  font-size: 13px;
}

.flw-foot {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
}
</style>
