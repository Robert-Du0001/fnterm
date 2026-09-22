# 交叉编译 Go 服务端为 Linux 二进制，在 WSL 里运行；*.go 有改动就自动重编译重启。
#
# 用法（在仓库根目录）：
#     .\dev.ps1
# Ctrl+C 停止（会把 WSL 里的服务端一起收掉）。
# 被 ExecutionPolicy 拦住时：
#     powershell -ExecutionPolicy Bypass -File .\dev.ps1
#
# 本文件必须存成 UTF-8 with BOM：PowerShell 5.1 对无 BOM 的 .ps1 按 GBK 解码，
# 中文注释会变乱码并报「字符串缺少终止符」之类的语法错误。
#
# 为什么必须交叉编译：WSL 里没装 Go；而且这个服务端用 /bin/bash + creack/pty，
# 只有 Linux 侧能跑（`.air.toml` 里那份 ./tmp/main.exe 是 Windows PE，用它跑不出终端）。

$ErrorActionPreference = 'Stop'

$root = $PSScriptRoot
$bin = Join-Path $root 'tmp\main'

function Build-Server {
    Push-Location $root
    try {
        $env:GOOS = 'linux'
        $env:GOARCH = 'amd64'
        $env:CGO_ENABLED = '0'

        & go build -o $bin .

        return ($LASTEXITCODE -eq 0)
    } finally {
        Pop-Location
    }
}

function Stop-Server {
    # wsl.exe 每次都会往 stderr 打一行无关的 localhost 代理警告，这里只想吞掉它；
    # 但 PS 5.1 在 EAP=Stop 下会把这条 stderr 包成 terminating 的 NativeCommandError，
    # 所以临时把 preference 放宽（函数作用域，不会漏出去）
    $ErrorActionPreference = 'Continue'

    # 写成 '[t]mp/main' 是为了让 pkill 不匹配到自己所在的这条命令行
    & wsl.exe -- bash -lc "pkill -f '[t]mp/main'" 2>$null

    Start-Sleep -Milliseconds 300

    # 顺手收掉 wsl.exe 这层壳
    if ($script:server -and -not $script:server.HasExited) {
        $script:server.Kill()
        $script:server.WaitForExit()
    }
}

function Start-Server {
    # wsl.exe 会把 Windows 的 cwd 映射成 WSL 里的 cwd，所以 ./tmp/main 就够，
    # 顺手也避开了"路径带空格要转义"的坑
    $script:server = Start-Process -FilePath 'wsl.exe' `
        -ArgumentList @('--', './tmp/main') `
        -WorkingDirectory $root `
        -NoNewWindow -PassThru
}

# 所有 .go 里最新的修改时间，用来判断源码动过没有
function Get-SourceStamp {
    Get-ChildItem -Path $root -Recurse -Filter *.go -File |
        Where-Object { $_.FullName -notmatch '\\tmp\\' } |
        Sort-Object LastWriteTime -Descending |
        Select-Object -First 1 -ExpandProperty LastWriteTime
}

Write-Host '==> 交叉编译 linux/amd64 -> tmp/main'

if (-not (Build-Server)) {
    throw 'go build 失败'
}

Stop-Server
Start-Server

Write-Host '==> 已启动，监听 *.go 改动（Ctrl+C 停止）'

try {
    $stamp = Get-SourceStamp

    while ($true) {
        Start-Sleep -Milliseconds 500

        $next = Get-SourceStamp

        if ($next -eq $stamp) {
            continue
        }

        $stamp = $next

        # 编辑器保存是"写临时文件 + 改名"，多等一下让它落定
        Start-Sleep -Milliseconds 300

        Write-Host '==> 检测到改动，重新编译'

        # 编译失败就别去动在跑的进程
        if (-not (Build-Server)) {
            Write-Host '==> 编译失败，继续跑当前进程'
            continue
        }

        Stop-Server
        Start-Server
    }
} finally {
    Write-Host '==> 停止服务端'
    Stop-Server
}
