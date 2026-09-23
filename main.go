package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"os/exec"

	"os/user"

	"github.com/coder/websocket"
	"github.com/creack/pty"
)

// 文本帧（JSON）= 控制消息
// 二进制帧 = 终端数据（用户输入 / PTY 输出）
type ControlMessage struct {
	Type string `json:"type"`

	Cols uint16 `json:"cols,omitempty"`
	Rows uint16 `json:"rows,omitempty"`
}

func main() {
	http.Handle("/", http.FileServer(http.Dir("public")))

	http.HandleFunc("/ws", handleWebSocket)

	log.Println("WebSocket server listening on :8080")

	err := http.ListenAndServe(":8080", nil)
	if err != nil {
		log.Fatal(err)
	}
}

func handleWebSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		log.Println("WebSocket连接失败:", err)
		return
	}

	defer func() {
		_ = conn.CloseNow()
	}()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	uid := "1000"

	u, err := user.LookupId(uid)
	if err != nil {
		log.Println("查找用户失败:", err)
		return
	}

	cmd := exec.Command(
		"/bin/sh",
		"-c",
		`
			printf '\r\n'
			printf '\033[36m欢迎登录飞牛终端\033[0m\r\n'
			printf '用户: \033[32m%s\033[0m\r\n' "$1"
			printf '\r\n'
			printf '请先输入您的密码。\r\n'
			printf '\r\n'
			
			exec /usr/bin/su -s /bin/bash --session-command 'exec /bin/bash -l' "$1"
		`,
		"--",
		u.Username,
	)
	cmd.Dir = "/"

	cmd.Env = append(
		os.Environ(),
		"TERM=xterm-256color",
	)

	ptmx, err := pty.Start(cmd)
	if err != nil {
		log.Println("启动 PTY 失败:", err)
		return
	}

	defer func() {
		_ = ptmx.Close()

		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}

		_ = cmd.Wait()
	}()

	errCh := make(chan error, 2)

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
				var msg ControlMessage

				if err := json.Unmarshal(data, &msg); err != nil {
					log.Println("控制消息解析失败:", err)
					continue
				}

				switch msg.Type {
				case "resize":
					err := pty.Setsize(ptmx, &pty.Winsize{
						Rows: msg.Rows,
						Cols: msg.Cols,
					})

					if err != nil {
						log.Println("调整PTY大小失败:", err)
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

	// 任意一边结束，就结束整个 session
	<-errCh
	cancel()
}
