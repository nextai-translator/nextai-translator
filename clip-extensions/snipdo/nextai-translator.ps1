param(
    [string]$PLAIN_TEXT
)

if ([string]::IsNullOrWhiteSpace($PLAIN_TEXT)) { return }

$worker = {
    $settle_ms = 150
    $webview_ms = 800
    $log = [IO.Path]::Combine($env:TEMP, 'nextai-translator-snipdo.log')

    try {
        [Net.ServicePointManager]::Expect100Continue = $false

        $buffer = [IO.MemoryStream]::new()
        $stdinStream = [Console]::OpenStandardInput()
        try {
            $stdinStream.CopyTo($buffer)
            $raw = $buffer.ToArray()
        } finally {
            $stdinStream.Dispose()
            $buffer.Dispose()
        }
        $sep = [Array]::IndexOf($raw, [byte]0x0A)
        if ($sep -lt 0 -or ($sep + 1) -ge $raw.Length) { return }
        $payload_len = $raw.Length - $sep - 1
        $utf8_bytes = [byte[]]::new($payload_len)
        [Buffer]::BlockCopy($raw, $sep + 1, $utf8_bytes, 0, $payload_len)

        function Send-Text {
            param([int]$TimeoutMs = 3000)
            if ($TimeoutMs -le 0) { return $false }
            $reqStream = $null
            $resp = $null
            try {
                $req = [Net.HttpWebRequest][Net.WebRequest]::Create('http://127.0.0.1:62007/')
                $req.Method = 'POST'
                $req.Proxy = $null
                $req.KeepAlive = $false
                $req.Timeout = $TimeoutMs
                $req.ReadWriteTimeout = $TimeoutMs
                $req.ContentLength = $utf8_bytes.Length
                $reqStream = $req.GetRequestStream()
                $reqStream.Write($utf8_bytes, 0, $utf8_bytes.Length)
                $reqStream.Close()
                $resp = $req.GetResponse()
                return $true
            } catch {
                return $false
            } finally {
                if ($reqStream) { $reqStream.Dispose() }
                if ($resp) { $resp.Dispose() }
            }
        }

        function Test-Listening {
            foreach ($endpoint in [Net.NetworkInformation.IPGlobalProperties]::GetIPGlobalProperties().GetActiveTcpListeners()) {
                if ($endpoint.Port -eq 62007 -and $endpoint.Address.Equals([Net.IPAddress]::Loopback)) {
                    return $true
                }
            }
            return $false
        }

        function Start-App {
            $target = $null
            foreach ($candidate in @(
                "$env:APPDATA\Microsoft\Windows\Start Menu\Programs\NextAI Translator.lnk",
                "$env:ProgramData\Microsoft\Windows\Start Menu\Programs\NextAI Translator.lnk",
                "$env:APPDATA\Microsoft\Windows\Start Menu\Programs\NextAI Translator\NextAI Translator.lnk",
                "$env:ProgramData\Microsoft\Windows\Start Menu\Programs\NextAI Translator\NextAI Translator.lnk",
                "$env:LOCALAPPDATA\NextAI Translator\app.exe",
                "$env:ProgramFiles\NextAI Translator\app.exe",
                "$env:LOCALAPPDATA\NextAI Translator\NextAI Translator.exe",
                "$env:ProgramFiles\NextAI Translator\NextAI Translator.exe"
            )) {
                if ([IO.File]::Exists($candidate)) {
                    $target = $candidate
                    break
                }
            }
            if (-not $target) { throw "NextAI Translator shortcut or executable not found" }
            $app_start = [Diagnostics.ProcessStartInfo]::new($target)
            $app_start.UseShellExecute = $true
            $launched = [Diagnostics.Process]::Start($app_start)
            if ($launched) { $launched.Dispose() }
        }

        if (Test-Listening) {
            [Threading.Thread]::Sleep($settle_ms)
            if (Send-Text) { return }
            if (Test-Listening) {
                $warm_failed = $true
                $warm_timer = [Diagnostics.Stopwatch]::StartNew()
                while ($warm_timer.ElapsedMilliseconds -lt 1500) {
                    [Threading.Thread]::Sleep(50)
                    $remaining = 1500 - $warm_timer.ElapsedMilliseconds
                    if ($remaining -le 0) { break }
                    if (Send-Text ([int][Math]::Min(1500L, $remaining))) { return }
                    if (-not (Test-Listening)) {
                        $warm_failed = $false
                        break
                    }
                }
                if ($warm_failed) {
                    throw "NextAI Translator did not accept the text on 127.0.0.1:62007"
                }
            }
        }

        Start-App
        $cold_timer = [Diagnostics.Stopwatch]::StartNew()
        while ($cold_timer.ElapsedMilliseconds -lt 15000) {
            [Threading.Thread]::Sleep(50)
            if (Test-Listening) {
                $remaining = 15000 - $cold_timer.ElapsedMilliseconds
                if ($remaining -le 0) { break }
                if (Send-Text ([int][Math]::Min(3000L, $remaining))) {
                    [Threading.Thread]::Sleep($webview_ms)
                    if (-not (Send-Text)) {
                        throw "NextAI Translator did not accept the cold-start follow-up POST on 127.0.0.1:62007"
                    }
                    return
                }
            }
        }
        throw "NextAI Translator did not accept the text on 127.0.0.1:62007 in time"
    } catch {
        $err = $_
        try {
            [IO.File]::AppendAllText($log, "$([DateTime]::Now.ToString('s')) worker: $err`r`n")
        } catch {}
        exit 1
    }
}

$process = $null
$stdin = $null
try {
    $powershell = "$env:SystemRoot\Sysnative\WindowsPowerShell\v1.0\powershell.exe"
    if (-not [IO.File]::Exists($powershell)) {
        $powershell = "$env:SystemRoot\System32\WindowsPowerShell\v1.0\powershell.exe"
    }

    $text_bytes = [Text.Encoding]::UTF8.GetBytes($PLAIN_TEXT)
    $frame = [byte[]]::new($text_bytes.Length + 1)
    $frame[0] = 0x0A
    [Buffer]::BlockCopy($text_bytes, 0, $frame, 1, $text_bytes.Length)
    $encoded = [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($worker.ToString()))
    $start_info = [Diagnostics.ProcessStartInfo]::new($powershell,
        "-NoProfile -NonInteractive -ExecutionPolicy Bypass -EncodedCommand $encoded")
    $start_info.UseShellExecute = $false
    $start_info.CreateNoWindow = $true
    $start_info.RedirectStandardInput = $true
    $process = [Diagnostics.Process]::Start($start_info)

    $stdin = $process.StandardInput.BaseStream
    $stdin.Write($frame, 0, $frame.Length)
    $stdin.Close()
} catch {
    $err = $_
    if ($process) {
        try {
            if (-not $process.HasExited) { $process.Kill() }
        } catch {}
    }
    try {
        [IO.File]::AppendAllText([IO.Path]::Combine($env:TEMP, 'nextai-translator-snipdo.log'),
            "$([DateTime]::Now.ToString('s')) launcher: $err`r`n")
    } catch {}
    throw $err
} finally {
    if ($stdin) { $stdin.Dispose() }
    if ($process) { $process.Dispose() }
}
