# Tests the real app with the real Chrome and Edge. For a clean test machine only: it installs
# LightKiller, opens and closes browsers and removes everything again.
param([string]$Out = 'results')
if (-not $env:GITHUB_ACTIONS) { throw 'Run this on a clean test machine only.' }
$ErrorActionPreference = 'Continue'
mkdir -Force $Out | Out-Null
Add-Type -ReferencedAssemblies System.Drawing.Common, System.Drawing.Primitives, System.Collections, System.Linq, System.Runtime @'
using System; using System.Collections.Generic; using System.Drawing; using System.Runtime.InteropServices; using System.Text;
public static class Win {
  delegate bool Each(IntPtr h, IntPtr p);
  [DllImport("user32.dll")] static extern bool EnumWindows(Each e, IntPtr p);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetWindowText(IntPtr h, StringBuilder s, int n);
  [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr h);
  [DllImport("user32.dll")] static extern bool PrintWindow(IntPtr h, IntPtr dc, uint f);
  [DllImport("user32.dll")] static extern bool GetWindowRect(IntPtr h, out R r);
  struct R { public int L, T, Rr, B; }
  public static string Look(string save) {
    var o = new List<string>();
    EnumWindows((h, p) => {
      var s = new StringBuilder(300); GetWindowText(h, s, 300); var t = s.ToString();
      if (!IsWindowVisible(h) || t == "") return true;
      GetWindowRect(h, out R r); string c = "";
      if (t.StartsWith("LK") && r.Rr > r.L + 200) {
        using var b = new Bitmap(r.Rr - r.L, r.B - r.T);
        using (var g = Graphics.FromImage(b)) { var dc = g.GetHdc(); PrintWindow(h, dc, 2); g.ReleaseHdc(dc); }
        var x = b.GetPixel(b.Width / 2, b.Height * 3 / 4); c = " " + (x.R > 200 ? "LIGHT" : x.R < 60 ? "dark" : "?") + " " + x.R + "," + x.G + "," + x.B;
        if (save != "") b.Save(save + "-" + t.Split(' ')[0] + ".png");
      }
      if (t.StartsWith("LK") || t.Contains("Chrome") || t.Contains("Edge") || t.Contains("LightKiller")) o.Add("  [" + t + "]" + c); return true; }, IntPtr.Zero);
    o.Sort(); return string.Join("\n", o);
  }
}
'@
@'
<!doctype html><title>LK</title><body style="background:#fff;font:20px sans-serif"><h1>Hello</h1><p>Some text</p><script>document.title='LK-'+location.search.slice(1)</script>
'@ | Set-Content page.html
Start-Process python '-m http.server 8127 --bind 127.0.0.1' -WindowStyle Hidden
$app = "$env:LOCALAPPDATA\Programs\LightKiller\LightKiller.exe"
$chrome = "$env:ProgramFiles\Google\Chrome\Application\chrome.exe"
$edge = "${env:ProgramFiles(x86)}\Microsoft\Edge\Application\msedge.exe"
function Page($n) { "http://127.0.0.1:8127/page.html?$n" }
function App { $o = & $app @args | Out-String; $o.Trim() }
function Send($json) { Start-Process $app -ArgumentList '--send', ('"' + $json.Replace('"', '\"') + '"') -Wait }
function Look($name) { "== $name"; [Win]::Look("$PWD\$Out\$name"); App --browsers }
function Reopen($id) { $w = [Diagnostics.Stopwatch]::StartNew(); $p = Start-Process $app "--reopen $id" -PassThru -Wait; "reopen ${id}: exit $($p.ExitCode) after $($w.Elapsed.TotalSeconds.ToString('0.0')) s"; Start-Sleep 9 }
$quiet = '--no-first-run', '--no-default-browser-check'

"chrome $((Get-Item $chrome).VersionInfo.ProductVersion), edge $((Get-Item $edge).VersionInfo.ProductVersion), $([Environment]::OSVersion.Version)"
Start-Process $chrome ($quiet + '--profile-directory=Default', (Page 'D1')); Start-Sleep 8
Start-Process $chrome ($quiet + '--profile-directory=Default', (Page 'D2')); Start-Sleep 2
Start-Process $chrome ($quiet + '--profile-directory=Default', '--new-window', (Page 'D3')); Start-Sleep 2
foreach ($n in 1, 2) { Start-Process $chrome ($quiet + "--profile-directory=`"Profile $n`"", (Page "P$n")); Start-Sleep 5 }
Start-Sleep 8
$p = Start-Process ./LightKiller-Setup.exe --install -PassThru -Wait; "install exit $($p.ExitCode)"; Start-Sleep 4
Look 'installed'
Send '{"cmd":"favorite","place":"chrome/Default","dark":true}'; Send '{"cmd":"favorite","place":"chrome/Profile 1","dark":true}'; Start-Sleep 2
Look 'chosen'; Reopen chrome; Look 'dark-D-P1'
Send '{"cmd":"place","place":"chrome/Profile 1","dark":false}'; Reopen chrome; Look 'dark-D-only'
Send '{"set":{"on":false}}'; Start-Sleep 1; Reopen chrome; Look 'all-light'
Send '{"set":{"on":true}}'; Send '{"cmd":"place","place":"chrome/Profile 1","dark":true}'
"-- closing Chrome by hand"; taskkill /im chrome.exe | Out-Null; Start-Sleep 7; App --browsers
foreach ($n in 'Default', 'Profile 1', 'Profile 2') { Start-Process $chrome ($quiet + "--profile-directory=`"$n`"", (Page ('X' + $n.Replace('Profile ', 'P')))); Start-Sleep 4 }
Start-Sleep 4; Look 'after-closing-by-hand'
"-- Edge"
Start-Process $edge ($quiet + (Page 'E1')); Start-Sleep 12; Look 'edge-first'
Send '{"cmd":"place","place":"edge","dark":false}'; Start-Sleep 1; Reopen edge; Look 'edge-light'
Send '{"cmd":"place","place":"edge","dark":true}'; Start-Sleep 1; Reopen edge; Look 'edge-dark'
"-- update over the running app"
$p = Start-Process ./LightKiller-Setup.exe --install -PassThru -Wait; "install exit $($p.ExitCode)"; Start-Sleep 4; App --status
"-- log"; Get-Content "$env:APPDATA\LightKiller\log.txt"
"-- uninstall"
$p = Start-Process $app '--uninstall --quiet' -PassThru -Wait; "uninstall exit $($p.ExitCode)"; Start-Sleep 12
[Win]::Look("$PWD\$Out\uninstalled")
"files left: $((Get-ChildItem -Recurse "$env:LOCALAPPDATA\Programs\LightKiller", "$env:APPDATA\LightKiller", "$env:LOCALAPPDATA\LightKiller" -ErrorAction SilentlyContinue).FullName)"
foreach ($f in (Get-ChildItem "$env:LOCALAPPDATA\Google\Chrome\User Data\*\Preferences", "$env:LOCALAPPDATA\Microsoft\Edge\User Data\*\Preferences")) { "$($f.Directory.Name): dark=$((Get-Content -Raw $f | ConvertFrom-Json -AsHashtable).webkit.webprefs.force_dark_mode_enabled)" }
