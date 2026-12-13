<script setup lang="ts">
import EgressLogTable from './EgressLogTable.vue'
import MachineStatus from './MachineStatus.vue'
</script>

<template>
  <div class="pg-page">
    <el-card shadow="never">
      <div class="pg-toolbar">
        <h2>异常</h2>
      </div>
      <el-tabs>
        <el-tab-pane label="对外异常" name="egress">
          <EgressLogTable />
        </el-tab-pane>
        <el-tab-pane label="机器状态" name="status" lazy>
          <MachineStatus />
        </el-tab-pane>
      </el-tabs>
    </el-card>
  </div>
</template>
