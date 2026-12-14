package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"

	"fnterm/internal/credential"
	"fnterm/internal/buildinfo"
	"fnterm/internal/protocol"
	"fnterm/internal/systemuser"
	"fnterm/internal/terminal"
)

// 超时时间，避免半死的连接一直占着 su / PTY。
const clientReadTimeout = 5 * time.Minute

// creds 保存"记住密码"的密文，只存在于当前进程内存。
// 每次启动生成新密钥，重启即全部失效。
var creds = mustCredentialCache()

// errLoggedOut 退出登录错误 用来区分"用户主动退出"和"网络断了"
var errLoggedOut = errors.New("client logout")

// mustCredentialCache 创建 GCM 实例
func mustCredentialCache() *credential.Cache {
	c, err := credential.New()
	if err != nil {
		log.Fatal("初始化密码缓存失败:", err)
	}

	return c
}

// writeJSON 向 WebSocket 发送 JSON 文本消息。
func writeJSON(
	ctx context.Context,
	conn *websocket.Conn,
	message any,
) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}

	return conn.Write(ctx, websocket.MessageText, data)
}

// readWithTimeout 读取一条客户端消息，并设置超时时间。
func readWithTimeout(
	ctx context.Context,
	conn *websocket.Conn,
	d time.Duration,
) (websocket.MessageType, []byte, error) {
	readCtx, cancel := context.WithTimeout(ctx, d)
	defer cancel()

	return conn.Read(readCtx)
}

// handleWebSocket 负责用户认证及终端 WebSocket 会话。
func handleWebSocket(w http.ResponseWriter, r *http.Request) {
	// 1. 获取飞牛网关当前用户。
	u, err := systemuser.ResolveGatewayUser(r)
	if err != nil {
		log.Println("获取网关用户失败:", err)
		http.Error(
			w,
			"failed to resolve user",
			http.StatusUnauthorized,
		)
		return
	}

	log.Printf(
		"网关用户: uid=%s username=%s shell=%s loginable=%t",
		u.UID,
		u.Username,
		u.Shell,
		u.Loginable,
	)

	// 2. 建立 WebSocket。
	conn, err := websocket.Accept(
		w,
		r,
		&websocket.AcceptOptions{
			InsecureSkipVerify: true,
		},
	)
	if err != nil {
		log.Println("WebSocket 连接失败:", err)
		return
	}

	defer func() {
		_ = conn.Close(websocket.StatusNormalClosure, "")
	}()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 3. 返回当前用户信息；有记住的密码时，顺带告诉前端"我先自动登录试试"。
	if !u.Loginable {
		if err := writeJSON(ctx, conn, protocol.LoginInfo{
			Type:      "login_info",
			Username:  u.Username,
			Loginable: false,
			Message:   "当前用户无法登录",
		}); err != nil {
			log.Println("发送登录状态失败:", err)
		}
		return
	}

	if err := writeJSON(ctx, conn, protocol.LoginInfo{
		Type:            "login_info",
		Username:        u.Username,
		Loginable:       true,
		Auto:            creds.Has(u.UID),
		RememberAllowed: buildinfo.RememberPassword(),
	}); err != nil {
		log.Println("发送用户信息失败:", err)
		return
	}

	var (
		session  *terminal.Session
		leftover []byte
	)

	// 4. 记住过密码：直接用密文登录一次，成功就不必再问密码。
	if pw, ok := creds.Load(u.UID); ok {
		session, leftover, err = startAuthenticatedSession(u, pw)
		clear(pw) // 明文只在这一次 su 中使用

		if err == nil {
			if werr := writeJSON(ctx, conn, protocol.LoginResult{
				Type:     "login_result",
				Success:  true,
				Auto:     true,
				Username: u.Username,
			}); werr != nil {
				session.Close()
				return
			}
		} else {
			// 密码被改过、账号被锁等情况：丢掉这份缓存，退回密码登录。
			log.Println("自动登录失败，已清除记住的密码:", err)
			creds.Delete(u.UID)

			session = nil
			leftover = nil

			if werr := writeJSON(ctx, conn, protocol.LoginInfo{
				Type:            "login_info",
				Username:        u.Username,
				Loginable:       true,
				RememberAllowed: buildinfo.RememberPassword(),
				Message:         "记住的密码已失效，请重新输入",
			}); werr != nil {
				return
			}
		}
	}

	// 5. 没有自动登录成功：等前端提交密码。
	if session == nil {
		session, leftover, err = waitForPassword(ctx, conn, u)
		if err != nil {
			log.Println("登录失败:", err)
			return
		}
	}

	creds.Acquire(u.UID)
	defer creds.Release(u.UID)

	defer session.Close()

	// 6. 等待 Term 准备完成。
	typ, data, err := readWithTimeout(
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

	var ready protocol.ClientMessage

	if err := json.Unmarshal(data, &ready); err != nil {
		log.Println("terminal_ready 解析失败:", err)
		return
	}

	if ready.Type != "terminal_ready" {
		log.Println("未知终端消息:", ready.Type)
		return
	}

	// 7. 设置最终的 PTY 窗口大小。
	if ready.Cols == 0 || ready.Rows == 0 {
		log.Println("非法终端尺寸:", ready.Cols, ready.Rows)

		_ = writeJSON(ctx, conn, protocol.LoginResult{
			Type:    "login_result",
			Success: false,
			Message: "终端尺寸非法",
		})
		return
	}

	if err := session.Resize(ready.Cols, ready.Rows); err != nil {
		log.Println("设置 PTY 大小失败:", err)
	}

	// 发送认证阶段遗留的终端输出。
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

	// 8. 正式进入终端通信阶段。
	//
	// 区分两种"结束"：
	//   - connGone：客户端断开/网络断/写不出去 → 只收尾，保留记住的密码
	//   - shellExit：shell 自己退出（exit / Ctrl+D）→ 清掉记住的密码
	connGone := make(chan error, 3)
	shellExit := make(chan error, 1)

	// WebSocket 心跳，防止反向代理因连接空闲而关闭会话。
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
					connGone <- err
					return
				}
			}
		}
	}()

	// WebSocket → PTY：接收终端输入及控制消息。
	go func() {
		for {
			typ, data, err := conn.Read(ctx)
			if err != nil {
				connGone <- err
				return
			}

			switch typ {
			case websocket.MessageBinary:
				// 二进制帧是原始键盘输入。
				if _, err := session.WriteInput(data); err != nil {
					connGone <- err
					return
				}

			case websocket.MessageText:
				// 文本帧是 JSON 控制消息。
				var msg protocol.ClientMessage

				if err := json.Unmarshal(data, &msg); err != nil {
					log.Println("控制消息解析失败:", err)
					continue
				}

				switch msg.Type {
				case "resize":
					if msg.Cols == 0 || msg.Rows == 0 {
						continue
					}

					if err := session.Resize(msg.Cols, msg.Rows); err != nil {
						log.Println("调整 PTY 大小失败:", err)
					}

				case "logout":
					if buildinfo.RememberPassword() {
						creds.Delete(u.UID)
						log.Printf("用户退出登录，已清除记住的密码: user=%s", u.Username)
					} else {
						log.Printf("用户退出登录: user=%s", u.Username)
					}
					connGone <- errLoggedOut
					return

				default:
					log.Println("未知控制消息:", msg.Type)
				}
			}
		}
	}()

	// PTY → WebSocket：发送终端输出。
	go func() {
		buffer := make([]byte, 32*1024)

		for {
			n, err := session.ReadOutput(buffer)

			if n > 0 {
				if writeErr := conn.Write(
					ctx,
					websocket.MessageBinary,
					buffer[:n],
				); writeErr != nil {
					connGone <- writeErr
					return
				}
			}

			if err != nil {
				// 客户端还连着，PTY 却读不到了 → shell 自己结束了
				shellExit <- err
				return
			}
		}
	}()

	// 任一通信方向或心跳异常，结束整个会话。
	select {
	case err := <-connGone:
		// 只是客户端走了：PTY 由 defer session.Close() 收尾，
		// 记住的密码继续保留，下次打开还能自动登录。
		if !errors.Is(err, errLoggedOut) {
			if buildinfo.RememberPassword() {
				log.Println("客户端断开，保留记住的密码:", err)
			} else {
				log.Println("客户端断开:", err)
			}
		}
	case err := <-shellExit: // 用户在终端里 exit / 按了 Ctrl+D
		// 商店版压根没有密码缓存，日志里也不要提，避免误导排查。
		if !buildinfo.RememberPassword() {
			log.Printf("shell 已退出: user=%s (%v)", u.Username, err)
		} else if creds.RefCount(u.UID) <= 1 {
			// 最后一个窗口被 Ctrl+D / exit 关掉，才算退出登录；
			// 还有别的窗口时不能删，否则它们再点"+"就要密码了。
			creds.Delete(u.UID)
			log.Printf(
				"shell 已退出，已清除记住的密码: user=%s (%v)",
				u.Username,
				err,
			)
		} else {
			log.Printf(
				"shell 已退出（其它窗口仍在，保留密码）: user=%s (%v)",
				u.Username,
				err,
			)
		}

		_ = writeJSON(ctx, conn, protocol.LoginResult{
			Type:    "login_result",
			Success: false,
			Reason:  "shell_exit",
			Message: "已退出终端",
		})
	}
}

// startAuthenticatedSession 启动 PTY 并用给定密码完成 su 认证。
// 成功返回 leftover（认证阶段已经读到的输出）；失败时负责关掉 PTY。
func startAuthenticatedSession(
	u *systemuser.SystemUser,
	password []byte,
) (*terminal.Session, []byte, error) {
	session, err := terminal.StartSession(u.Username, u.Shell)
	if err != nil {
		return nil, nil, err
	}

	leftover, err := terminal.AuthenticatePTY(session, password)
	if err != nil {
		session.Close()
		return nil, nil, err
	}

	return session, leftover, nil
}

// waitForPassword 等前端提交密码，认证成功后按 remember 决定是否记住。
func waitForPassword(
	ctx context.Context,
	conn *websocket.Conn,
	u *systemuser.SystemUser,
) (*terminal.Session, []byte, error) {
	typ, data, err := readWithTimeout(ctx, conn, clientReadTimeout)
	if err != nil {
		return nil, nil, err
	}

	if typ != websocket.MessageText {
		return nil, nil, fmt.Errorf("登录消息类型错误: %v", typ)
	}

	var login protocol.ClientMessage

	if err := json.Unmarshal(data, &login); err != nil {
		return nil, nil, err
	}

	if login.Type != "login" {
		_ = writeJSON(ctx, conn, protocol.LoginResult{
			Type:    "login_result",
			Success: false,
			Message: "非法登录请求",
		})
		return nil, nil, fmt.Errorf("非法登录消息类型: %q", login.Type)
	}

	if login.Password == "" {
		_ = writeJSON(ctx, conn, protocol.LoginResult{
			Type:    "login_result",
			Success: false,
			Message: "请输入密码",
		})
		return nil, nil, errors.New("密码为空")
	}

	// 移除换行，避免密码中的 CR/LF 被 PTY 当成提前回车。
	password := []byte(strings.NewReplacer(
		"\r", "",
		"\n", "",
	).Replace(login.Password))

	// 明文只在本次调用里存在：认证完、存完密文就清零。
	defer clear(password)

	session, leftover, err := startAuthenticatedSession(u, password)
	if err != nil {
		log.Println("认证失败:", err)

		message := "登录失败"
		if errors.Is(err, terminal.ErrInvalidPassword) {
			message = "密码错误"
		}

		_ = writeJSON(ctx, conn, protocol.LoginResult{
			Type:    "login_result",
			Success: false,
			Message: message,
		})
		return nil, nil, err
	}

	// 商店版不缓存密码；个人版无论是否勾选都缓存（用于 "+" 开新窗口）。
	if buildinfo.RememberPassword() {
		creds.SetKeep(u.UID, login.Remember)

		if err := creds.Store(u.UID, password); err != nil {
			log.Println("缓存密码失败:", err)
		}

		if login.Remember {
			log.Printf("已记住密码（下次自动登录）: user=%s", u.Username)
		} else {
			log.Printf("已缓存密码（仅本次使用）: user=%s", u.Username)
		}
	}

	if err := writeJSON(ctx, conn, protocol.LoginResult{
		Type:     "login_result",
		Success:  true,
		Username: u.Username,
	}); err != nil {
		session.Close()
		return nil, nil, err
	}

	return session, leftover, nil
}
