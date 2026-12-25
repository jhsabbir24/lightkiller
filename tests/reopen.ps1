# Tests dark profiles and reopening with the installed Chrome, in a throwaway profile folder next to
# this script. The normal Chrome, its profiles, an installed LightKiller and Windows settings are not touched.
param([string]$App = "$PSScriptRoot\LightKiller-1.3-check.exe")
$root = Join-Path $PSScriptRoot ('test-' + [Guid]::NewGuid().ToString('N').Substring(0, 8))
$data = "$root\Local\Google\Chrome\User Data"
New-Item -ItemType Directory -Force $data, "$root\Roaming\LightKiller", "$root\shots" | Out-Null
$chrome = (Get-ItemProperty 'HKLM:\Software\Microsoft\Windows\CurrentVersion\App Paths\chrome.exe', 'HKCU:\Software\Microsoft\Windows\CurrentVersion\App Paths\chrome.exe' -ErrorAction SilentlyContinue | Select-Object -First 1).'(default)'
Add-Type -ReferencedAssemblies System.Drawing @"
using System; using System.Collections.Generic; using System.Drawing; using System.Runtime.InteropServices; using System.Text;
public static class Win {
  delegate bool Each(IntPtr h, IntPtr p);
  [DllImport("user32.dll")] static extern bool EnumWindows(Each e, IntPtr p);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetWindowText(IntPtr h, StringBuilder s, int n);
  [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr h);
  [DllImport("user32.dll")] static extern bool PrintWindow(IntPtr h, IntPtr dc, uint f);
  [DllImport("user32.dll")] static extern bool GetWindowRect(IntPtr h, out R r);
  [DllImport("user32.dll")] static extern bool IsIconic(IntPtr h);
  [DllImport("user32.dll")] static extern bool ShowWindow(IntPtr h, int c);
  [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h, out uint p);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetClassName(IntPtr h, StringBuilder s, int n);
  struct R { public int L, T, Rr, B; }
  public static string Look(string save, uint[] ours) {
    List<string> o = new List<string>();
    EnumWindows(delegate(IntPtr h, IntPtr p) {
      StringBuilder s = new StringBuilder(300); GetWindowText(h, s, 300); string t = s.ToString();
      uint pid; GetWindowThreadProcessId(h, out pid);
      if (Array.IndexOf(ours, pid) < 0 || !IsWindowVisible(h)) return true; // only the test copy, never other windows
      if (!t.StartsWith("LKtest-")) { StringBuilder k = new StringBuilder(100); GetClassName(h, k, 100); o.Add("  other: [" + t + "] " + k); return true; }
      if (IsIconic(h)) { ShowWindow(h, 4); System.Threading.Thread.Sleep(1500); }
      R r; GetWindowRect(h, out r); string c = "small";
      if (r.Rr > r.L + 200 && r.B > r.T + 200) using (Bitmap b = new Bitmap(r.Rr - r.L, r.B - r.T)) {
        using (Graphics g = Graphics.FromImage(b)) { IntPtr dc = g.GetHdc(); PrintWindow(h, dc, 2); g.ReleaseHdc(dc); }
        Color x = b.GetPixel(b.Width / 2, b.Height * 3 / 4); c = (x.R > 200 ? "LIGHT" : x.R < 60 ? "dark" : "?") + " " + x.R + "," + x.G + "," + x.B;
        b.Save(save + "-" + t.Split(' ')[0] + ".png");
      }
      o.Add("  " + t.Split(' ')[0] + ": " + c); return true; }, IntPtr.Zero);
    o.Sort(); return string.Join("\n", o.ToArray());
  }
}
"@
foreach ($n in 'D1', 'D2', 'D3', 'P1', 'P2') { "<!doctype html><title>LKtest-$n</title><body style='background:#fff;font:20px sans-serif'><h1>LightKiller test $n</h1><p>This window closes by itself.</p>" | Set-Content "$root\$n.html" }
# Chrome gets the folder as an argument, LightKiller finds it through these variables.
$args0 = "--user-data-dir=`"$data`" --no-first-run --no-default-browser-check --window-size=700,500"
function Open($profile, $page, $more = '') { Start-Process $chrome "$args0 --profile-directory=`"$profile`" $more `"$root\$page.html`"" }
function App($arguments) {
  $i = New-Object Diagnostics.ProcessStartInfo $App, $arguments
  $i.UseShellExecute = $false; $i.RedirectStandardOutput = $true
  $i.EnvironmentVariables['LOCALAPPDATA'] = "$root\Local"; $i.EnvironmentVariables['APPDATA'] = "$root\Roaming"
  $i.EnvironmentVariables['LIGHTKILLER_TEST_DATA_DIR'] = $data
  $p = [Diagnostics.Process]::Start($i); $o = $p.StandardOutput.ReadToEnd().Trim(); $p.WaitForExit(); if ($o) { $o }; if ($p.ExitCode) { "exit code $($p.ExitCode)" }
}
function Set-App($json) { [IO.File]::WriteAllText("$root\Roaming\LightKiller\config.json", $json) }
function Look($name) { "== $name"; [Win]::Look("$root\shots\$name", [uint32[]](Mine).ProcessId); App '--browsers' | Select-String '^chrome'; Dark }
function Reopen { $w = [Diagnostics.Stopwatch]::StartNew(); App '--reopen chrome --quiet'; "reopened in $($w.Elapsed.TotalSeconds.ToString('0.0')) s"; Start-Sleep 7 }
function Mine { Get-CimInstance Win32_Process -Filter "Name='chrome.exe'" | Where-Object { $_.CommandLine -and $_.CommandLine.Contains($root) } }
function Dark { 'pages dark: ' + ((Get-ChildItem "$data\*\Preferences" | ForEach-Object { "$($_.Directory.Name)=" + [bool](Get-Content -Raw -Encoding UTF8 $_ | Select-String 'force_dark_mode_enabled":true') }) -join ', ') }
try {
  "chrome $((Get-Item $chrome).VersionInfo.ProductVersion), LightKiller $((Get-Item $App).VersionInfo.ProductVersion), path with space: $($data.Contains(' '))"
  '{"browser":{"enabled_labs_experiments":["enable-force-dark@1"]}}' | Set-Content "$data\Local State" # what version 1.0 left behind
  New-Item "$data\First Run" | Out-Null # or Chrome shows its welcome window
  Open 'Default' 'D1'; Start-Sleep 6; Open 'Default' 'D2'; Start-Sleep 1; Open 'Default' 'D3' '--new-window'; Start-Sleep 1
  Open 'Profile 1' 'P1'; Start-Sleep 4; Open 'Profile 2' 'P2'; Start-Sleep 12
  Look '1-old-setting'
  Set-App '{"on":true,"favorites":["chrome/Default","chrome/Profile 1"],"browserFlags":["chrome"]}'; Reopen; Look '2-two-favorites'
  Set-App '{"on":true,"favorites":["chrome/Default","chrome/Profile 1"],"light":["chrome/Profile 1"]}'; Reopen; Look '3-one-light'
  Set-App '{"on":false,"favorites":["chrome/Default","chrome/Profile 1"]}'; Reopen; Look '4-all-light'
  '-- log'; Get-Content "$root\Roaming\LightKiller\log.txt" -ErrorAction SilentlyContinue
} finally { # only the processes that use the throwaway folder
  Mine | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }
  Start-Sleep 2; Remove-Item -Recurse -Force "$root\Local", "$root\Roaming", "$root\*.html" -ErrorAction SilentlyContinue
  "left: $((Get-ChildItem $root).Name -join ', ')"
}
