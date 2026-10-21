# fnterm

fnterm 是专为飞牛 NAS 设计的 Web 终端应用，让你可以直接在浏览器中访问 NAS 的 Linux Shell。通过飞牛统一网关识别当前用户，登录后进入对应用户的 Shell，无需额外安装 SSH 客户端或其他终端工具。

## 功能说明

+ Web 终端：浏览器直接访问 NAS Shell。
+ 用户登录：自动识别飞牛当前登录用户，并进行密码验证。
+ Shell 连接：基于 Linux PTY，支持实时命令输入输出与终端控制。
+ 自适应终端：根据窗口大小自动调整终端行列。
+ 主题切换：支持 Dark / Light 主题与 ANSI 颜色适配。
+ 多用户：每位用户使用独立的系统 Shell。

## 特别说明
这不是使用的 SSH ，所以如果用户没有登录 Shell 的权限则无法登录。
飞牛默认非管理员用户没有 Shell ，但是管理员可以通过终端给此用户手动设置。
具体设置参考：[给用户分配 Shell](https://code-stardust.top/projects/fnterm/assign-shell-to-users)

## 相关链接

+ 开源地址：[Robert-Du0001/fnterm](https://github.com/Robert-Du0001/fnterm)
+ 官方文档：[飞牛终端 · 代码星尘](https://code-stardust.top/projects/fnterm)