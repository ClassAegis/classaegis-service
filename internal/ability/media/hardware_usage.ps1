# SPDX-License-Identifier: AGPL-3.0-only
function Sample-Cim($class, $fields, $filter, $namespace = 'root/cimv2') {
    try {
        $query = @{ ClassName = $class; Namespace = $namespace; OperationTimeoutSec = 1; ErrorAction = 'Stop' }
        if ($filter) { $query.Filter = $filter }
        Get-CimInstance @query | Select-Object -Property $fields
    } catch {}
}

$cpu = @(Sample-Cim Win32_Processor ('LoadPercentage', 'CurrentClockSpeed'))
$os = Sample-Cim Win32_OperatingSystem ('TotalVisibleMemorySize', 'FreePhysicalMemory')
$volumes = @(Sample-Cim Win32_LogicalDisk ('DeviceID', 'Size', 'FreeSpace') 'DriveType=3')
$gpu = @(Sample-Cim Win32_PerfFormattedData_GPUPerformanceCounters_GPUEngine ('Name', 'UtilizationPercentage'))
$thermal = @(Sample-Cim MSAcpi_ThermalZoneTemperature ('InstanceName', 'CurrentTemperature') '' 'root/wmi' |
    Where-Object { $_.CurrentTemperature -ge 2732 -and $_.CurrentTemperature -le 4232 } |
    ForEach-Object { @{ Name = $_.InstanceName; Celsius = [Math]::Round($_.CurrentTemperature / 10 - 273.15, 1) } })
if (!$cpu.Count -and !$os -and !$volumes.Count -and !$gpu.Count -and !$thermal.Count) {
    throw 'No hardware utilization providers responded'
}

$gpuLoad = $null
if ($gpu.Count) {
    $busy = $gpu | Group-Object { $_.Name -replace '^pid_\d+_', '' } |
        ForEach-Object { ($_.Group | Measure-Object UtilizationPercentage -Sum).Sum }
    $gpuLoad = [Math]::Min(100, [double]($busy | Measure-Object -Maximum).Maximum)
}
[ordered]@{
    capturedAt = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
    cpuLoad = ($cpu | Where-Object { $null -ne $_.LoadPercentage } | Measure-Object LoadPercentage -Average).Average
    cpuClockMHz = $cpu[0].CurrentClockSpeed
    gpuLoad = $gpuLoad
    os = $os
    volumes = $volumes
    temperatures = $thermal
} | ConvertTo-Json -Compress -Depth 4
