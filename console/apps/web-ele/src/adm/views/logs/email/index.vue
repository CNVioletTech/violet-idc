<!-- 邮件日志 -->
<template>
  <notify-log-table channel="email" cache-key="LogEmail" />
</template>
<script setup lang="ts">
  import NotifyLogTable from '../notify-log-table.vue';
  defineOptions({ name: 'LogEmail' });
</script>
