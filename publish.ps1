param(
    # 打商店版：移除"记住密码 / 自动登录"（编译期锁死，运行时无开关）
    [switch]$Store
)

Clear-Host
Write-Host "=============================================" -ForegroundColor Cyan
Write-Host "🚀 开始构建 fnterm (终端) 极简一体化流水线" -ForegroundColor Cyan
Write-Host "=============================================" -ForegroundColor Cyan

# 1. 前端打包
Write-Host "`n[1/5] 📦 正在编译 React 前端代码..." -ForegroundColor Yellow
pnpm run build
if ($LASTEXITCODE -ne 0) {
    Write-Host "❌ 前端打包失败，终止后续流程！" -ForegroundColor Red
    exit $LASTEXITCODE
}
Write-Host "✅ 前端打包成功！" -ForegroundColor Green

# 2. 准备 Go 编译环境
Write-Host "`n[2/5] ⚙️  正在配置 Go 跨平台环境 (Linux/AMD64)..." -ForegroundColor Yellow
$env:CGO_ENABLED="0"
$env:GOOS="linux"
$env:GOARCH="amd64"

# 确保 dist/app/server 目录存在，防止 Go 找不到输出路径
if (!(Test-Path "dist/app/server")) {
    New-Item -ItemType Directory -Force -Path "dist/app/server" | Out-Null
}
Write-Host "✅ 编译环境配置完成！" -ForegroundColor Green

# 构建渠道：默认 full（个人版，含记住密码）；-Store 打商店版
# 用法：.\publish.ps1 -Store
$channel = if ($Store) { "store" } else { "full" }

# 3. 后端全静态编译，直接送入 dist
Write-Host "`n[3/5] 🔨 正在全静态编译 Go 后端服务（渠道：$channel）..." -ForegroundColor Yellow
go build -ldflags "-X fnterm/internal/buildinfo.Channel=$channel" -o dist/app/server/main .
if ($LASTEXITCODE -ne 0) {
    Write-Host "❌ Go 后端编译失败，终止后续流程！" -ForegroundColor Red
    exit $LASTEXITCODE
}
Write-Host "✅ Go 后端编译成功！产物已直接输出至 dist/app/server/main" -ForegroundColor Green

# 4. 前端产物拷到二进制同级目录（服务端用 http.Dir("public") 提供静态文件）
Write-Host "`n[4/5] 📄 正在复制前端产物至 dist/app/server/public..." -ForegroundColor Yellow
if (!(Test-Path "public")) {
    Write-Host "❌ 未发现 'public' 目录，请检查 vite.config.ts 的 build.outDir！" -ForegroundColor Red
    exit 1
}
if (Test-Path "dist/app/server/public") {
    Remove-Item "dist/app/server/public" -Recurse -Force
}
Copy-Item -Path "public" -Destination "dist/app/server/public" -Recurse -Force
Write-Host "✅ 前端产物已复制至 dist/app/server/public" -ForegroundColor Green

# 5. 触发飞牛原生打包
Write-Host "`n[5/5] 📦 正在切换到 dist 目录调用 fnpack 构建安装包..." -ForegroundColor Yellow
if (Test-Path "dist") {
    $currentDir = Get-Location
    Set-Location "dist"
    
    fnpack build
    $fnpackStatus = $LASTEXITCODE
    
    Set-Location $currentDir
    
    if ($fnpackStatus -ne 0) {
        Write-Host "❌ fnpack 打包失败，请检查 dist 目录下的 manifest.json 等配置是否正确！" -ForegroundColor Red
        exit $fnpackStatus
    }
} else {
    Write-Host "❌ 未发现 'dist' 目录，请检查打包路径！" -ForegroundColor Red
    exit 1
}

# 大功告成
Write-Host "`n=============================================" -ForegroundColor Green
Write-Host "🎉 🎉 恭喜！5步流水线全流程打包圆满完成！" -ForegroundColor Green
Write-Host "📦 最终生成的 .fpk 安装包已直接躺在 dist/ 目录中。" -ForegroundColor Magenta
Write-Host "=============================================" -ForegroundColor Green