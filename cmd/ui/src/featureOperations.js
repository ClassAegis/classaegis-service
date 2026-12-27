// SPDX-License-Identifier: AGPL-3.0-only
// Second-level pages share the same task store; leaving a page never cancels a task.
export const operations = {
  antivirus: {
    'quick-scan': { title: '快速查杀', description: '检查常用位置，查看扫描进度与发现。' },
    'full-scan': { title: '全盘查杀', description: '检查所有磁盘中的文件，扫描期间可以返回或切换页面。' },
    'custom-scan': { title: '自定义查杀', description: '选择需要检查的文件或文件夹。' },
    'scan-records': { title: '扫描记录', description: '查看正在执行和最近完成的病毒扫描。' },
    quarantine: { title: '隔离区', description: '查看隔离文件，并按需恢复或删除。' },
    database: { title: '病毒库管理', description: '查看 ClamAV 状态、更新病毒库或重载离线文件。' },
  },
  cleanup: {
    'clean-all': { title: '垃圾扫描', description: '查看垃圾文件占用，再确认需要清理的分类。' },
    'clean-system': { title: '系统垃圾', description: '检查系统临时文件、错误报告与更新缓存。' },
    'clean-cache': { title: '应用缓存', description: '检查浏览器、着色器与缩略图缓存。' },
    'clean-records': { title: '清理记录', description: '查看最近扫描与清理的实际结果。' },
  },
  popup: {
    'popup-settings': { title: '拦截设置', description: '查看拦截状态，按需开启或关闭。' },
    'popup-rules': { title: '规则与白名单', description: '管理拦截规则与教学应用白名单。' },
    'popup-records': { title: '拦截记录', description: '查看能力服务记录的弹窗拦截事件。' },
  },
  software: {
    'software-list': { title: '已安装软件', description: '查看本机应用，按名称、来源与安装范围筛选。' },
  },
  tools: {
    processes: { title: '进程管理', description: '查看进程、资源占用和使用统计。' },
    network: { title: '网络诊断', description: '读取本机 ARP 表中的邻居设备。' },
    wake: { title: '远程唤醒', description: '向局域网设备发送唤醒魔术包。' },
    audit: { title: '设备审计', description: '读取本机设备与系统信息。' },
    hardware: { title: '硬件清单', description: '查看本机配置、部件参数和资源用量。' },
    messages: { title: '消息通知', description: '设置本机公告的内容、显示模式和持续时间。' },
  },
}

export const entryOperations = {
  antivirus: { 快速查杀:'quick-scan', 全盘查杀:'full-scan', 自定义查杀:'custom-scan', 隔离区:'quarantine', 病毒库管理:'database', 扫描记录:'scan-records' },
  cleanup: { 扫描垃圾:'clean-all', 系统垃圾:'clean-system', 应用缓存:'clean-cache', 清理记录:'clean-records' },
  popup: { 设置拦截:'popup-settings', 拦截规则:'popup-rules', 应用白名单:'popup-rules', 拦截记录:'popup-records' },
  software: { 查看已装软件:'software-list', 已装软件:'software-list', 软件卸载:'software-list' },
  tools: { 进程管理:'processes', 网络诊断:'network', 远程唤醒:'wake', 设备审计:'audit', 硬件清单:'hardware', 消息通知:'messages' },
}

export const operationInfo = (page, id) => operations[page]?.[id]
