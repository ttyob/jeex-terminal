package agent

import (
	"strings"

	"github.com/ttyob/jeex-terminal/internal/terminal"
	"golang.org/x/crypto/ssh"
)

const windowsProbeScript = `[Console]::OutputEncoding=[System.Text.Encoding]::UTF8
$tab=[char]9
[Console]::WriteLine("system" + $tab + "Windows")
[Console]::WriteLine("arch" + $tab + $env:PROCESSOR_ARCHITECTURE)
[Console]::WriteLine("kernel" + $tab + [System.Environment]::OSVersion.VersionString)
[Console]::WriteLine("hostname" + $tab + $env:COMPUTERNAME)`

const windowsSnapshotScript = `$ErrorActionPreference='Stop'
[Console]::OutputEncoding=[System.Text.Encoding]::UTF8
$tab=[char]9
$culture=[Globalization.CultureInfo]::InvariantCulture
$os=Get-CimInstance Win32_OperatingSystem
$uptime=[uint64]((Get-Date)-$os.LastBootUpTime).TotalSeconds
$loadPercent=0.0
try { $loadPercent=[double](Get-CimInstance Win32_Processor | Measure-Object -Property LoadPercentage -Average).Average } catch {}
$load=([double]$loadPercent/100.0).ToString('0.00',$culture)
$memoryTotal=[uint64]$os.TotalVisibleMemorySize
$memoryFree=[uint64]$os.FreePhysicalMemory
$diskTotal=0
$diskFree=0
try {
  $disk=Get-CimInstance Win32_LogicalDisk -Filter "DeviceID='$env:SystemDrive'"
  if ($disk) { $diskTotal=[uint64]($disk.Size/1KB); $diskFree=[uint64]($disk.FreeSpace/1KB) }
} catch {}
$diskUsed=$diskTotal-$diskFree
[Console]::WriteLine("hostname" + $tab + $env:COMPUTERNAME)
[Console]::WriteLine("system" + $tab + "Windows")
[Console]::WriteLine("arch" + $tab + $env:PROCESSOR_ARCHITECTURE)
[Console]::WriteLine("kernel" + $tab + $os.Version)
[Console]::WriteLine("uptime" + $tab + $uptime)
[Console]::WriteLine("load" + $tab + $load + $tab + $load + $tab + $load)
[Console]::WriteLine("memory" + $tab + $memoryTotal + $tab + $memoryFree)
[Console]::WriteLine("disk" + $tab + $diskTotal + $tab + $diskUsed + $tab + $diskFree)`

const windowsProcessesScript = `[Console]::OutputEncoding=[System.Text.Encoding]::UTF8
$tab=[char]9
$owners=@{}
try {
  Get-Process -IncludeUserName -ErrorAction Stop | ForEach-Object {
    if ($_.UserName) { $owners[[int]$_.Id] = $_.UserName }
  }
} catch {}
Get-CimInstance Win32_Process | Sort-Object WorkingSetSize -Descending | Select-Object -First 2000 | ForEach-Object {
  $owner=$owners[[int]$_.ProcessId]
  if (-not $owner) { $owner='?' }
  $command=$_.CommandLine
  if ([string]::IsNullOrWhiteSpace($command)) { $command=$_.Name }
  $command=($command -replace '[\r\n\t]+',' ')
  $memory=[uint64]([math]::Round([double]$_.WorkingSetSize/1KB))
  [Console]::WriteLine([string]$_.ProcessId + $tab + $owner + $tab + 'running' + $tab + [string]$memory + $tab + $command)
}`

// powerShellCommand uses an encoded UTF-16LE script so arbitrary quotes,
// newlines and non-ASCII paths survive Win32-OpenSSH's configured default shell.
func powerShellCommand(script string) string {
	return terminal.PowerShellEncodedCommand(script)
}

func isWindowsSSHHost(client *ssh.Client, platform string) bool {
	return strings.EqualFold(strings.TrimSpace(platform), "windows") ||
		strings.Contains(strings.ToLower(string(client.ServerVersion())), "windows")
}

func powerShellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}
