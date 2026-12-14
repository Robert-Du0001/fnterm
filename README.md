# fnterm

fnterm 是专为飞牛 NAS 设计的 Web 终端应用，让你可以直接在浏览器中访问 NAS 的 Linux Shell。通过飞牛统一网关识别当前用户，登录后进入对应用户的 Shell，无需额外安装 SSH 客户端或其他终端工具。

## 功能说明

+ Web 终端：浏览器直接访问 NAS Shell。
+ 用户登录：自动识别飞牛当前登录用户，并进行密码验证。
+ Shell 连接：基于 Linux PTY，支持实时命令输入输出与终端控制。
+ 自适应终端：根据窗口大小自动调整终端行列。
+ 主题切换：支持 Dark / Light 主题与 ANSI 颜色适配。
+ 多用户：每位用户使用独立的系统 Shell。
+ 记住密码：登录时可勾选，关闭浏览器后再打开自动登录。
+ 多窗口：终端页支持新建 / 关闭多个标签，每个标签是独立的 Shell 会话。

## 安全说明

密码明文不会写入磁盘，前端也不保存密码。（以下适用于默认的 `full` 渠道）

+ 服务端内存中保存的是 **AES-256-GCM 密文**，密钥在进程启动时随机生成；
  应用重启后密钥变化，之前保存的密码全部失效，需要重新输入。
+ 登录成功后（无论是否勾选"记住密码"）都会在内存中缓存密文，
  用于点 `+` 新建窗口时免输密码；所有窗口关闭后是否保留，由"记住密码"决定：
  + 勾选：保留，关闭浏览器后再打开自动登录；
  + 不勾选：所有连接断开后立即删除，下次打开需要重新输入密码。
+ 在最后一个窗口按 `Ctrl+D`（或 `exit`）、或关闭最后一个标签，视为**退出登录**，
  会立即清除缓存并回到密码页。
+ 由于支持免密登录，只要飞牛账号的登录态有效，打开本应用就能直接进入该账号的 Shell。
  如果这不符合你的安全预期，请不要勾选"记住密码"，并在使用后关闭所有窗口。

## 特别说明
这不是使用的 SSH ，所以如果用户没有登录 Shell 的权限则无法登录。
飞牛默认非管理员用户没有 Shell ，但是管理员可以通过终端给此用户手动设置。
具体设置参考：[给用户分配 Shell](https://code-stardust.top/projects/fnterm/assign-shell-to-users)

## 构建渠道

同一份代码可以打出两种包，区别只在"记住密码 / 自动登录"，多窗口都保留：

| 渠道 | 编译方式 | 记住密码 / 自动登录 | 多窗口 |
| --- | --- | --- | --- |
| `full`（默认） | `.\publish.ps1` | 有 | 有，新窗口免输密码 |
| `store` | `.\publish.ps1 -Store` | 无 | 有，但每开一个新窗口都要重新登录 |

`store` 渠道通过编译期常量（`-ldflags -X fnterm/internal/buildinfo.Channel=store`）关闭该能力：
服务端根本不缓存密码，前端也不显示"记住密码"选项。**运行时没有任何环境变量能把它打开。**

## 本地测试（非飞牛环境）

提供快速本地（非飞牛环境）测试方式

```sh
pnpm run build
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o tmp/fnterm-dev .

# 非飞牛环境测试时，可以使用以下命令开启服务
FNTERM_DEV_ADDR=127.0.0.1:8080 FNTERM_DEV_USER=fntermtest ./tmp/fnterm-dev

# 想验证商店版行为，需要按商店渠道重新编译一次（行为差异见启动日志）
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
  -ldflags "-X fnterm/internal/buildinfo.Channel=store" -o tmp/fnterm-store .
FNTERM_DEV_ADDR=127.0.0.1:8080 FNTERM_DEV_USER=fntermtest ./tmp/fnterm-store
```

## 相关链接

+ 开源地址：[Robert-Du0001/fnterm](https://github.com/Robert-Du0001/fnterm)
+ 官方文档：[飞牛终端 · 代码星尘](https://code-stardust.top/projects/fnterm)