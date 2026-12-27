<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<script setup>
import { computed } from 'vue'
const props = defineProps({ value: { type: Object, default: () => ({}) } })
const labels = { verdict:'扫描判定', deployment:'部署方式', maxFileSizeMB:'单文件上限（MB）', scanning:'正在扫描', loaded:'已加载', version:'版本', hashes:'哈希规则数', patterns:'特征规则数', quarantine:'隔离区', count:'数量', scan:'扫描', db:'病毒库', enabled:'已启用', watching:'正在拦截', blockedTotal:'累计拦截', eventsBuffered:'缓存记录', rules:'规则', stats:'统计', block:'拦截规则数', whitelist:'白名单数', items:'隔离文件', originalPath:'原路径', quarantinedAt:'隔离时间', sizeBytes:'文件大小（字节）', severity:'级别', rule:'规则', path:'路径', categories:'清理分类', findings:'扫描发现', totalFiles:'文件总数', totalBytes:'总字节数', deletedFiles:'已删除文件', deletedBytes:'已释放字节数', failedFiles:'失败文件数', skippedErrors:'跳过错误数', durationMs:'耗时（毫秒）', scannedFiles:'已检查文件', scannedBytes:'已检查字节数', threatsTotal:'发现威胁数', threats:'威胁', cancelled:'已取消', scannedRoots:'检查目录', skippedLarge:'跳过大文件数', mode:'模式', processes:'进程', process:'程序', workingSet:'内存（字节）', totalIn:'累计接收（字节）', totalOut:'累计发送（字节）', rateIn:'接收速率（字节/秒）', rateOut:'发送速率（字节/秒）', foregroundSeconds:'前台使用（秒）', lanIn:'内网接收（字节）', lanOut:'内网发送（字节）', wanIn:'外网接收（字节）', wanOut:'外网发送（字节）', trimmed:'已优化进程', freedBytes:'释放内存（字节）', failures:'失败项', events:'拦截记录', time:'时间', timestamp:'时间', action:'动作', title:'窗口标题', class:'窗口类', name:'名称', id:'标识', files:'文件数', bytes:'字节数', hosts:'设备', sent:'已发送', packets:'魔术包数', targets:'目标', ip:'IP 地址', mac:'MAC 地址', type:'类型', remaining:'剩余条数', hasMore:'还有记录', truncated:'结果已截断', findingsTruncated:'发现列表已截断', computer:'计算机', os:'系统', cpu:'处理器', memoryBytes:'内存（字节）', disks:'磁盘', networkAdapters:'网卡', displays:'显示器', adapters:'适配器', edid:'EDID', devices:'设备', kernelMode:'内核模式', captureUpload:'画面上传', supported:'支持', reason:'说明', lastScan:'最近扫描', lastRun:'最近清理', running:'正在运行' }
const entries = computed(() => Object.entries(props.value || {}))
const label = key => labels[key] || key
const cell = value => value === true ? '是' : value === false ? '否' : value == null ? '—' : typeof value === 'object' ? JSON.stringify(value) : String(value)
const columns = rows => [...new Set(rows.flatMap(row => Object.keys(row || {})))]
</script>
<template>
  <div class="task-result">
    <template v-for="[key, value] in entries" :key="key">
      <section v-if="Array.isArray(value)" class="result-array">
        <strong>{{ label(key) }} <small>（{{ value.length }}）</small></strong>
        <div v-if="value.length && value.every(row => row && typeof row === 'object' && !Array.isArray(row))" class="result-table-wrap">
          <table><thead><tr><th v-for="column in columns(value)" :key="column">{{ label(column) }}</th></tr></thead><tbody><tr v-for="(row, index) in value" :key="index"><td v-for="column in columns(value)" :key="column">{{ cell(row[column]) }}</td></tr></tbody></table>
        </div>
        <p v-else>{{ value.length ? value.map(cell).join('、') : '暂无记录' }}</p>
      </section>
      <details v-else-if="value && typeof value === 'object'" open><summary>{{ label(key) }}</summary><TaskResult :value="value" /></details>
      <div v-else class="result-field"><span>{{ label(key) }}</span><b>{{ cell(value) }}</b></div>
    </template>
    <p v-if="!entries.length">没有附加结果。</p>
  </div>
</template>
<style scoped>
.task-result{font-size:12px;line-height:1.7;overflow-wrap:anywhere}.result-field{display:flex;gap:20px;justify-content:space-between;border-bottom:1px solid var(--line);padding:6px 0}.result-field span,small{color:var(--muted)}.result-field b{font-weight:400;text-align:right}.result-array{margin:14px 0}.result-array p{color:var(--muted)}.result-table-wrap{overflow:auto;max-height:300px;margin-top:8px}table{border-collapse:collapse;width:100%;font-size:11px}th,td{border-bottom:1px solid var(--line);padding:7px;text-align:left;max-width:280px;min-width:75px;overflow-wrap:anywhere}th{color:var(--slate);position:sticky;top:0;background:var(--surface)}details{padding:6px 0}summary{cursor:pointer;color:var(--slate)}details>.task-result{padding-left:12px}
</style>
