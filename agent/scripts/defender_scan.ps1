$start = Get-Date
$type = if ($env:PCM_type -eq 'full') { 'FullScan' } else { 'QuickScan' }
$mp = Get-MpComputerStatus -ErrorAction SilentlyContinue
if (-not $mp -or -not $mp.AntivirusEnabled) {
  $other = @(Get-CimInstance -Namespace root/SecurityCenter2 -ClassName AntiVirusProduct -ErrorAction SilentlyContinue | Where-Object { $_.displayName -notmatch 'Defender' } | ForEach-Object { $_.displayName } | Sort-Object -Unique)
  if ($other.Count) { throw "Microsoft Defender is switched off because $($other -join ' and ') protects this PC. Start a scan in that program instead." }
  throw 'Microsoft Defender is switched off, so it cannot scan. Turn it on in Windows Security first.'
}
$note = ''
Say 'Updating the malware definitions...'
try { Update-MpSignature -ErrorAction Stop } catch { $note = 'The definitions could not be updated first, so the newest malware can be missed.'; Say $note }
Say "Scanning ($(if ($type -eq 'FullScan') { 'full: an hour or more' } else { 'quick: a few minutes' }))..."
Start-MpScan -ScanType $type -ErrorAction Stop
$found = @(Get-MpThreatDetection -ErrorAction SilentlyContinue | Where-Object { $_.InitialDetectionTime -ge $start.AddMinutes(-1) })
$names = @{}; foreach ($t in @(Get-MpThreat -ErrorAction SilentlyContinue)) { $names["$($t.ThreatID)"] = $t.ThreatName }
$verdict = if ($found.Count) { "$($found.Count) threat$(if ($found.Count -ne 1) { 's' }) found" } else { 'No malware found' }
Out-Result @{ scanType = $type; minutes = [math]::Round(((Get-Date) - $start).TotalMinutes, 1); verdict = $verdict; note = $note; detections = @($found | ForEach-Object {
  @{ name = $names["$($_.ThreatID)"]; action = "$($_.ThreatStatusID)"; resources = ($_.Resources -join ' ; ') } }) }
