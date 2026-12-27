# SPDX-License-Identifier: AGPL-3.0-only
$warnings = [Collections.Generic.List[string]]::new()
function Read-Inventory([string]$Class, [string[]]$Fields, [string]$Filter, [string]$Namespace = 'root/cimv2') {
    try {
        $query = @{ ClassName = $Class; Namespace = $Namespace; OperationTimeoutSec = 4; ErrorAction = 'Stop' }
        if ($Filter) { $query.Filter = $Filter }
        Get-CimInstance @query | Select-Object -Property $Fields
    } catch { $warnings.Add($Class) }
}

$system = Read-Inventory Win32_ComputerSystem Manufacturer, Model, Name, TotalPhysicalMemory
$os = Read-Inventory Win32_OperatingSystem Caption, Version, BuildNumber, OSArchitecture, TotalVisibleMemorySize, FreePhysicalMemory, LastBootUpTime, InstallDate
$cpu = @(Read-Inventory Win32_Processor Name, Manufacturer, NumberOfCores, NumberOfLogicalProcessors, MaxClockSpeed, CurrentClockSpeed, LoadPercentage, DeviceID, SocketDesignation, CurrentVoltage, ExtClock, L2CacheSize, L3CacheSize)
$cpuRegistry = Get-ItemProperty 'HKLM:\HARDWARE\DESCRIPTION\System\CentralProcessor\0' -ErrorAction SilentlyContinue
$bios = Read-Inventory Win32_BIOS Manufacturer, SMBIOSBIOSVersion, ReleaseDate, SMBIOSMajorVersion, SMBIOSMinorVersion
$board = @(Read-Inventory Win32_BaseBoard Manufacturer, Product, Version, SerialNumber)
$chipset = @(Read-Inventory Win32_PnPEntity Name "PNPClass='System' AND (Name LIKE '%SMBus%' OR Name LIKE '%LPC Controller%' OR Name LIKE '%Chipset%')")
$memory = @(Read-Inventory Win32_PhysicalMemory Manufacturer, PartNumber, Capacity, Speed, ConfiguredClockSpeed, ConfiguredVoltage, SMBIOSMemoryType, DeviceLocator)
$memoryArrays = @(Read-Inventory Win32_PhysicalMemoryArray MemoryDevices, MaxCapacity, MaxCapacityEx 'Use=3')
$drives = @(Read-Inventory Win32_DiskDrive Index, Model, Manufacturer, Size, InterfaceType, MediaType, FirmwareRevision, SerialNumber, Partitions, Status)
$storage = @(Read-Inventory MSFT_Disk Number, BusType, HealthStatus, SerialNumber, IsSystem '' 'root/Microsoft/Windows/Storage')
$physicalStorage = @(Read-Inventory MSFT_PhysicalDisk MediaType, SerialNumber '' 'root/Microsoft/Windows/Storage')
$partitions = @(Read-Inventory MSFT_Partition DiskNumber, DriveLetter '' 'root/Microsoft/Windows/Storage')
$volumes = @(Read-Inventory Win32_LogicalDisk DeviceID, VolumeName, Size, FreeSpace, FileSystem 'DriveType=3')
$network = @(Read-Inventory Win32_NetworkAdapter Index, Name, Manufacturer, NetConnectionID, AdapterType, MACAddress, Speed, NetConnectionStatus, PhysicalAdapter 'PhysicalAdapter=True')
$networkConfig = @(Read-Inventory Win32_NetworkAdapterConfiguration Index, IPAddress)
$networkMedium = @(Read-Inventory MSFT_NetAdapter InterfaceDescription, NdisPhysicalMedium '' 'root/StandardCimv2')
$graphics = @(Read-Inventory Win32_VideoController Name, DriverVersion, VideoProcessor, AdapterCompatibility, PNPDeviceID, CurrentHorizontalResolution, CurrentVerticalResolution, CurrentRefreshRate, CurrentBitsPerPixel, VideoModeDescription)
$sound = @(Read-Inventory Win32_SoundDevice Name, Manufacturer, Status)
$monitors = @(Read-Inventory WmiMonitorID UserFriendlyName, InstanceName, Active '' 'root/wmi' | ForEach-Object {
    $name = [Text.Encoding]::ASCII.GetString([byte[]]@($_.UserFriendlyName | Where-Object { $_ -ne 0 }))
    @{ Name = $name; InstanceName = $_.InstanceName; Active = $_.Active }
})
$camera = @(Read-Inventory Win32_PnPEntity Name, Status, PNPDeviceID "PNPClass='Camera'")

$firmwareType = (Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control' -ErrorAction SilentlyContinue).PEFirmwareType
$firmware = switch ($firmwareType) {
    1 { 'Legacy BIOS' }
    2 { 'UEFI' }
}
$secureBoot = (Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\SecureBoot\State' -ErrorAction SilentlyContinue).UEFISecureBootEnabled
if ($null -ne $secureBoot -and !$firmware) { $firmware = 'UEFI' }
$firmwareEvidence = if ($firmwareType -in 1,2) { 'PEFirmwareType' } elseif ($null -ne $secureBoot) { 'UEFI Secure Boot' }
$uefiCertificate = $null
if ($firmware -eq 'UEFI') {
    try {
        $database = Get-SecureBootUEFI -Name db -ErrorAction Stop
        if ($database.Bytes.Count -gt 0) { $uefiCertificate = $true }
    } catch {}
}
if ($os) {
    foreach ($field in @('LastBootUpTime', 'InstallDate')) {
        if ($os.$field -is [datetime]) { $os.$field = $os.$field.ToString('o') }
    }
}
if ($bios.ReleaseDate -is [datetime]) { $bios.ReleaseDate = $bios.ReleaseDate.ToString('o') }
$sample = Read-Inventory Win32_PerfFormattedData_PerfOS_Processor PercentProcessorTime "Name='_Total'"
$cpuLoad = $sample.PercentProcessorTime
if ($null -eq $cpuLoad) {
    $cpuLoad = ($cpu | Where-Object { $null -ne $_.LoadPercentage } | Measure-Object LoadPercentage -Average).Average
}
$gpuEngines = @(Read-Inventory Win32_PerfFormattedData_GPUPerformanceCounters_GPUEngine Name, UtilizationPercentage)
$gpuLoad = $null
if ($gpuEngines.Count) {
    $busy = $gpuEngines | Where-Object UtilizationPercentage -gt 0 | Group-Object { $_.Name -replace '^pid_\d+_', '' } |
        ForEach-Object { ($_.Group | Measure-Object UtilizationPercentage -Sum).Sum }
    $gpuLoad = [Math]::Min(100, [double]($busy | Measure-Object -Maximum).Maximum)
}

$temperatures = @(Read-Inventory MSAcpi_ThermalZoneTemperature InstanceName, CurrentTemperature '' 'root/wmi' |
    Where-Object { $_.CurrentTemperature -ge 2732 -and $_.CurrentTemperature -le 4232 } |
    ForEach-Object { @{ Name = $_.InstanceName; Celsius = [Math]::Round($_.CurrentTemperature / 10 - 273.15, 1) } })

[ordered]@{
    computer = $system
    os = $os
    firmware = $firmware
    secureBoot = $secureBoot
    uefiCertificate = $uefiCertificate
    firmwareEvidence = $firmwareEvidence
    cpu = $cpu
    cpuIdentity = $cpuRegistry.Identifier
    bios = $bios
    boards = $board
    chipset = $chipset
    memory = $memory
    memoryArrays = $memoryArrays
    drives = $drives
    storage = $storage
    physicalStorage = $physicalStorage
    partitions = $partitions
    volumes = $volumes
    network = $network
    networkConfig = $networkConfig
    networkMedium = $networkMedium
    graphics = $graphics
    sound = $sound
    monitors = $monitors
    cameras = $camera
    cpuLoad = $cpuLoad
    gpuLoad = $gpuLoad
    temperatures = $temperatures
    warnings = @($warnings.ToArray())
} | ConvertTo-Json -Compress -Depth 6
