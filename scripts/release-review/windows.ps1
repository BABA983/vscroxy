# Verification only: installs the Release-built Windows installer, exercises
# the parts of the app that do not need an interactive desktop, and writes
# evidence to review-output/. It never publishes anything.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$root = $env:GITHUB_WORKSPACE
$out = Join-Path $root 'review-output'
New-Item -ItemType Directory -Force -Path $out | Out-Null
$logFile = Join-Path $out 'review.log'
$results = [ordered]@{}

function Log([string]$message) {
    $line = "[{0}] {1}" -f (Get-Date -Format o), $message
    Add-Content -Path $logFile -Value $line
    Write-Host $line
}

function Step([string]$name) {
    Log "=== $name ==="
    $results[$name] = 'started'
}

function Save-Text([string]$name, [scriptblock]$body) {
    $text = & $body 2>&1 | Out-String
    Set-Content -Path (Join-Path $out $name) -Value $text -Encoding utf8
    return $text
}

function Get-ProxyReg {
    $key = Get-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Internet Settings'
    [pscustomobject]@{
        ProxyEnable   = [int]$key.ProxyEnable
        ProxyServer   = [string]$key.ProxyServer
        ProxyOverride = [string]$key.ProxyOverride
    }
}

function Save-ProxyReg([string]$name) {
    $value = Get-ProxyReg
    $value | ConvertTo-Json | Set-Content -Path (Join-Path $out "$name.json") -Encoding utf8
    Log "proxy $name : enable=$($value.ProxyEnable) server=$($value.ProxyServer) override=$($value.ProxyOverride)"
    return $value
}

function Test-ProxyEqual($a, $b) {
    return ($a.ProxyEnable -eq $b.ProxyEnable) -and
        ([string]$a.ProxyServer -eq [string]$b.ProxyServer) -and
        ([string]$a.ProxyOverride -eq [string]$b.ProxyOverride)
}

function Wait-Port([int]$port, [int]$seconds) {
    $deadline = (Get-Date).AddSeconds($seconds)
    while ((Get-Date) -lt $deadline) {
        $client = New-Object System.Net.Sockets.TcpClient
        try {
            $client.Connect('127.0.0.1', $port)
            $client.Close()
            return $true
        } catch {
            $client.Dispose()
            Start-Sleep -Milliseconds 300
        }
    }
    return $false
}

function Start-Guard([string]$exe, [string]$journal, [string]$stdinCommand) {
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $exe
    $psi.UseShellExecute = $false
    $psi.RedirectStandardInput = $true
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.CreateNoWindow = $true
    $psi.ArgumentList.Add('--proxy-guard')
    $psi.ArgumentList.Add($journal)
    $psi.ArgumentList.Add('127.0.0.1:7890')
    $psi.ArgumentList.Add('{"list":[],"set":false}')
    $p = [System.Diagnostics.Process]::Start($psi)
    $task = $p.StandardOutput.ReadLineAsync()
    if (-not $task.Wait(30000)) {
        try { $p.Kill($true) } catch {}
        throw 'proxy guard did not reply within 30 s'
    }
    $reply = $task.Result
    Log "guard reply: $reply"
    $parsed = $reply | ConvertFrom-Json
    if (-not $parsed.Owned -or $parsed.Error) {
        throw "proxy guard refused to enable: $reply"
    }
    return $p
}

function Stop-Guard([System.Diagnostics.Process]$p, [bool]$graceful) {
    if ($p -eq $null) { return }
    try {
        if ($graceful) {
            $p.StandardInput.WriteLine('"restore"')
            $p.StandardInput.Flush()
            $read = $p.StandardOutput.ReadLineAsync()
            if ($read.Wait(10000)) { Log "guard restore reply: $($read.Result)" }
            $p.StandardInput.Close()
        } else {
            $p.Kill($true)
        }
        if (-not $p.WaitForExit(10000)) { Log 'guard did not exit in 10 s' }
    } catch {
        Log "guard stop: $($_.Exception.Message)"
    }
}

function Invoke-Curl([string]$stdoutPath, [string]$stderrPath, [int]$timeoutSeconds, [string[]]$arguments) {
    $curl = (Get-Command curl.exe).Source
    $p = Start-Process -FilePath $curl -ArgumentList $arguments -PassThru -NoNewWindow -RedirectStandardOutput $stdoutPath -RedirectStandardError $stderrPath
    if (-not $p.WaitForExit($timeoutSeconds * 1000)) {
        try { $p.Kill($true) } catch {}
        return 'timeout'
    }
    $err = ''
    if (Test-Path $stderrPath) { $err = ([string](Get-Content $stderrPath -Raw)).Trim() }
    return "exit=$($p.ExitCode) stderr=$err"
}

function Save-Screenshot([string]$name) {
    try {
        Add-Type -AssemblyName System.Windows.Forms
        Add-Type -AssemblyName System.Drawing
        $bounds = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
        $bitmap = New-Object System.Drawing.Bitmap $bounds.Width, $bounds.Height
        $graphics = [System.Drawing.Graphics]::FromImage($bitmap)
        $graphics.CopyFromScreen($bounds.Location, [System.Drawing.Point]::Empty, $bounds.Size)
        $path = Join-Path $out $name
        $bitmap.Save($path, [System.Drawing.Imaging.ImageFormat]::Png)
        $graphics.Dispose()
        $bitmap.Dispose()
        Log "screenshot saved: $path"
        return $true
    } catch {
        Log "screenshot unavailable: $($_.Exception.Message)"
        return $false
    }
}

try {
    Step 'runner'
    $os = Get-CimInstance Win32_OperatingSystem
    $cs = Get-CimInstance Win32_ComputerSystem
    Save-Text 'runner.txt' {
        "OS: $($os.Caption) $($os.Version) build $($os.BuildNumber)"
        "Computer: $($cs.Manufacturer) $($cs.Model)"
        "CPUs: $($cs.NumberOfLogicalProcessors)  RAM: $([math]::Round($cs.TotalPhysicalMemory / 1GB, 1)) GiB"
        "User: $env:USERNAME  Session: $((Get-Process -Id $PID).SessionId)"
        "Release run: $env:RELEASE_RUN_ID"
        "PowerShell: $($PSVersionTable.PSVersion)"
        (Get-Command curl.exe).Source
    } | Out-Null
    $results['runner'] = 'done'

    $installer = Get-ChildItem -Path (Join-Path $root 'installer') -Recurse -Filter 'vscroxy-setup-*.exe' |
        Where-Object { $_.FullName -match 'amd64' } | Select-Object -First 1
    if (-not $installer) { throw 'no amd64 installer in the downloaded artifact' }
    Log "installer: $($installer.FullName) ($([math]::Round($installer.Length / 1MB, 1)) MB)"

    Step 'installer-metadata'
    Save-Text 'installer-metadata.txt' {
        "Path: $($installer.FullName)"
        "Size: $($installer.Length) bytes"
        Get-FileHash -Algorithm SHA256 -Path $installer.FullName
        Get-AuthenticodeSignature -FilePath $installer.FullName | Format-List *
        (Get-Item $installer.FullName).VersionInfo | Format-List *
    } | Out-Null
    $results['installer-metadata'] = 'done'

    $userPathBefore = [Environment]::GetEnvironmentVariable('Path', 'User')
    $systemProxyBefore = Save-ProxyReg 'proxy-before'
    Set-Content -Path (Join-Path $out 'user-path-before.txt') -Value $userPathBefore -Encoding utf8
    Get-ChildItem "$env:APPDATA\Microsoft\Windows\Start Menu\Programs" -Recurse -Filter '*.lnk' |
        Select-Object -ExpandProperty FullName | Sort-Object |
        Set-Content (Join-Path $out 'start-menu-before.txt') -Encoding utf8

    Step 'silent-install'
    $install = Start-Process -FilePath $installer.FullName -ArgumentList '/S' -Wait -PassThru
    Log "installer exit code: $($install.ExitCode)"
    $results['install-exit'] = $install.ExitCode
    Start-Sleep -Seconds 5

    $uninstallKey = Get-ChildItem 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall' |
        ForEach-Object { Get-ItemProperty $_.PSPath } |
        Where-Object { $_.DisplayName -like '*vscroxy*' } | Select-Object -First 1
    if (-not $uninstallKey) { throw 'no uninstall entry after install' }
    $installDir = $uninstallKey.InstallLocation
    Log "install dir: $installDir"
    Save-Text 'installed.txt' {
        $uninstallKey | Format-List *
        Get-ChildItem -Recurse -Force $installDir | Select-Object FullName, Length, Mode | Format-Table -AutoSize
        Get-ChildItem "$env:APPDATA\Microsoft\Windows\Start Menu\Programs" -Recurse -Filter '*.lnk' |
            Select-Object -ExpandProperty FullName | Sort-Object
        $after = [Environment]::GetEnvironmentVariable('Path', 'User')
        "User PATH changed: $($after -ne $userPathBefore)"
    } | Out-Null
    if (-not (Test-Path $installDir)) { throw "install dir missing: $installDir" }
    $exe = Join-Path $installDir 'vscroxy.exe'
    if (-not (Test-Path $exe)) { throw "vscroxy.exe missing under $installDir" }
    $results['silent-install'] = "exit $($install.ExitCode), $installDir"

    Step 'binary-metadata'
    Save-Text 'binary-metadata.txt' {
        (Get-Item $exe).VersionInfo | Format-List *
        & go version -m $exe
        Get-ChildItem -Path $installDir -Recurse -Filter 'vscroxy-cli.exe' | ForEach-Object {
            "cli: $($_.FullName)"
            & $_.FullName --version
        }
        Get-ChildItem -Path $installDir -Recurse -Filter 'vscroxy-mcp.exe' | ForEach-Object {
            "mcp: $($_.FullName)"
        }
    } | Out-Null
    $results['binary-metadata'] = 'done'

    # First use: the app starts, generates its CA, and its proxy decrypts TLS
    # once the CA is trusted in the current user's Root store.
    Step 'first-use'
    $data = Join-Path $out 'vscroxy-home'
    New-Item -ItemType Directory -Force -Path $data | Out-Null
    $started = Get-Date
    $app = Start-Process -FilePath $exe -ArgumentList '--user-data-dir', $data -PassThru
    Log "app pid: $($app.Id)"
    $listening = Wait-Port 7890 40
    $ca = Join-Path $data 'ca\vscroxy-ca-cert.pem'
    $caDeadline = (Get-Date).AddSeconds(30)
    while (-not (Test-Path $ca) -and (Get-Date) -lt $caDeadline -and -not $app.HasExited) {
        Start-Sleep -Milliseconds 300
    }
    $caSeconds = [math]::Round(((Get-Date) - $started).TotalSeconds, 1)
    Log "listening=$listening ca=$ca after ${caSeconds}s appExited=$($app.HasExited)"
    $results['first-use-proxy'] = $listening
    $screenshot = Save-Screenshot 'first-run.png'
    $results['first-run-screenshot'] = $screenshot

    if (-not (Test-Path $ca)) { throw "CA certificate was not created at $ca" }
    Save-Text 'ca-permissions.txt' {
        Get-ChildItem -Force (Join-Path $data 'ca') | Select-Object Name, Length, Mode | Format-Table -AutoSize
        icacls (Join-Path $data 'ca')
        icacls (Join-Path $data 'ca\vscroxy-ca.pem')
    } | Out-Null

    $untrusted = Invoke-Curl "$out\https-untrusted.stdout" "$out\https-untrusted.stderr" 45 @(
        '-sS', '--proxy', 'http://127.0.0.1:7890', '--max-time', '40',
        '-o', "$out\https-untrusted.html", 'https://example.com/')
    Log "curl before trusting CA: $untrusted"
    $trustAdd = & certutil.exe -user -addstore Root $ca 2>&1 | Out-String
    Log "certutil add: $trustAdd"
    $store = & certutil.exe -user -store Root 'vscroxy CA' 2>&1 | Out-String
    Set-Content -Path (Join-Path $out 'ca-store.txt') -Value $store -Encoding utf8
    $trusted = Invoke-Curl "$out\https-trusted.stdout" "$out\https-trusted.stderr" 60 @(
        '-sS', '--proxy', 'http://127.0.0.1:7890', '--cacert', $ca, '--max-time', '50',
        '-o', "$out\https-trusted.html", '-w', '%{http_code}', 'https://example.com/')
    Log "curl after trusting CA: $trusted"
    $code = ''
    if (Test-Path (Join-Path $out 'https-trusted.stdout')) {
        $code = ([string](Get-Content (Join-Path $out 'https-trusted.stdout') -Raw)).Trim()
    }
    $body = ''
    if (Test-Path (Join-Path $out 'https-trusted.html')) {
        $body = Get-Content (Join-Path $out 'https-trusted.html') -Raw
    }
    $results['first-use-https'] = "HTTP $code; Example Domain: $($body -match 'Example Domain')"
    if (-not ($code.Trim() -eq '200' -and $body -match 'Example Domain')) {
        throw "first HTTPS request did not decrypt: $code"
    }

    # Graceful close: taskkill without /F posts WM_CLOSE.
    Step 'close-window'
    $graceful = & taskkill.exe /PID $app.Id 2>&1 | Out-String
    Log "taskkill: $graceful"
    $exited = $app.WaitForExit(15000)
    if (-not $exited) {
        Log 'app did not exit on WM_CLOSE; killing'
        $app.Kill($true)
    }
    $results['close-window'] = "exited=$exited"
    Start-Sleep -Seconds 2

    # Read startup marks from the app log.
    $applog = Join-Path $data 'logs\vscroxy.log'
    if (Test-Path $applog) {
        Copy-Item $applog (Join-Path $out 'vscroxy.log')
        $marks = Select-String -Path $applog -Pattern 'first_frame_drawn|startup phases' | ForEach-Object { $_.Line }
        Set-Content -Path (Join-Path $out 'startup-marks.txt') -Value $marks -Encoding utf8
        Log "startup marks: $($marks -join ' | ')"
    }

    # System proxy crash cycles. The guard owns the OS write, so killing it
    # mid-session leaves the journal a real launch recovers from.
    Step 'proxy-crash-cycles'
    $journal = Join-Path $out 'guard\proxy-recovery.json'
    New-Item -ItemType Directory -Force -Path (Split-Path $journal) | Out-Null
    $before = Save-ProxyReg 'proxy-cycle-before'
    $restored = 0
    $enabledOk = 0
    $cycles = @()
    for ($i = 1; $i -le 20; $i++) {
        foreach ($suffix in @('', '.log', '.lock')) {
            $path = "$journal$suffix"
            if (Test-Path $path) { Remove-Item $path -Force -ErrorAction SilentlyContinue }
        }
        $guard = Start-Guard $exe $journal ''
        $enabled = Get-ProxyReg
        if ($enabled.ProxyEnable -eq 1 -and $enabled.ProxyServer -eq '127.0.0.1:7890') { $enabledOk++ }
        # Hard kill: both the owner and the guard disappear.
        Stop-Guard $guard $false
        Start-Sleep -Milliseconds 400
        # The next launch's first act recovers the journal.
        $next = Start-Guard $exe $journal ''
        Stop-Guard $next $true
        Start-Sleep -Milliseconds 300
        $after = Get-ProxyReg
        $equal = Test-ProxyEqual $before $after
        if ($equal) { $restored++ }
        $cycles += [pscustomobject]@{ cycle = $i; enabled = ("$($enabled.ProxyEnable)/$($enabled.ProxyServer)"); after = ("$($after.ProxyEnable)/$($after.ProxyServer)"); restored = $equal }
        Log "cycle $i enabled=$($enabled.ProxyEnable) restored=$equal after=$($after.ProxyEnable)/$($after.ProxyServer)"
    }
    $cycles | ConvertTo-Json | Set-Content (Join-Path $out 'proxy-cycles.json') -Encoding utf8
    Save-ProxyReg 'proxy-after-cycles' | Out-Null
    $results['proxy-crash-cycles'] = "$restored/20 restored; $enabledOk/20 enabled"
    Log "proxy cycles: $restored/20 restored; $enabledOk/20 enabled"
    if ($restored -ne 20) { throw "system proxy restored only $restored/20 times" }

    # Owner dies but the guard survives: closing the pipe restores at once.
    Step 'proxy-owner-crash'
    $ownerRestored = 0
    for ($i = 1; $i -le 3; $i++) {
        foreach ($suffix in @('', '.log', '.lock')) {
            $path = "$journal$suffix"
            if (Test-Path $path) { Remove-Item $path -Force -ErrorAction SilentlyContinue }
        }
        $guard = Start-Guard $exe $journal ''
        $guard.StandardInput.Close()
        if (-not $guard.WaitForExit(15000)) { $guard.Kill($true) }
        $after = Get-ProxyReg
        if (Test-ProxyEqual $before $after) { $ownerRestored++ }
        Log "owner crash $i restored=$((Test-ProxyEqual $before $after))"
    }
    $results['proxy-owner-crash'] = "$ownerRestored/3 restored on owner death"

    # Port conflict: another listener owns 7890, so the app must fall back.
    Step 'port-conflict'
    $listener = [System.Net.Sockets.TcpListener]::new([System.Net.IPAddress]::Loopback, 7890)
    $listener.Start()
    $data2 = Join-Path $out 'vscroxy-home-port-conflict'
    New-Item -ItemType Directory -Force -Path $data2 | Out-Null
    $app2 = Start-Process -FilePath $exe -ArgumentList '--user-data-dir', $data2, '--log-level', 'debug' -PassThru
    Start-Sleep -Seconds 12
    $log2 = Join-Path $data2 'logs\vscroxy.log'
    $addrLine = ''
    if (Test-Path $log2) {
        $addrLine = (Select-String -Path $log2 -Pattern 'proxy listener started' | Select-Object -Last 1).Line
    }
    Log "port conflict listener line: $addrLine"
    $results['port-conflict'] = $addrLine
    $app2.Kill($true)
    $listener.Stop()

    # Broken data directory: a corrupt settings.json must not stop startup.
    Step 'corrupt-settings'
    $data3 = Join-Path $out 'vscroxy-home-corrupt'
    New-Item -ItemType Directory -Force -Path $data3 | Out-Null
    Set-Content -Path (Join-Path $data3 'settings.json') -Value '{ this is not json' -Encoding utf8
    $beforeHash = (Get-FileHash (Join-Path $data3 'settings.json')).Hash
    $app3 = Start-Process -FilePath $exe -ArgumentList '--user-data-dir', $data3 -PassThru
    $app3Up = Wait-Port 7890 30
    Save-Screenshot 'corrupt-settings.png' | Out-Null
    $afterHash = (Get-FileHash (Join-Path $data3 'settings.json')).Hash
    Log "corrupt settings: started=$app3Up unchanged=$($beforeHash -eq $afterHash)"
    $results['corrupt-settings'] = "started proxy=$app3Up fileUnchanged=$($beforeHash -eq $afterHash)"
    $app3.Kill($true)
    Start-Sleep -Seconds 2

    # Screenshot of a real window is impossible on a session-0 runner, but
    # record whether a window handle existed at all.
    Step 'window-presence'
    $app4 = Start-Process -FilePath $exe -ArgumentList '--user-data-dir', $data -PassThru
    Start-Sleep -Seconds 8
    $app4.Refresh()
    $results['window-presence'] = "MainWindowHandle=$($app4.MainWindowHandle)"
    Log "main window handle: $($app4.MainWindowHandle)"
    $app4.Kill($true)
    Start-Sleep -Seconds 2

    Step 'uninstall'
    $uninstaller = Join-Path $installDir 'Uninstall.exe'
    if (-not (Test-Path $uninstaller)) { throw "Uninstall.exe missing under $installDir" }
    $un = Start-Process -FilePath $uninstaller -ArgumentList '/S' -Wait -PassThru
    Log "uninstaller exit code: $($un.ExitCode)"
    Start-Sleep -Seconds 5
    $still = Get-ChildItem 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall' |
        ForEach-Object { Get-ItemProperty $_.PSPath } |
        Where-Object { $_.DisplayName -like '*vscroxy*' }
    $residues = [ordered]@{
        install_dir      = Test-Path $installDir
        uninstall_entry  = [bool]$still
        start_menu_link  = [bool](Get-ChildItem "$env:APPDATA\Microsoft\Windows\Start Menu\Programs" -Recurse -Filter '*vscroxy*.lnk' -ErrorAction SilentlyContinue)
        user_path_changed = ([Environment]::GetEnvironmentVariable('Path', 'User') -ne $userPathBefore)
        data_dir         = Test-Path $data
        ca_in_user_store = [bool](& certutil.exe -user -store Root 'vscroxy CA' 2>&1 | Out-String | Select-String 'vscroxy CA')
        system_proxy     = (Get-ProxyReg)
    }
    $residues | ConvertTo-Json -Depth 4 | Set-Content (Join-Path $out 'uninstall-residues.json') -Encoding utf8
    $results['uninstall-exit'] = $un.ExitCode
    Log "uninstall residues: $($residues | ConvertTo-Json -Compress)"

    Save-ProxyReg 'proxy-after-uninstall' | Out-Null

    # Leave the certificate store clean for the next job on this runner.
    & certutil.exe -user -delstore Root 'vscroxy CA' 2>&1 | Out-Null

    Step 'summary'
    $summary = @('# Windows installer review', '', "Release run: $env:RELEASE_RUN_ID", '')
    foreach ($key in $results.Keys) { $summary += "- **${key}**: $($results[$key])" }
    $summary += '', '## Untested on this runner'
    $summary += @(
        '- Tray icon and menu: no interactive desktop or notification area.',
        '- SmartScreen first-run prompt: needs a downloaded file with Mark-of-the-Web and a desktop.',
        '- Installer wizard pages and manual clicking: silent install only.',
        '- Real sign-out/restart and per-session proxy restore.',
        '- Screen capture: session 0 has no visible desktop; first-run.png is black or missing.'
    )
    $summary | Set-Content -Path (Join-Path $out 'SUMMARY.md') -Encoding utf8
    $summary | Out-File -FilePath $env:GITHUB_STEP_SUMMARY -Append -Encoding utf8
    Get-Process vscroxy -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
    Start-Sleep -Seconds 3
    Log 'review completed'
    exit 0
} catch {
    Log "FAILED: $($_.Exception.Message)"
    Log $_.ScriptStackTrace
    $results['FAILED'] = $_.Exception.Message
    try {
        Save-ProxyReg 'proxy-on-failure' | Out-Null
        Get-Process vscroxy -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
        Start-Sleep -Seconds 3
        Save-Screenshot 'failure.png' | Out-Null
    } catch {}
    $summary = @('# Windows installer review (failed)', '', "Error: $($_.Exception.Message)", '', '```', $_.ScriptStackTrace, '```')
    $summary | Set-Content -Path (Join-Path $out 'SUMMARY.md') -Encoding utf8
    $summary | Out-File -FilePath $env:GITHUB_STEP_SUMMARY -Append -Encoding utf8
    exit 1
}
