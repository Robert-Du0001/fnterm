package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"

	"fnterm/internal/protocol"
	"fnterm/internal/systemuser"
	"fnterm/internal/terminal"
)

// 超时时间，避免半死的连接一直占着 su / PTY。
const clientReadTimeout = 5 * time.Minute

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

	// 3. 返回当前用户信息。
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
		Type:      "login_info",
		Username:  u.Username,
		Loginable: true,
	}); err != nil {
		log.Println("发送用户信息失败:", err)
		return
	}

	// 4. 等待前端提交密码。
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

	var login protocol.ClientMessage

	if err := json.Unmarshal(data, &login); err != nil {
		log.Println("登录消息解析失败:", err)
		return
	}

	if login.Type != "login" {
		log.Println("非法登录消息类型:", login.Type)

		_ = writeJSON(ctx, conn, protocol.LoginResult{
			Type:    "login_result",
			Success: false,
			Message: "非法登录请求",
		})
		return
	}

	if login.Password == "" {
		_ = writeJSON(ctx, conn, protocol.LoginResult{
			Type:    "login_result",
			Success: false,
			Message: "请输入密码",
		})
		return
	}

	// 移除换行，避免密码中的 CR/LF 被 PTY 当成提前回车。
	password := strings.NewReplacer(
		"\r", "",
		"\n", "",
	).Replace(login.Password)

	// 5. 创建 PTY 终端会话。
	session, err := terminal.StartSession(
		u.Username,
		u.Shell,
	)
	if err != nil {
		log.Println("启动 PTY 失败:", err)

		_ = writeJSON(ctx, conn, protocol.LoginResult{
			Type:    "login_result",
			Success: false,
			Message: "启动终端失败",
		})
		return
	}

	defer session.Close()

	// 如果登录请求带有尺寸，先尝试设置初始窗口大小。
	if login.Cols > 0 && login.Rows > 0 {
		if err := session.Resize(login.Cols, login.Rows); err != nil {
			log.Println("设置初始 PTY 大小失败:", err)
		}
	}

	// 6. 通过 PTY 完成密码认证。
	leftover, err := terminal.AuthenticatePTY(
		session,
		password,
	)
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
		return
	}

	// 7. 告诉前端登录成功。
	if err := writeJSON(ctx, conn, protocol.LoginResult{
		Type:     "login_result",
		Success:  true,
		Username: u.Username,
	}); err != nil {
		log.Println("发送登录成功消息失败:", err)
		return
	}

	// 8. 等待 Term 准备完成。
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

	var ready protocol.ClientMessage

	if err := json.Unmarshal(data, &ready); err != nil {
		log.Println("terminal_ready 解析失败:", err)
		return
	}

	if ready.Type != "terminal_ready" {
		log.Println("未知终端消息:", ready.Type)
		return
	}

	// 9. 设置最终的 PTY 窗口大小。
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

	// 10. 正式进入终端通信阶段。
	errCh := make(chan error, 3)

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
					errCh <- err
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
				errCh <- err
				return
			}

			switch typ {
			case websocket.MessageBinary:
				// 二进制帧是原始键盘输入。
				if _, err := session.WriteInput(data); err != nil {
					errCh <- err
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
					errCh <- writeErr
					return
				}
			}

			if err != nil {
				errCh <- err
				return
			}
		}
	}()

	// 任一通信方向或心跳异常，结束整个会话。
	<-errCh
}
