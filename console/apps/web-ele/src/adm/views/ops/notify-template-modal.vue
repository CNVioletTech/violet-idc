<!-- 通知模板编辑弹窗（邮件/短信共用，按 channel 切换正文编辑器） -->
<template>
  <kit-modal
    v-model="visible"
    :title="form.id ? $t('编辑模板') : $t('新建模板')"
    :width="channel === 'email' ? '960px' : '640px'"
    :body-style="{ paddingTop: '8px' }"
  >
    <el-form ref="formRef" :model="form" :rules="rules" label-width="96px">
      <el-row :gutter="16">
        <el-col :span="12">
          <el-form-item :label="$t('模板名称')" prop="name">
            <el-input
              v-model="form.name"
              :placeholder="$t('如 产品开通成功')"
            />
          </el-form-item>
        </el-col>
        <el-col :span="12">
          <el-form-item :label="$t('分类')" prop="category">
            <el-select
              v-model="form.category"
              style="width: 100%"
              :disabled="form.is_system"
            >
              <el-option
                v-for="c in categories"
                :key="c.key"
                :label="c.label"
                :value="c.key"
              />
            </el-select>
          </el-form-item>
        </el-col>
        <el-col :span="12">
          <el-form-item :label="$t('触发事件')" prop="event">
            <el-select
              v-model="form.event"
              style="width: 100%"
              clearable
              filterable
              :disabled="form.is_system"
              :placeholder="$t('不绑定（在发送设置里手动指定）')"
              @change="onEventChange"
            >
              <el-option-group
                v-for="c in categories"
                :key="c.key"
                :label="c.label"
              >
                <el-option
                  v-for="e in eventsOf(c.key)"
                  :key="e.key"
                  :label="e.label"
                  :value="e.key"
                />
              </el-option-group>
            </el-select>
          </el-form-item>
        </el-col>
        <el-col :span="12">
          <el-form-item :label="$t('状态')">
            <el-switch v-model="form.enabled" />
            <kit-text
              v-if="form.is_system"
              type="secondary"
              size="xs"
              style="margin-left: 12px"
            >
              {{ $t('系统默认模板：不可删除，事件与分类不可改') }}
            </kit-text>
          </el-form-item>
        </el-col>
        <el-col v-if="channel === 'sms'" :span="24">
          <el-form-item :label="$t('渠道模板ID')" prop="template_code">
            <el-input
              v-model="form.template_code"
              :placeholder="$t('阿里云短信模板码，如 SMS_123456789')"
            />
            <kit-text type="secondary" size="xs">
              {{
                $t(
                  '短信正文由阿里云按模板码渲染；下方内容仅作参考与日志展示，变量名需与阿里云模板中的一致'
                )
              }}
            </kit-text>
            <kit-text type="warning" size="xs" style="width: 100%">
              {{
                $t(
                  '阿里云请选「通知短信」类型；「验证码」类型的变量值只能是字母或数字'
                )
              }}
            </kit-text>
          </el-form-item>
        </el-col>
        <el-col v-if="channel === 'email'" :span="24">
          <el-form-item :label="$t('邮件主题')" prop="subject">
            <el-input
              v-model="form.subject"
              :placeholder="$t('支持 {ph} 占位符', { ph: '{变量}' })"
            />
          </el-form-item>
        </el-col>
        <el-col :span="24">
          <el-form-item :label="$t('可用变量')">
            <div class="ntm-vars">
              <el-tag
                v-for="v in vars"
                :key="v.name"
                size="small"
                class="ntm-var"
                @click="insertVar(v.name)"
              >
                {{ '{' + v.name + '}' }}
                <span class="ntm-var-label">{{ v.label }}</span>
              </el-tag>
              <kit-text v-if="!vars.length" type="secondary" size="xs">
                {{ $t('选择触发事件后显示该事件可用的变量') }}
              </kit-text>
            </div>
          </el-form-item>
        </el-col>
        <el-col :span="24">
          <el-form-item
            :label="channel === 'email' ? $t('邮件正文') : $t('短信内容')"
            prop="content"
          >
            <tinymce-editor
              v-if="channel === 'email' && visible"
              ref="editorRef"
              v-model="form.content"
              :init="editorInit"
            />
            <el-input
              v-else
              ref="textRef"
              v-model="form.content"
              type="textarea"
              :rows="5"
              :placeholder="
                $t('如：您购买的产品{p1}已开通完成，到期时间{p2}', {
                  p1: '{name}',
                  p2: '{expires_at}'
                })
              "
            />
          </el-form-item>
        </el-col>
      </el-row>
    </el-form>
    <template #footer>
      <el-button @click="visible = false">{{ $t('取消') }}</el-button>
      <el-button type="primary" :loading="saving" @click="submit">{{
        $t('保存')
      }}</el-button>
    </template>
  </kit-modal>
</template>

<script setup lang="ts">
  import { ref, reactive, computed, watch } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type { FormInstance, FormRules } from 'element-plus';
  import TinymceEditor from '@/components/TinymceEditor/index.vue';
  import {
    createNotifyTpl,
    updateNotifyTpl,
    type NotifyTemplate
  } from '@/api/smart/admin-system';
  import { useNotifyCatalog, copyText } from './notify-common';

  const props = defineProps<{
    modelValue: boolean;
    channel: 'email' | 'sms';
    data?: NotifyTemplate | null;
  }>();
  const emit = defineEmits<{
    (e: 'update:modelValue', v: boolean): void;
    (e: 'done'): void;
  }>();

  const { t: tr } = useI18n();
  const { categories, events, eventOf } = useNotifyCatalog();
  const formRef = ref<FormInstance>();
  const editorRef = ref<any>(null);
  const textRef = ref<any>(null);
  const saving = ref(false);
  const editorInit = { height: 380 };

  const visible = computed({
    get: () => props.modelValue,
    set: (v) => emit('update:modelValue', v)
  });

  const blank = () => ({
    id: 0,
    category: 'product',
    event: '',
    name: '',
    subject: '',
    content: '',
    template_code: '',
    enabled: true,
    is_system: false
  });
  const form = reactive<any>(blank());

  const rules = computed<FormRules>(() => ({
    name: [{ required: true, message: tr('请输入模板名称'), trigger: 'blur' }],
    subject:
      props.channel === 'email'
        ? [{ required: true, message: tr('请输入邮件主题'), trigger: 'blur' }]
        : [],
    content: [{ required: true, message: tr('请输入内容'), trigger: 'blur' }]
  }));

  const eventsOf = (cat: string) =>
    events.value.filter(
      (e) => e.category === cat && !(props.channel === 'sms' && e.ops)
    );
  const vars = computed(() => eventOf(form.event)?.vars || []);

  watch(
    () => props.modelValue,
    (v) => {
      if (!v) return;
      Object.assign(form, blank(), props.data ? { ...props.data } : {});
    }
  );

  /** 选事件时自动跟随分类；名字为空时用事件名填上 */
  const onEventChange = (key: string) => {
    const e = eventOf(key);
    if (!e) return;
    form.category = e.category;
    if (!form.name) form.name = e.label;
  };

  /** 点变量：能插进编辑器就插，否则复制到剪贴板 */
  const insertVar = async (name: string) => {
    const ph = '{' + name + '}';
    const ed = editorRef.value?.editorIns;
    if (props.channel === 'email' && ed) {
      ed.insertContent(ph);
      return;
    }
    const ta: HTMLTextAreaElement | undefined = textRef.value?.textarea;
    if (ta) {
      const s = ta.selectionStart ?? form.content.length;
      const e = ta.selectionEnd ?? s;
      form.content = form.content.slice(0, s) + ph + form.content.slice(e);
      return;
    }
    if (await copyText(ph)) KitMessage.success(tr('已复制 {v1}', { v1: ph }));
  };

  const submit = () =>
    formRef.value?.validate?.(async (ok) => {
      if (!ok) return;
      saving.value = true;
      const body = {
        channel: props.channel,
        category: form.category,
        event: form.event || '',
        name: form.name,
        subject: form.subject,
        content: form.content,
        template_code: form.template_code,
        enabled: form.enabled
      };
      try {
        if (form.id) await updateNotifyTpl(form.id, body);
        else await createNotifyTpl(body);
        KitMessage.success(tr('保存成功'));
        visible.value = false;
        emit('done');
      } catch (e: any) {
        KitMessage.error(e.message);
      } finally {
        saving.value = false;
      }
    });
</script>

<style scoped>
  .ntm-vars {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    line-height: 1;
  }
  .ntm-var {
    cursor: pointer;
    font-family: var(--el-font-family-mono, monospace);
  }
  .ntm-var-label {
    margin-left: 4px;
    opacity: 0.7;
    font-family: var(--el-font-family);
  }
</style>
