package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/creack/pty"
)

// 文本帧（JSON）= 控制消息
// 二进制帧 = 终端数据（用户输入 / PTY 输出）
type ClientMessage struct {
	Type string `json:"type"`

	Password string `json:"password,omitempty"`

	Cols uint16 `json:"cols,omitempty"`
	Rows uint16 `json:"rows,omitempty"`
}

type LoginInfo struct {
	Type      string `json:"type"`
	Username  string `json:"username"`
	Loginable bool   `json:"loginable"`
	Message   string `json:"message,omitempty"`
}

type LoginResult struct {
	Type     string `json:"type"`
	Success  bool   `json:"success"`
	Username string `json:"username,omitempty"`
	Message  string `json:"message,omitempty"`
}

const SOCKET_PATH = "../app.sock"

// 登录阶段客户端两次发言之间的最大间隔：连上不发、或密码框一直不动，
// 超时就断开，避免半死的连接一直占着 su / PTY。
const clientReadTimeout = 5 * time.Minute

var ErrInvalidPassword = errors.New("invalid password")

// 查询用户的登录 Shell
func lookupUserShell(username string) (string, error) {
	data, err := os.ReadFile("/etc/passwd")
	if err != nil {
		return "", err
	}

	for _, line := range strings.Split(string(data), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		fields := strings.SplitN(line, ":", 7)
		if len(fields) != 7 {
			continue
		}

		if fields[0] == username {
			return fields[6], nil
		}
	}

	return "", fmt.Errorf("用户 %q 不存在", username)
}

// 判断登录 Shell 是否允许登录
func isValidLoginShell(shell string) bool {
	data, err := os.ReadFile("/etc/shells")
	if err != nil {
		return false
	}

	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)

		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		if line == shell {
			return true
		}
	}

	return false
}

// 向 WebSocket 发送 JSON 文本消息
func writeJSON(
	ctx context.Context,
	conn *websocket.Conn,
	message any,
) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}

	return conn.Write(
		ctx,
		websocket.MessageText,
		data,
	)
}

// readWithTimeout 读一条客户端消息，超过 d 还没来就放弃这次读取
// （coder/websocket 在 ctx 超时时会直接关掉连接）。
func readWithTimeout(
	ctx context.Context,
	conn *websocket.Conn,
	d time.Duration,
) (websocket.MessageType, []byte, error) {
	readCtx, cancel := context.WithTimeout(ctx, d)
	defer cancel()

	return conn.Read(readCtx)
}

// ptySnippet 截出可以安全写进日志的那段认证输出。
//
// 密码发出去之后的输出可能带着密码回显，所以那时只取发送前的快照；
// 密码还没发出去（比如 su 根本没起来）时，整段都是安全的。
func ptySnippet(
	pending []byte,
	beforePassword []byte,
	passwordSent bool,
) []byte {
	if passwordSent {
		pending = beforePassword
	}

	const limit = 512

	if len(pending) > limit {
		return pending[:limit]
	}

	return pending
}

// 登录终端
//
// 启动 su，通过 PTY 完成密码认证。
// 认证成功后通过 marker 判断登录成功。
func authenticatePTY(
	ptmx *os.File,
	cmd *exec.Cmd,
	password string,
) ([]byte, error) {
	const marker = "__FNTERM_LOGIN_OK__"

	type result struct {
		leftover []byte
		err      error
	}

	resultCh := make(chan result, 1)

	go func() {
		buffer := make([]byte, 4096)
		var pending []byte

		// 密码写出去之前的输出快照，失败时用来记日志（不含密码回显）。
		var beforePassword []byte

		passwordSent := false

		for {
			n, err := ptmx.Read(buffer)

			if n > 0 {
				pending = append(pending, buffer[:n]...)

				// 等待 su 出现 Password:
				if !passwordSent &&
					bytes.Contains(pending, []byte("Password:")) {

					beforePassword = append(
						[]byte(nil),
						pending...,
					)

					if _, writeErr := ptmx.Write(
						append([]byte(password), '\n'),
					); writeErr != nil {
						resultCh <- result{
							err: writeErr,
						}
						return
					}

					passwordSent = true
				}

				// 密码错误
				if passwordSent &&
					bytes.Contains(pending, []byte("Authentication failure")) {

					resultCh <- result{
						err: fmt.Errorf(
							"%w: su 输出 %q",
							ErrInvalidPassword,
							ptySnippet(
								pending,
								beforePassword,
								passwordSent,
							),
						),
					}

					return
				}

				// su 认证成功后执行的 marker
				if index := bytes.Index(
					pending,
					[]byte(marker),
				); index >= 0 {
					leftover := append(
						[]byte(nil),
						pending[index+len(marker):]...,
					)

					resultCh <- result{
						leftover: leftover,
					}
					return
				}
			}

			if err != nil {
				resultCh <- result{
					err: fmt.Errorf(
						"认证失败: %w (su 输出 %q)",
						err,
						ptySnippet(
							pending,
							beforePassword,
							passwordSent,
						),
					),
				}
				return
			}
		}
	}()

	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()

	select {
	case result := <-resultCh:
		return result.leftover, result.err

	case <-timer.C:
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}

		// 既没等到 Password: / Authentication failure，也没等到 marker：
		// 一般是 su 根本没起来（账号被锁、PAM 配置异常），或者前端没把密码送到。
		return nil, fmt.Errorf(
			"登录超时（15s 内没等到 su 的任何提示）",
		)
	}
}

func main() {
	http.Handle(
		"/app/fnterm/",
		http.StripPrefix(
			"/app/fnterm/",
			http.FileServer(http.Dir("public")),
		),
	)

	http.HandleFunc(
		"/app/fnterm/ws",
		handleWebSocket,
	)

	// 上次没退干净会留下 socket 文件，
	// 不删除的话 bind 会报 address already in use。
	if err := os.Remove(SOCKET_PATH); err != nil &&
		!os.IsNotExist(err) {
		log.Fatal(err)
	}

	listener, err := net.Listen("unix", SOCKET_PATH)
	if err != nil {
		log.Fatal(err)
	}

	if err := os.Chmod(SOCKET_PATH, 0777); err != nil {
		log.Println("设置 socket 权限失败:", err)
	}

	log.Println(
		"fnterm server listening on unix:",
		SOCKET_PATH,
	)

	if err := http.Serve(listener, nil); err != nil {
		log.Fatal(err)
	}
}

func handleWebSocket(w http.ResponseWriter, r *http.Request) {
	// -------------------------
	// 1. 获取飞牛统一网关当前用户
	// -------------------------

	uid := r.Header.Get("X-Trim-Userid")

	if uid == "" {
		log.Println("缺少 X-Trim-Userid 请求头")
		http.Error(
			w,
			"missing X-Trim-Userid",
			http.StatusUnauthorized,
		)
		return
	}

	u, err := user.LookupId(uid)
	if err != nil {
		log.Println("查找用户失败:", err)

		http.Error(
			w,
			"lookup user failed",
			http.StatusUnauthorized,
		)
		return
	}

	log.Printf(
		"网关用户: uid=%s username=%s",
		u.Uid,
		u.Username,
	)

	// -------------------------
	// 2. 检查用户 Shell
	// -------------------------

	shell, err := lookupUserShell(u.Username)
	if err != nil {
		log.Println("查询用户 Shell 失败:", err)

		// 这里还没 Accept，用 HTTP 状态码回，前端不用去猜"为什么断了"。
		http.Error(
			w,
			"lookup shell failed",
			http.StatusInternalServerError,
		)

		return
	}

	log.Printf(
		"用户=%s Shell=%s",
		u.Username,
		shell,
	)

	// -------------------------
	// 3. 建立 WebSocket
	// -------------------------

	// 这里跳过 Origin 校验。
	// fnOS 统一网关反代后，Origin 和 Host 可能不是同一个值。
	conn, err := websocket.Accept(
		w,
		r,
		&websocket.AcceptOptions{
			InsecureSkipVerify: true,
		},
	)
	if err != nil {
		log.Println("WebSocket连接失败:", err)
		return
	}

	defer func() {
		// 走正常关闭握手，前端才能把"用户退出"和"连接断了"区分开。
		_ = conn.Close(websocket.StatusNormalClosure, "")
	}()

	ctx, cancel := context.WithCancel(
		context.Background(),
	)
	defer cancel()

	// -------------------------
	// 4. 返回当前登录用户信息
	// -------------------------

	if !isValidLoginShell(shell) {
		err := writeJSON(ctx, conn, LoginInfo{
			Type:      "login_info",
			Username:  u.Username,
			Loginable: false,
			Message:   "当前用户无法登录",
		})

		if err != nil {
			log.Println("发送登录状态失败:", err)
		}

		return
	}

	if err := writeJSON(ctx, conn, LoginInfo{
		Type:      "login_info",
		Username:  u.Username,
		Loginable: true,
	}); err != nil {
		log.Println("发送用户信息失败:", err)
		return
	}

	// -------------------------
	// 5. 等待前端提交密码
	// -------------------------

	typ, data, err := readWithTimeout(
		ctx,
		conn,
		clientReadTimeout,
	)
	if err != nil {
		log.Println("读取登录消息失败:", err)
		return
	}

	if typ != websocket.MessageText {
		log.Println("登录消息类型错误:", typ)
		return
	}

	var login ClientMessage

	if err := json.Unmarshal(data, &login); err != nil {
		log.Println("登录消息解析失败:", err)
		return
	}

	if login.Type != "login" {
		log.Println("非法登录消息类型:", login.Type)

		_ = writeJSON(ctx, conn, LoginResult{
			Type:    "login_result",
			Success: false,
			Message: "非法登录请求",
		})

		return
	}

	if login.Password == "" {
		_ = writeJSON(ctx, conn, LoginResult{
			Type:    "login_result",
			Success: false,
			Message: "请输入密码",
		})
		return
	}

	// 密码里不可能出现换行，去掉 CR/LF 免得被 tty 当成提前回车。
	password := strings.NewReplacer(
		"\r", "",
		"\n", "",
	).Replace(login.Password)

	// -------------------------
	// 6. 启动 su + PTY
	// -------------------------

	// 注意 su 的 -s 指的是"跑 --session-command 那串引导脚本"的解释器，不是会话 shell：
	// 引导脚本里用了 exec -a / ${VAR##*/} 这些 bash 语法，所以这里固定 /bin/bash。
	// 用户真正的登录 shell 是引导脚本最后 exec 出来的那个（$FNTERM_SHELL，取自 passwd）。
	cmd := exec.Command(
		"/bin/sh",
		"-c",
		`
exec /usr/bin/su -s /bin/bash --session-command '
printf "__FNTERM_LOGIN_OK__"
unset LC_ALL
[ -n "$FNTERM_LANG" ] && export LANG="$FNTERM_LANG"
exec -a "-${FNTERM_SHELL##*/}" "$FNTERM_SHELL"
' "$1"
`,
		"--",
		u.Username,
	)

	// 用户没有真实 home 的情况下，从 / 开始。
	cmd.Dir = "/"

	cmd.Env = append(
		os.Environ(),
		"TERM=xterm-256color",

		// 用用户自己在 passwd 里的 shell，并以 argv[0] 带 "-" 的方式起 ——
		// 这就是 login(1) 的登录态写法，sh/dash 不认 -l，但所有 shell 都认这个。
		"FNTERM_SHELL="+shell,

		// su / PAM 的提示语是 gettext 本地化的，上面要匹配 "Password:" /
		// "Authentication failure"，所以这一段钉成 C locale；用户原来的 LANG
		// 借 FNTERM_LANG 带进去，进 shell 前还原（否则中文文件名会被 ls 转义）。
		"FNTERM_LANG="+os.Getenv("LANG"),
		"LC_ALL=C",
	)

	ptmx, err := pty.Start(cmd)
	if err != nil {
		log.Println("启动 PTY 失败:", err)

		_ = writeJSON(ctx, conn, LoginResult{
			Type:    "login_result",
			Success: false,
			Message: "启动终端失败",
		})

		return
	}

	// 登录消息里带了尺寸就先设一次，免得登录前的输出按默认 80x24 排版；
	// 前端稍后还会在 terminal_ready 里再报一次，那次是权威值。
	if login.Cols > 0 && login.Rows > 0 {
		if err := pty.Setsize(
			ptmx,
			&pty.Winsize{
				Cols: login.Cols,
				Rows: login.Rows,
			},
		); err != nil {
			log.Println("设置初始 PTY 大小失败:", err)
		}
	}

	defer func() {
		_ = ptmx.Close()

		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}

		_ = cmd.Wait()
	}()

	// -------------------------
	// 7. Go 自动完成密码认证
	// -------------------------

	leftover, err := authenticatePTY(
		ptmx,
		cmd,
		password,
	)

	if err != nil {
		// err 里带着 su 的脱敏输出片段，失败原因不能只留在内存里。
		log.Println("认证失败:", err)

		message := "登录失败"

		if errors.Is(err, ErrInvalidPassword) {
			message = "密码错误"
		}

		_ = writeJSON(ctx, conn, LoginResult{
			Type:    "login_result",
			Success: false,
			Message: message,
		})

		return
	}

	// -------------------------
	// 8. 告诉前端登录成功
	// -------------------------

	if err := writeJSON(ctx, conn, LoginResult{
		Type:     "login_result",
		Success:  true,
		Username: u.Username,
	}); err != nil {
		log.Println("发送登录成功消息失败:", err)
		return
	}

	// -------------------------
	// 9. 等待 Term 准备完成
	// -------------------------

	typ, data, err = readWithTimeout(
		ctx,
		conn,
		clientReadTimeout,
	)
	if err != nil {
		log.Println("读取 terminal_ready 失败:", err)
		return
	}

	if typ != websocket.MessageText {
		log.Println("terminal_ready 消息类型错误:", typ)
		return
	}

	var ready ClientMessage

	if err := json.Unmarshal(data, &ready); err != nil {
		log.Println("terminal_ready 解析失败:", err)
		return
	}

	if ready.Type != "terminal_ready" {
		log.Println("未知终端消息:", ready.Type)
		return
	}

	// -------------------------
	// 10. 设置 PTY 初始大小
	// -------------------------

	if ready.Cols == 0 || ready.Rows == 0 {
		log.Println("非法终端尺寸:", ready.Cols, ready.Rows)

		_ = writeJSON(ctx, conn, LoginResult{
			Type:    "login_result",
			Success: false,
			Message: "终端尺寸非法",
		})

		return
	}

	if err := pty.Setsize(
		ptmx,
		&pty.Winsize{
			Cols: ready.Cols,
			Rows: ready.Rows,
		},
	); err != nil {
		log.Println("设置初始 PTY 大小失败:", err)
	}

	// 登录成功后，认证阶段留下的 PTY 输出发给前端。
	if len(leftover) > 0 {
		if err := conn.Write(
			ctx,
			websocket.MessageBinary,
			leftover,
		); err != nil {
			log.Println("发送剩余 PTY 输出失败:", err)
			return
		}
	}

	// -------------------------
	// 11. 正式进入终端阶段
	// -------------------------

	// 3 个发送者（WS→PTY、PTY→WS、心跳），缓冲必须够，
	// 否则先退出的 goroutine 可能在 send 上永久阻塞。
	errCh := make(chan error, 3)

	// 终端经常长时间没有数据，代理的 read timeout（nginx 默认 60s）会把连接
	// 掐掉；用 ping 把连接喂住，顺便探活。
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return

			case <-ticker.C:
				pingCtx, cancelPing := context.WithTimeout(
					ctx,
					10*time.Second,
				)

				err := conn.Ping(pingCtx)
				cancelPing()

				if err != nil {
					errCh <- err
					return
				}
			}
		}
	}()

	// WebSocket → PTY
	go func() {
		for {
			typ, data, err := conn.Read(ctx)
			if err != nil {
				errCh <- err
				return
			}

			switch typ {
			// 用户输入：原始字节，直接写进 PTY
			case websocket.MessageBinary:
				if _, err := ptmx.Write(data); err != nil {
					errCh <- err
					return
				}

			// 控制消息：JSON
			case websocket.MessageText:
				var msg ClientMessage

				if err := json.Unmarshal(data, &msg); err != nil {
					log.Println("控制消息解析失败:", err)
					continue
				}

				switch msg.Type {
				case "resize":
					if msg.Cols == 0 || msg.Rows == 0 {
						continue
					}

					if err := pty.Setsize(
						ptmx,
						&pty.Winsize{
							Rows: msg.Rows,
							Cols: msg.Cols,
						},
					); err != nil {
						log.Println("调整 PTY 大小失败:", err)
					}

				default:
					log.Println("未知控制消息:", msg.Type)
				}
			}
		}
	}()

	// PTY → WebSocket
	go func() {
		buffer := make([]byte, 32*1024)

		for {
			n, err := ptmx.Read(buffer)

			if n > 0 {
				if err := conn.Write(
					ctx,
					websocket.MessageBinary,
					buffer[:n],
				); err != nil {
					errCh <- err
					return
				}
			}

			if err != nil {
				errCh <- err
				return
			}
		}
	}()

	// 任意一边结束，就结束整个 session。
	<-errCh
	cancel()
}
