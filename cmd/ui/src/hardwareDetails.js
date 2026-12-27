// SPDX-License-Identifier: AGPL-3.0-only
const number = value => value != null && value !== '' ? Number(value) : NaN
const positive = value => Number.isFinite(number(value)) && number(value) > 0
const units = (value, suffix) => positive(value) ? `${value} ${suffix}` : ''
const join = (...parts) => parts.filter(Boolean).join(' · ')
const gib = value => positive(value) ? `${+(value / 2 ** 30).toFixed(1)} GiB` : ''
const frequency = value => positive(value) ? `${+(value / 1000).toFixed(2)} GHz` : ''
const names = (items, field) => [...new Set(items.map(d => d[field]?.trim()).filter(Boolean))].join(' / ')
const section = (title, metrics, groups, meter) => ({ title, metrics, groups, meter })
const group = (title, fields) => ({ title, fields })
const memoryType = type => ({ 20:'DDR', 21:'DDR2', 24:'DDR3', 26:'DDR4', 27:'LPDDR', 28:'LPDDR2', 29:'LPDDR3', 30:'LPDDR4', 34:'DDR5', 35:'LPDDR5' })[type]
const buses = { 1:'SCSI', 3:'ATA', 7:'USB', 8:'RAID', 9:'iSCSI', 10:'SAS', 11:'SATA', 12:'SD', 13:'MMC', 14:'虚拟磁盘', 15:'文件支持的虚拟磁盘', 16:'存储空间', 17:'NVMe', 18:'SCM', 19:'UFS' }
const networkStates = { 0:'未连接', 1:'连接中', 2:'已连接', 3:'正在断开', 4:'硬件不存在', 5:'已禁用', 6:'硬件故障', 7:'网线已拔出', 8:'正在验证', 9:'验证成功', 10:'验证失败' }
const dateOnly = value => dateValue(value)?.toLocaleDateString('zh-CN') || ''
function dateValue(value) {
  const date = value ? new Date(value) : null
  return date && Number.isFinite(date.getTime()) ? date : null
}
function uptime(value, capturedAt) {
  const start = dateValue(value)
  if (!start || !Number.isFinite(capturedAt) || capturedAt < start.getTime()) return ''
  const minutes = Math.floor((capturedAt - start.getTime()) / 60000)
  return `${Math.floor(minutes / 60)} 小时 ${minutes % 60} 分`
}
export function linkRate(value) {
  if (!positive(value) || value >= 1e15) return ''
  return value >= 1e9 ? `${+(value / 1e9).toFixed(2)} Gbps` : `${+(value / 1e6).toFixed(2)} Mbps`
}
export function usage(total, free) {
  if (!positive(total) || !Number.isFinite(number(free)) || free < 0 || free > total) return null
  return Math.round((1 - free / total) * 100)
}
function resolution(d) {
  if (!positive(d.CurrentHorizontalResolution) || !positive(d.CurrentVerticalResolution)) return d.VideoModeDescription
  return join(`${d.CurrentHorizontalResolution} × ${d.CurrentVerticalResolution}`, units(d.CurrentRefreshRate, 'Hz'), units(d.CurrentBitsPerPixel, '位色'))
}
export function driveDetails(data) {
  const physical = data.physicalStorage || []
  return (data.drives || []).map((d, i) => {
    const storage = (data.storage || []).find(s => d.Index != null && s.Number === d.Index)
    const serial = (d.SerialNumber || storage?.SerialNumber)?.trim()
    const physicalDisk = serial && physical.find(p => p.SerialNumber?.trim() === serial)
    const media = ({ 3:'机械硬盘', 4:'固态 SSD', 5:'存储级内存' })[physicalDisk?.MediaType] || d.MediaType
    const health = ({ 0:'正常', 1:'警告', 2:'异常', 5:'未知' })[storage?.HealthStatus] || d.Status
    const letters = (data.partitions || []).filter(p => p.DiskNumber === d.Index && typeof p.DriveLetter === 'string' && /^[A-Z]$/i.test(p.DriveLetter)).map(p => p.DriveLetter + ':')
    return { letters, media, panel: section(`物理硬盘 ${i + 1}`, [
      ['容量', gib(d.Size)], ['接口', buses[storage?.BusType] || d.InterfaceType], ['介质', media], ['健康', health],
    ], [group('', [['型号', d.Model], ['品牌', d.Manufacturer], ['系统盘序号', storage?.IsSystem === true ? d.Index : null],
      ['序列号', serial, 2], ['固件', d.FirmwareRevision], ['分区数', d.Partitions], ['盘符', letters.join(' / '), 2]])]) }
  })
}
export function detailPanels(key, data, capturedAt, live) {
  if (!data) return []
  const { bios = {}, computer = {}, os = {} } = data
  const board = data.boards?.[0] || {}
  const firmware = data.firmware
  const secureBoot = data.secureBoot == null ? '' : data.secureBoot ? '开启' : '关闭'
  const smbios = positive(bios?.SMBIOSMajorVersion) && bios?.SMBIOSMinorVersion != null
    ? `${bios.SMBIOSMajorVersion}.${bios.SMBIOSMinorVersion}` : ''
  const memory = data.memory || []
  const arrays = data.memoryArrays || []
  switch (key) {
    case 'cpu': return (data.cpu || []).map(d => section('处理器', [
      ['核心线程', join(units(d.NumberOfCores, '核'), units(d.NumberOfLogicalProcessors, '线程'))],
      ['最高报告频率', frequency(d.MaxClockSpeed)], ['最大睿频', frequency(d.BoostClockMHz)],
      ['缓存', join(positive(d.L2CacheSize) && `L2 ${d.L2CacheSize} KiB`, positive(d.L3CacheSize) && `L3 ${d.L3CacheSize} KiB`)],
    ], [group('规格', [['品牌', d.Manufacturer], ['型号', d.Name, 2], ['当前报告频率', frequency(d.CurrentClockSpeed)],
      ['总线频率', units(d.ExtClock, 'MHz')], ['代号', d.CodeName], ['制造工艺', d.Process], ['插座', d.SocketDesignation],
      ['TDP', units(d.TDP, 'W')], ['电压', Number.isInteger(d.CurrentVoltage) && d.CurrentVoltage > 128 ? units((d.CurrentVoltage & 127) / 10, 'V') : ''],
      ['家族', data.cpuIdentity, 2], ['指令集', data.cpuFeatures?.join(' · '), 3]])], ['当前占用', live?.cpuLoad]))
    case 'memory': {
      const used = usage(live?.os?.TotalVisibleMemorySize, live?.os?.FreePhysicalMemory)
      const slots = arrays.reduce((sum, item) => sum + (item.MemoryDevices || 0), 0)
      const max = arrays.reduce((sum, item) => sum + (item.MaxCapacityEx || (item.MaxCapacity !== 2147483648 ? item.MaxCapacity : 0) || 0), 0)
      const configs = [...new Set(memory.map(d => join(gib(d.Capacity), d.Manufacturer?.trim())).filter(Boolean))]
      const values = field => [...new Set(memory.map(d => d[field]).filter(positive))].join(' / ')
      return [section('内存', [['总容量', gib(computer?.TotalPhysicalMemory)], ['已用', used == null ? '' : `${used}%`],
        ['组成', join(memory.length ? `${memory.length} 条` : '', configs.join(' / '))], ['类型', [...new Set(memory.map(d => memoryType(d.SMBIOSMemoryType)).filter(Boolean))].join(' / ')]],
      [group('规格', [['品牌', names(memory, 'Manufacturer')], ['标称速率', values('Speed')], ['配置速率', values('ConfiguredClockSpeed')],
        ['内存条', units(memory.length, '条')], ['插槽', slots ? `${memory.length} / ${slots}` : ''],
        ['工作电压', [...new Set(memory.map(d => d.ConfiguredVoltage).filter(positive))].map(v => `${v / 1000} V`).join(' / ')], ['最大支持', gib(max * 1024)]]),
      group('内存条明细', memory.map((d, i) => [d.DeviceLocator || `第 ${i + 1} 条`, join(gib(d.Capacity), memoryType(d.SMBIOSMemoryType), units(d.ConfiguredClockSpeed || d.Speed, 'MT/s'), d.PartNumber?.trim()), 3]))], ['已用', used])]
    }
    case 'boards': return [section('主板与固件', [['主板厂商', board.Manufacturer], ['主板型号', board.Product], ['芯片组', names(data.chipset || [], 'Name')], ['BIOS 版本', bios?.SMBIOSBIOSVersion]],
      [group('详细信息', [['整机型号', join(computer?.Manufacturer, computer?.Model), 3], ['主板', join(board.Manufacturer, board.Product), 2], ['版本', board.Version],
        ['序列号', board.SerialNumber], ['SMBIOS', smbios, 2], ['BIOS 厂商', bios?.Manufacturer, 2], ['BIOS 版本', bios?.SMBIOSBIOSVersion], ['BIOS 日期', dateOnly(bios?.ReleaseDate)]])])]
    case 'graphics': {
      const graphics = data.graphics || []
      const isVirtual = d => /^(ROOT|SWD)\\/i.test(d.PNPDeviceID || '') || /virtual|remote display|indirect display|miracast/i.test(d.Name || '')
      const virtual = graphics.filter(isVirtual)
      const hardware = graphics.filter(d => !isVirtual(d))
      return [...hardware.map((d, i) => section(hardware.length > 1 ? `显卡 ${i + 1}` : '显卡', [
        ['专用显存', gib(d.DedicatedBytes)], ['共享显存', gib(d.SharedBytes)], ['品牌', d.AdapterCompatibility], ['接口', d.PNPDeviceID?.startsWith('PCI\\') ? 'PCI' : ''],
      ], [group('', [['型号', d.Name, 2], ['显存合计', gib((d.DedicatedBytes || 0) + (d.SharedBytes || 0))],
        ['显存来源', d.MemorySource], ['驱动版本', d.DriverVersion, 2], ['当前分辨率', resolution(d), 3], ['支持模式', d.DisplayModes?.join(' · '), 3]])])),
      ...(virtual.length ? [section('虚拟显示器', [], [group('', [['数量', units(virtual.length, '个')], ['明细', names(virtual, 'Name'), 2]])])] : [])]
    }
    case 'drives': return driveDetails(data).map(item => item.panel)
    case 'network': return [...(data.network || []).map((d, i) => {
      const medium = (data.networkMedium || []).find(n => n.InterfaceDescription === d.Name)?.NdisPhysicalMedium
      const type = ({ 1:'WLAN', 9:'WLAN', 10:'蓝牙', 14:'以太网' })[medium] || (/wi-?fi|wireless|wlan/i.test(d.Name || '') ? 'WLAN' : d.AdapterType)
      const addresses = (data.networkConfig || []).find(n => n.Index === d.Index)?.IPAddress
      return section(`网卡 ${i + 1}`, [['连接方式', type], ['速率', linkRate(d.Speed)], ['状态', networkStates[d.NetConnectionStatus]], ['品牌', d.Manufacturer]],
        [group('', [['名称', d.Name, 3], ['MAC', d.MACAddress, 2], ['类型', d.AdapterType], ['IP', addresses?.join(' / '), 3]])])
    }), section('声卡', [], [group('', [['声卡', names(data.sound || [], 'Name'), 3]])])]
    case 'os': return [section('系统与固件', [['操作系统', join(os?.Caption, os?.Version, os?.OSArchitecture), 4], ['安装日期', dateOnly(os?.InstallDate)],
      ['已开机', uptime(os?.LastBootUpTime, capturedAt)], ['启动模式', firmware]], [
      group('系统信息', [['计算机名', computer?.Name], ['系统版本', os?.BuildNumber], ['启动时间', dateValue(os?.LastBootUpTime)?.toLocaleString('zh-CN')]]),
      group('固件与启动', [['BIOS 厂商', bios?.Manufacturer, 3], ['BIOS 版本', bios?.SMBIOSBIOSVersion], ['BIOS 日期', dateOnly(bios?.ReleaseDate)], ['SMBIOS', smbios],
        ['启动模式', firmware], ['判定依据', data.firmwareEvidence, 2], ['安全启动', secureBoot], ['UEFI 证书', data.uefiCertificate ? '已读取签名数据库' : '', 2]]),
    ])]
    default: return []
  }
}
