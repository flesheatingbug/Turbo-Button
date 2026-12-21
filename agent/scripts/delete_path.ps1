# Moves one file or folder to the Recycle Bin. The agent has already refused protected paths;
# this repeats what needs the real disk: junctions, drive type and whether the bin can hold it.
$p = $env:PCM_path.TrimEnd('\')
if ($p.Length -ge 260) { throw 'The path is too long for the Recycle Bin. Delete it on the PC instead.' }
$item = Get-Item -LiteralPath $p -Force -ErrorAction SilentlyContinue
if (-not $item) { throw "Not found: $p" }
$dir = Split-Path -LiteralPath $p
while ($dir) {
  $d = Get-Item -LiteralPath $dir -Force -ErrorAction Stop
  if ($d.LinkType) { throw "$p is reached through a linked folder ($dir). Delete it on the PC instead." }
  $dir = Split-Path -LiteralPath $dir
}
$letter = $p.Substring(0, 1)
if (([IO.DriveInfo]"$letter").DriveType -ne 'Fixed') { throw "Drive ${letter}: has no Recycle Bin, so this would be permanent. Delete it on the PC instead." }

$size = [int64]0
if ($item.PSIsContainer) {
  if (-not $item.LinkType) {
    foreach ($f in @(Get-ChildItem -LiteralPath $p -Recurse -Force -File -ErrorAction SilentlyContinue)) { $size += $f.Length }
  }
} else { $size = [int64]$item.Length }

# Windows deletes for good, without asking, what doesn't fit in the bin. Refuse instead.
$bb = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\BitBucket'
$guid = $null
$vol = Get-Volume -DriveLetter $letter -ErrorAction SilentlyContinue
if ($vol -and "$($vol.UniqueId)" -match '\{[0-9a-fA-F-]+\}') { $guid = $Matches[0] }
$cfg = if ($guid) { Get-ItemProperty -LiteralPath "$bb\Volume\$guid" -ErrorAction SilentlyContinue }
$policy = Get-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Policies\Explorer', 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\Explorer' -ErrorAction SilentlyContinue
if (($cfg -and $cfg.NukeOnDelete -eq 1) -or @($policy | Where-Object { $_.NoRecycleFiles -eq 1 }).Count) { throw 'The Recycle Bin is switched off on this PC, so this would be permanent. Delete it on the PC instead.' }
# No setting yet: Windows uses about 5% of the drive, so stay under that.
$max = if ($cfg -and $cfg.MaxCapacity) { [int64]$cfg.MaxCapacity * 1MB } else { [int64](([IO.DriveInfo]"$letter").TotalSize * 0.05) }
if ($size -ge $max) { throw ("Too big for the Recycle Bin ({0:N1} GB, the bin holds {1:N1} GB), so this would be permanent. Delete it on the PC instead." -f ($size / 1GB), ($max / 1GB)) }

Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public static class TurboBin {
  [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
  struct Op { public IntPtr hwnd; public uint wFunc; public string pFrom; public string pTo; public ushort fFlags; public bool aborted; public IntPtr map; public string title; }
  [DllImport("shell32.dll", CharSet = CharSet.Unicode)] static extern int SHFileOperationW(ref Op op);
  public static int Recycle(string path) {
    Op op = new Op();
    op.wFunc = 3;                                  // FO_DELETE
    op.pFrom = path + "\0";                        // the list ends with a second NUL
    op.fFlags = 0x4 | 0x10 | 0x40 | 0x400;         // silent, no confirmation, allow undo, no error window
    int r = SHFileOperationW(ref op);
    return r != 0 ? r : (op.aborted ? -1 : 0);
  }
}
'@
Say "Moving to the Recycle Bin: $p"
$rc = [TurboBin]::Recycle($p)
if ($rc -ne 0 -or (Test-Path -LiteralPath $p)) { throw "Windows couldn't move it (code $rc). A file in it may be open." }
Out-Result @{ deleted = $true; path = $p; movedBytes = $size; note = 'Moved to the Recycle Bin. Space is freed when the bin is emptied.' }
