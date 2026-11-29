<!-- 短信日志 -->
<template>
  <notify-log-table channel="sms" cache-key="LogSms" />
</template>
<script setup lang="ts">
  import NotifyLogTable from '../notify-log-table.vue';
  defineOptions({ name: 'LogSms' });
</script>
