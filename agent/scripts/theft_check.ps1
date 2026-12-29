# Looks for things that could steal data. Read-only. Findings say where something is and why it
# matters, never what a command or file contains: results can go into a report or to an AI.
$items = New-Object System.Collections.ArrayList
$checked = @(); $failed = @()
function Add-Finding($severity, $title, $detail) {
  $d = ("$detail" -replace '\s+', ' ').Trim(); if ($d.Length -gt 600) { $d = $d.Substring(0, 600) + '...' }
  [void]$items.Add([ordered]@{ severity = $severity; title = $title; detail = $d })
}
function Check($name, [scriptblock]$sb) {
  Say "Checking: $name"
  try { & $sb; $script:checked += $name } catch { $script:failed += $name; Say "$name couldn't be checked: $($_.Exception.Message)" }
}
$PSDefaultParameterValues['Get-CimInstance:OperationTimeoutSec'] = 30
$users = @(Get-ChildItem "$env:SystemDrive\Users" -Directory -Force -ErrorAction SilentlyContinue | Where-Object { $_.Name -notin 'Public', 'Default', 'Default User', 'All Users' -and -not ($_.Attributes -band [IO.FileAttributes]::ReparsePoint) })
# The registry of everyone who is signed in.
$hives = @(Get-ChildItem Registry::HKEY_USERS -ErrorAction SilentlyContinue | Where-Object { $_.PSChildName -match '^S-1-(5-21|12-1)-[\d-]+$' } | ForEach-Object { "Registry::HKEY_USERS\$($_.PSChildName)" })

$TempRe = '(?i)\\(Temp|Tmp|Downloads|Users\\Public|PerfLogs|\$Recycle\.Bin)\\'
$UserRe = '(?i)\\(AppData|ProgramData)\\'
$ExtRe = 'exe|com|scr|bat|cmd|ps1|vbs|vbe|js|jse|wsf|hta|dll'

# Why a command that runs by itself looks like malware, or $null.
function Get-BadCommand($cmd) {
  $c = "$cmd"
  if ($c -match '(?i)(powershell|pwsh)(\.exe)?["'']?\s.*\s-e(c|nc|ncodedcommand)?\s+["'']?[A-Za-z0-9+/=]{40,}') { return 'runs PowerShell code that has been scrambled so nobody can read it' }
  if ($c -match '(?i)(downloadstring|downloadfile|invoke-webrequest|\biwr\b|\birm\b|invoke-restmethod).*(\biex\b|invoke-expression|start-process)|(\biex\b|invoke-expression).*(downloadstring|\biwr\b|\birm\b|invoke-webrequest|invoke-restmethod)') { return 'downloads code from the internet and runs it straight away' }
  if ($c -match '(?i)\bmshta(\.exe)?["'']?\s+.*(https?:|javascript:|vbscript:)') { return 'opens a web page as a program (mshta)' }
  if ($c -match '(?i)\bregsvr32(\.exe)?\b.*(scrobj|/i:https?:)|\brundll32(\.exe)?\b.*javascript:') { return 'uses a Windows tool to run code from elsewhere' }
  if ($c -match '(?i)\bcertutil(\.exe)?\b.*-urlcache|\bbitsadmin(\.exe)?\b.*/transfer') { return 'uses a Windows tool to download files' }
  if ($c -match "(?i)\b[wc]script(\.exe)?[`"']?\s+.*(\\AppData\\|\\Temp\\|\\ProgramData\\|\\Users\\Public\\).*\.(vbs|vbe|js|jse|wsf)") { return 'runs a script from a folder malware often uses' }
  return $null
}
function Get-CommandPath($cmd) {
  $c = [Environment]::ExpandEnvironmentVariables("$cmd").Trim()
  if ($c -match '^"([^"]+)"') { return $Matches[1] }
  if ($c -match "^(.+?\.($ExtRe))(\s|,|$)") { return $Matches[1] }
  return ($c -split '\s')[0]
}
# Turbo Button isn't signed and often runs from a USB stick or Downloads: it must not flag itself.
$parent = (Get-CimInstance Win32_Process -Filter "ProcessId=$PID").ParentProcessId
$own = "$((Get-CimInstance Win32_Process -Filter "ProcessId=$parent").ExecutablePath)"
$sigs = @{}
function Test-Signed($path) {
  if (-not $sigs.ContainsKey($path)) { $sigs[$path] = "$((Get-AuthenticodeSignature -LiteralPath $path -ErrorAction SilentlyContinue).Status)" -eq 'Valid' }
  $sigs[$path]
}
# One thing that starts by itself: judge its command line, then where its program lives.
function Test-Autorun($what, $cmd) {
  $why = Get-BadCommand $cmd
  if ($why) { Add-Finding 'critical' 'Suspicious command that runs by itself' "$what $why."; return }
  $path = Get-CommandPath $cmd
  if (-not $path -or $path -eq $own -or $path -like "$env:ProgramData\TurboButton\*" -or $path -notmatch '^[A-Za-z]:\\' -or -not (Test-Path -LiteralPath $path -PathType Leaf)) { return }
  if ($path -match $TempRe -and -not (Test-Signed $path)) { Add-Finding 'critical' 'Unsigned program starts from a temporary folder' "$what starts $path. Real programs are rarely installed there; malware often is." }
  elseif ($path -match $UserRe -and -not (Test-Signed $path)) { Add-Finding 'warn' 'Unsigned program starts by itself' "$what starts $path. Nobody has signed it, so check what it is." }
}

$SpyRe = '(?i)(key ?logger|spyrix|refog|ardamax|mspy|flexispy|kidlogger|hoverwatch|ikeymonitor|spyagent|spytech|realtime-?spy|wolfeye|revealer)'
$MonitorRe = '(?i)(teramind|activtrak|veriato|interguard|staffcop|kickidler|hubstaff|time ?doctor|desktime|webwatcher|qustodio|net ?nanny)'
$RemoteRe = '(?i)^(anydesk|teamviewer|rustdesk|screenconnect|connectwise ?control|splashtop|logmein|ultraviewer|supremo|ammyy|radmin|remote ?utilities|rutserv|dwagent|dwservice|mesh ?agent|atera|ninjarmm|action1|netsupport|client32|aeroadmin|getscreen|hoptodesk|parsec|tightvnc|ultravnc|realvnc|vnc ?server|winvnc|tvnserver|chrome remote desktop|ngrok|zoho ?assist|simplehelp|level|syncro|gotoassist)'

Check 'Running programs' {
  $remoteBy = @{}
  foreach ($t in @(Get-NetTCPConnection -State Established -ErrorAction SilentlyContinue)) {
    if ($t.RemoteAddress -notmatch '^(127\.|::1|10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.|169\.254\.|fe80|fd)') { $remoteBy[[int]$t.OwningProcess] = $t.RemoteAddress }
  }
  $sysNames = 'svchost', 'lsass', 'csrss', 'winlogon', 'services', 'smss', 'wininit', 'spoolsv', 'taskhostw', 'dllhost', 'conhost', 'runtimebroker'
  $seen = @{}
  foreach ($p in @(Get-CimInstance Win32_Process)) {
    $path = "$($p.ExecutablePath)"; $base = [IO.Path]::GetFileNameWithoutExtension("$($p.Name)")
    if ([int]$p.ProcessId -eq $PID -or ($path -and $path -eq $own)) { continue }
    $key = "$base|$path"; if ($path -and $seen[$key]) { continue }; $seen[$key] = 1
    $net = if ($remoteBy.ContainsKey([int]$p.ProcessId)) { " It's connected to $($remoteBy[[int]$p.ProcessId]) right now." } else { '' }
    if ($path -and $sysNames -contains $base.ToLower() -and $path -notmatch '(?i)^[A-Z]:\\Windows\\(System32|SysWOW64|WinSxS)\\') { Add-Finding 'critical' 'Program pretending to be part of Windows' "$($p.Name) (process $($p.ProcessId)) runs from $path, not from the Windows folder.$net" }
    elseif ($path -match $TempRe -and -not (Test-Signed $path)) { Add-Finding 'critical' 'Unsigned program running from a temporary folder' "$($p.Name) (process $($p.ProcessId)) runs from $path.$net" }
    elseif ($path -match $UserRe -and $net -and -not (Test-Signed $path)) { Add-Finding 'warn' 'Unsigned program talking to the internet' "$($p.Name) (process $($p.ProcessId)) runs from $path.$net Check what it is." }
    $why = Get-BadCommand $p.CommandLine
    if ($why) { Add-Finding 'critical' 'Suspicious command running now' "$($p.Name) (process $($p.ProcessId)) $why.$net" }
  }
}

Check 'Things that start by themselves' {
  $runKeys = @('HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Run', 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\RunOnce', 'HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Run', 'HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\RunOnce') +
    @($hives | ForEach-Object { "$_\SOFTWARE\Microsoft\Windows\CurrentVersion\Run"; "$_\SOFTWARE\Microsoft\Windows\CurrentVersion\RunOnce" })
  foreach ($k in $runKeys) {
    if (-not (Test-Path $k)) { continue }
    $key = Get-Item $k
    foreach ($n in $key.GetValueNames()) { Test-Autorun "Startup entry `"$n`"" $key.GetValue($n) }
  }
  $wsh = New-Object -ComObject WScript.Shell
  $dirs = @("$env:ProgramData\Microsoft\Windows\Start Menu\Programs\StartUp") + @($users | ForEach-Object { "$($_.FullName)\AppData\Roaming\Microsoft\Windows\Start Menu\Programs\Startup" })
  foreach ($f in @(Get-ChildItem -LiteralPath $dirs -File -Force -ErrorAction SilentlyContinue | Where-Object { $_.Name -ne 'desktop.ini' })) {
    if ($f.Extension -eq '.lnk') { $s = $wsh.CreateShortcut($f.FullName); Test-Autorun "Startup shortcut `"$($f.BaseName)`"" "`"$($s.TargetPath)`" $($s.Arguments)" }
    elseif ($f.Extension -match "^\.($ExtRe)$" -and -not (Test-Signed $f.FullName)) { Add-Finding 'warn' 'Unsigned program starts by itself' "$($f.FullName) sits in the Startup folder. Check what it is." }
  }
  foreach ($t in @(Get-ScheduledTask -ErrorAction SilentlyContinue | Where-Object { "$($_.State)" -ne 'Disabled' })) {
    foreach ($a in @($t.Actions | Where-Object { $_.Execute })) { Test-Autorun "Scheduled task `"$($t.TaskPath)$($t.TaskName)`"" "`"$("$($a.Execute)".Trim('"'))`" $($a.Arguments)" }
  }
  foreach ($s in @(Get-CimInstance Win32_Service | Where-Object { $_.StartMode -ne 'Disabled' -and $_.PathName })) { Test-Autorun "Service `"$($s.DisplayName)`"" $s.PathName }
}

Check 'Hidden start-up hooks' {
  foreach ($c in @(Get-CimInstance -Namespace root/subscription -ClassName CommandLineEventConsumer -ErrorAction SilentlyContinue) + @(Get-CimInstance -Namespace root/subscription -ClassName ActiveScriptEventConsumer -ErrorAction SilentlyContinue)) {
    if (-not $c -or $c.Name -eq 'BVTConsumer') { continue }
    $why = Get-BadCommand "$($c.CommandLineTemplate) $($c.ScriptText)"
    Add-Finding $(if ($why) { 'critical' } else { 'warn' }) 'Hidden command that Windows runs on an event' "WMI entry `"$($c.Name)`"$(if ($why) { " $why" }). Few normal programs use this; malware does, because nothing in Windows shows it."
  }
  $ifeo = 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Image File Execution Options'
  foreach ($k in @(Get-ChildItem $ifeo -ErrorAction SilentlyContinue)) {
    $d = $k.GetValue('Debugger')
    if ($d) { Add-Finding $(if ($k.PSChildName -match '^(sethc|utilman|osk|narrator|magnify|displayswitch|msmpeng|mbam|taskmgr|regedit|msconfig)') { 'critical' } else { 'warn' }) 'One program is swapped for another' "Opening $($k.PSChildName) starts $(Get-CommandPath $d) instead. On the login screen's tools this is a back door." }
  }
  $wl = Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Winlogon' -ErrorAction SilentlyContinue
  if ($wl.Shell -and $wl.Shell -notmatch '^(?i)(C:\\Windows\\)?explorer\.exe$') { Add-Finding 'critical' 'Extra program starts at every login' 'The Winlogon Shell setting is not the normal explorer.exe.' }
  if ($wl.Userinit -and $wl.Userinit -notmatch '(?i)^("?[A-Z]:\\Windows\\system32\\|)userinit\.exe"?\s*,?\s*$') { Add-Finding 'critical' 'Extra program starts at every login' 'The Winlogon Userinit setting starts something besides userinit.exe.' }
  foreach ($k in 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Windows', 'HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows NT\CurrentVersion\Windows') {
    $w = Get-ItemProperty $k -ErrorAction SilentlyContinue
    if ($w.LoadAppInit_DLLs -eq 1 -and "$($w.AppInit_DLLs)".Trim()) { Add-Finding 'critical' 'A library is forced into every program' "AppInit_DLLs loads $($w.AppInit_DLLs). It can read what other programs do." }
  }
}

Check 'Logins and passwords' {
  $lsa = Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\Lsa' -ErrorAction SilentlyContinue
  $odd = @($lsa.'Notification Packages' | Where-Object { $_ -and $_ -notin 'scecli', 'rassfm', 'kdcsvc' })
  if ($odd.Count) { Add-Finding 'warn' 'A program is told every new password' "Windows passes changed passwords to: $($odd -join ', '). Some company tools do this, and password stealers too." }
  if ((Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\SecurityProviders\WDigest' -ErrorAction SilentlyContinue).UseLogonCredential -eq 1) { Add-Finding 'warn' 'Passwords are kept readable in memory' 'The WDigest setting UseLogonCredential is on. It is off by default, and attackers turn it on to collect passwords.' }
  if ((Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Winlogon' -ErrorAction SilentlyContinue).DefaultPassword) { Add-Finding 'warn' 'Login password stored unprotected' 'Automatic login is set up with the password in plain text in the registry. Any program can read it.' }
  # "Press Win+R and paste this": fake CAPTCHA pages get people to run a password stealer this way.
  foreach ($h in $hives) {
    $k = Get-Item "$h\SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer\RunMRU" -ErrorAction SilentlyContinue
    if (-not $k) { continue }
    foreach ($n in $k.GetValueNames()) {
      $v = "$($k.GetValue($n))"
      if ($n -ne 'MRUList' -and ((Get-BadCommand $v) -or $v -match '(?i)\b(powershell|pwsh|mshta|cmd|curl|msiexec)\b.*https?:')) {
        Add-Finding 'critical' 'The user was probably tricked into running malware' 'A command that downloads code was typed or pasted into the Run box (Win+R). Fake "prove you are human" pages do this to steal passwords. Change the passwords from another device and sign out everywhere.'
        break
      }
    }
  }
}

Check 'Defender exceptions' {
  $mp = Get-MpPreference -ErrorAction SilentlyContinue
  $ex = @(@($mp.ExclusionPath) + @($mp.ExclusionProcess) + @($mp.ExclusionExtension) | Where-Object { $_ -and "$_" -notmatch '^N/A' })
  if ($ex.Count) {
    $wide = @($ex | Where-Object { $_ -match '(?i)^([A-Z]:\\?|\*|\.?(exe|dll|ps1)|[A-Z]:\\(Users|Windows|ProgramData)(\\[^\\]+)?\\?|.*\\(AppData|Temp|Downloads).*)$' })
    Add-Finding $(if ($wide.Count) { 'critical' } else { 'warn' }) 'Defender is told to ignore some places' "Not scanned: $(@($ex | Select-Object -First 10) -join ', ')$(if ($ex.Count -gt 10) { " and $($ex.Count - 10) more" }). Malware adds these to hide. Remove any the customer didn't set, in Windows Security."
  }
}

Check 'Monitoring and remote access' {
  $names = @(Get-UninstallEntries | ForEach-Object { "$($_.DisplayName)" }) + @(Get-Process | ForEach-Object { $_.ProcessName }) + @(Get-Service -ErrorAction SilentlyContinue | Where-Object { "$($_.Status)" -eq 'Running' } | ForEach-Object { $_.DisplayName })
  $names = @($names | Where-Object { $_ } | Sort-Object -Unique)
  $talk = 'If the customer did not install it, talk to them in private before removing it: the person watching may notice.'
  $spy = @($names | Where-Object { $_ -match $SpyRe }); if ($spy.Count) { Add-Finding 'critical' 'Spying software found' "$($spy -join ', '). It can record what is typed and shown on the screen. $talk" }
  $mon = @($names | Where-Object { $_ -match $MonitorRe }); if ($mon.Count) { Add-Finding 'warn' 'Monitoring software found' "$($mon -join ', '). An employer or parent may have installed it. $talk" }
  $rem = @($names | Where-Object { $_ -match $RemoteRe }); if ($rem.Count) { Add-Finding 'warn' 'Remote-access software found' "$($rem -join ', '). It lets someone see or control this PC. Scammers often leave it behind, so check the customer uses it." }
  if ((Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\Terminal Server' -ErrorAction SilentlyContinue).fDenyTSConnections -eq 0) { Add-Finding 'info' 'Remote Desktop is on' 'Anyone with an account name and password can log in over the network. Turn it off if nobody uses it.' }
  $open = @(Get-SmbShare -ErrorAction SilentlyContinue | Where-Object { -not $_.Special -and $_.Path } | Where-Object { @(Get-SmbShareAccess -Name $_.Name -ErrorAction SilentlyContinue | Where-Object { "$($_.AccessControlType)" -eq 'Allow' -and ((New-Object Security.Principal.NTAccount $_.AccountName).Translate([Security.Principal.SecurityIdentifier]).Value -in 'S-1-1-0', 'S-1-5-7') }).Count })
  if ($open.Count) { Add-Finding 'warn' 'Folders shared with everyone' "$(@($open | ForEach-Object { $_.Path }) -join ', '). Others on the network may be able to open them." }
}

Check 'Browser extensions' {
  $can = [ordered]@{ debugger = 'control the browser'; cookies = 'copy logins (cookies)'; webRequest = 'watch traffic'; clipboardRead = 'read the clipboard'; desktopCapture = 'record the screen'; history = 'read the history'; proxy = 'redirect traffic'; nativeMessaging = 'talk to programs on the PC' }
  $all = '^(<all_urls>|(\*|https?)://\*/.*)$'
  $script:wide = @()
  function Read-Extension($dir, $where, $outside) {
    $f = Join-Path $dir 'manifest.json'
    if (-not (Test-Path -LiteralPath $f)) { return }
    try { $m = Get-Content -LiteralPath $f -Raw -Encoding UTF8 -ErrorAction Stop | ConvertFrom-Json } catch { return }
    if ($m.theme) { return }
    $name = "$($m.name)"
    if ($name -match '^__MSG_(.+)__$') {
      $key = $Matches[1]
      foreach ($loc in @($m.default_locale, 'en', 'en_US') | Where-Object { $_ }) {
        try { $x = (Get-Content -LiteralPath (Join-Path $dir "_locales\$loc\messages.json") -Raw -Encoding UTF8 -ErrorAction Stop | ConvertFrom-Json).PSObject.Properties | Where-Object { $_.Name -ieq $key } | Select-Object -First 1; if ($x) { $name = $x.Value.message; break } } catch {}
      }
    }
    $perms = @(@($m.permissions) + @($m.host_permissions) + @($m.content_scripts | ForEach-Object { $_.matches }) | Where-Object { $_ -is [string] })
    if (-not $outside -and "$($m.update_url)" -notmatch '^https://([a-z0-9-]+\.)*(google\.com|googleapis\.com|microsoft\.com|opera\.com|vivaldi\.com|brave\.com)/') { $outside = "didn't come from the browser's store" }
    Write-Extension $name $where $perms $outside
  }
  function Write-Extension($name, $where, $perms, $outside) {
    $sites = [bool]@($perms | Where-Object { $_ -match $all }).Count
    $does = @($can.Keys | Where-Object { $perms -contains $_ } | ForEach-Object { $can[$_] }); if ($sites) { $does += 'read and change every website' }
    if ($outside) { Add-Finding $(if ($does.Count) { 'warn' } else { 'info' }) 'Browser extension from outside the store' "$name ($where) $outside. It can: $(if ($does.Count) { $does -join ', ' } else { 'do little' })." }
    elseif ($sites -and $script:wide -notcontains "$name ($where)") { $script:wide += "$name ($where)" }
  }
  $roots = [ordered]@{ Chrome = 'Local\Google\Chrome\User Data'; Edge = 'Local\Microsoft\Edge\User Data'; Brave = 'Local\BraveSoftware\Brave-Browser\User Data'; Vivaldi = 'Local\Vivaldi\User Data' }
  foreach ($u in $users) {
    foreach ($b in $roots.Keys) {
      foreach ($prof in @(Get-ChildItem (Join-Path $u.FullName "AppData\$($roots[$b])") -Directory -ErrorAction SilentlyContinue | Where-Object { Test-Path -LiteralPath (Join-Path $_.FullName 'Preferences') })) {
        $where = "$b, $($u.Name)"
        foreach ($e in @(Get-ChildItem -LiteralPath (Join-Path $prof.FullName 'Extensions') -Directory -ErrorAction SilentlyContinue)) {
          $v = @(Get-ChildItem -LiteralPath $e.FullName -Directory -ErrorAction SilentlyContinue | Sort-Object LastWriteTime -Descending)[0]
          if ($v) { Read-Extension $v.FullName $where $null }
        }
        foreach ($pf in 'Preferences', 'Secure Preferences') {
          try { $j = Get-Content -LiteralPath (Join-Path $prof.FullName $pf) -Raw -Encoding UTF8 -ErrorAction Stop | ConvertFrom-Json } catch { continue }
          foreach ($x in @($j.extensions.settings.PSObject.Properties | Where-Object { $_.Value.location -in 4, 8 -and "$($_.Value.path)" -match '^[A-Za-z]:\\' })) { Read-Extension $x.Value.path $where "is loaded from the folder $($x.Value.path)" }
        }
      }
    }
    foreach ($prof in @(Get-ChildItem (Join-Path $u.FullName 'AppData\Roaming\Mozilla\Firefox\Profiles') -Directory -ErrorAction SilentlyContinue)) {
      try { $j = Get-Content -LiteralPath (Join-Path $prof.FullName 'extensions.json') -Raw -Encoding UTF8 -ErrorAction Stop | ConvertFrom-Json } catch { continue }
      foreach ($a in @($j.addons | Where-Object { $_.location -eq 'app-profile' -and $_.type -eq 'extension' -and $_.active })) {
        Write-Extension $a.defaultLocale.name "Firefox, $($u.Name)" @(@($a.userPermissions.permissions) + @($a.userPermissions.origins)) $(if ($null -ne $a.signedState -and $a.signedState -lt 1) { "isn't signed by Mozilla" })
      }
    }
  }
  if ($script:wide.Count) { Add-Finding 'info' 'Extensions that can read every website' "$(@($script:wide | Select-Object -First 15) -join ', ')$(if ($script:wide.Count -gt 15) { " and $($script:wide.Count - 15) more" }). Ad blockers and password managers need this. Remove any the customer doesn't know." }
}

Check 'Added certificates' {
  # Windows ships or downloads the ones in AuthRoot. What is only in Root was added on this PC, or is Microsoft's own.
  $known = @{}; foreach ($c in @(Get-ChildItem Cert:\LocalMachine\AuthRoot -ErrorAction SilentlyContinue)) { $known[$c.Thumbprint] = 1 }
  # Some PCs hold public ones in Root too, so also look in the list of trusted certificates that Windows keeps up to date.
  $ctl = (Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\SystemCertificates\AuthRoot\AutoUpdate' -ErrorAction SilentlyContinue).EncodedCtl
  $list = if ($ctl) { [BitConverter]::ToString($ctl).Replace('-', '') } else { '' }
  # Microsoft's own that aren't on that list: its test certificates and one for old phones. Going by the name alone would let
  # malware hide by calling its certificate "Microsoft", so the name only counts when the list is missing.
  foreach ($t in 'F8DB7E1C16F1FFD4AAAD4AAD8DFF0F2445184AEB', '6CA22E5501CC80885FF281DD8B3338E89398EE18', 'A4B37F4F6DE956922273D5CB8E7E0AAFB7033B90', '8A334AA8052DD244A647306A76B8178FA215F344', '92B46C76E13054E104F230517E6E504D43AB10B5') { $known[$t] = 1 }
  $added = @(@(Get-ChildItem Cert:\LocalMachine\Root -ErrorAction Stop) + @(Get-ChildItem Cert:\CurrentUser\Root -ErrorAction SilentlyContinue) | Where-Object { -not $known[$_.Thumbprint] -and -not $list.Contains("0414$($_.Thumbprint)") -and $_.NotAfter -gt (Get-Date) -and ($list -or $_.Subject -notmatch '(?i)(O=Microsoft|CN=Microsoft|DC=microsoft|Microsoft Corp|Symantec Enterprise Mobile Root for Microsoft|Thawte Timestamping)') } | Sort-Object Thumbprint -Unique)
  $names = @($added | ForEach-Object { if ($_.Subject -match 'CN=("[^"]+"|[^,]+)') { $Matches[1].Trim('"') } elseif ($_.Subject -match 'OU?=("[^"]+"|[^,]+)') { $Matches[1].Trim('"') } else { $_.Thumbprint } })
  if ($names.Count) { Add-Finding $(if ($names -match '(?i)(superfish|edellroot|dsdtestprovider|mitmproxy|fiddler|portswigger|charles proxy)') { 'critical' } else { 'warn' }) 'Added certificates can open encrypted traffic' "$(@($names | Select-Object -First 10) -join ', '). Whoever owns one can read secure websites opened on this PC. Companies, antivirus and developer tools add these. Check who did." }
}

Check 'Risky files' {
  $fake = @(); $lists = [ordered]@{}
  foreach ($u in $users) {
    foreach ($d in 'Desktop', 'Documents', 'Downloads') {
      foreach ($f in @(Get-ChildItem -LiteralPath (Join-Path $u.FullName $d) -File -Recurse -Depth 3 -Force -ErrorAction SilentlyContinue)) {
        if ($f.Name -match '(?i)\.(pdf|docx?|xlsx?|jpe?g|png|txt|mp4|zip)\s*\.(exe|scr|com|bat|cmd|js|jse|vbs|vbe|hta|lnk|pif|ps1)$') { $fake += $f.FullName }
        if ($f.Name -match '(?i)^(my |all )?(passwords?|passwort|logins?|credentials|seed ?phrase|recovery ?(phrase|codes?|key)|pin ?codes?|wallet)[^\\]*\.(txt|docx?|xlsx?|csv|odt|ods|rtf|md|pdf)$') { $lists[$u.Name] = 1 + $lists[$u.Name] }
      }
    }
  }
  if ($fake.Count) { Add-Finding 'critical' 'Program disguised as a document' "$(@($fake | Select-Object -First 5) -join ', '). Do not open it. Scan the PC for malware." }
  foreach ($n in $lists.Keys) { Add-Finding 'info' 'Files that look like password lists' "$($lists[$n]) file(s) in $n's Desktop, Documents or Downloads. Malware looks for these first. A password manager is safer." }
}

$sorted = @(); foreach ($s in 'critical', 'warn', 'info') { $sorted += @($items | Where-Object { $_.severity -eq $s }) }
$crit = @($items | Where-Object { $_.severity -eq 'critical' }).Count; $warn = @($items | Where-Object { $_.severity -eq 'warn' }).Count
$verdict = if ($crit) { "$crit strong sign$(if ($crit -ne 1) { 's' }) of data theft$(if ($warn) { ", $warn more to check" })" } elseif ($warn) { "$warn thing$(if ($warn -ne 1) { 's' }) to check" } else { 'No signs of data theft found' }
Out-Result @{ items = @($sorted); checked = @($checked); failed = @($failed); verdict = $verdict }
