package terminal

import (
	"bytes"
	"errors"
	"fmt"
	"time"
)

// ErrInvalidPassword 表示用户输入的密码错误。
var ErrInvalidPassword = errors.New("invalid password")

// ptySnippet 截取可以安全写入日志的认证输出。
//
// 密码发送之后，PTY 的输出可能包含密码回显，
// 因此此时只保留发送密码之前的快照。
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

// AuthenticatePTY 启动 PTY 后，通过 su 完成密码认证。
//
// 密码验证成功后，通过 marker 确认登录成功，并返回
// marker 后面的剩余终端输出。
func AuthenticatePTY(
	session *Session,
	password []byte,
) ([]byte, error) {
	if session == nil || session.ptmx == nil || session.cmd == nil {
		return nil, fmt.Errorf("PTY 会话未启动")
	}

	ptmx := session.ptmx
	cmd := session.cmd

	const marker = "__FNTERM_LOGIN_OK__"

	type result struct {
		leftover []byte
		err      error
	}

	resultCh := make(chan result, 1)

	go func() {
		buffer := make([]byte, 4096)
		var pending []byte
		var beforePassword []byte
		passwordSent := false

		for {
			n, err := ptmx.Read(buffer)

			if n > 0 {
				pending = append(pending, buffer[:n]...)

				// 等待 su 出现 Password: 提示。
				if !passwordSent &&
					bytes.Contains(pending, []byte("Password:")) {

					// 保存发送密码之前的输出快照。
					beforePassword = append(
						[]byte(nil),
						pending...,
					)

					// 复制一份再拼换行，避免写到调用方的切片上。
					line := append(append([]byte(nil), password...), '\n')

					if _, writeErr := ptmx.Write(line); writeErr != nil {
						clear(line)
						resultCh <- result{
							err: writeErr,
						}
						return
					}

					clear(line)

					passwordSent = true
				}

				// 检测密码错误。
				if passwordSent &&
					bytes.Contains(
						pending,
						[]byte("Authentication failure"),
					) {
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

				// 检测登录成功标记。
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

		return nil, fmt.Errorf(
			"登录超时（15s 内没等到 su 的任何提示）",
		)
	}
}
