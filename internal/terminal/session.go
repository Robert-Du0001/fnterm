package terminal

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"

	"github.com/creack/pty"
)

// Session 表示一个基于 PTY 的终端会话。
type Session struct {
	cmd       *exec.Cmd
	ptmx      *os.File
	closeOnce sync.Once
}

// StartSession 启动指定系统用户的 Shell 终端。
func StartSession(username, shell string) (*Session, error) {
	cmd := exec.Command(
		"/bin/sh",
		"-c",
		`
exec ${FNTERM_SU:-/usr/bin/su} -s /bin/bash --session-command '
printf "__FNTERM_LOGIN_OK__"
unset LC_ALL
[ -n "$FNTERM_LANG" ] && export LANG="$FNTERM_LANG"
exec -a "-${FNTERM_SHELL##*/}" "$FNTERM_SHELL"
' "$1"
`,
		"--",
		username,
	)

	// 没有可用的用户 Home 时，从根目录启动。
	cmd.Dir = "/"

	cmd.Env = append(
		os.Environ(),
		"TERM=xterm-256color",
		"FNTERM_SHELL="+shell,
		"FNTERM_LANG="+os.Getenv("LANG"),
		"LC_ALL=C",
		"FNTERM_SU="+suPath(),
	)

	ptmx, err := pty.Start(cmd)
	if err != nil {
		return nil, fmt.Errorf("启动 PTY 失败: %w", err)
	}

	return &Session{
		cmd:  cmd,
		ptmx: ptmx,
	}, nil
}

// Resize 调整终端窗口大小。
func (s *Session) Resize(cols, rows uint16) error {
	if s == nil || s.ptmx == nil {
		return os.ErrClosed
	}

	if cols == 0 || rows == 0 {
		return fmt.Errorf("非法终端尺寸: cols=%d rows=%d", cols, rows)
	}

	if err := pty.Setsize(s.ptmx, &pty.Winsize{
		Cols: cols,
		Rows: rows,
	}); err != nil {
		return fmt.Errorf("调整 PTY 大小失败: %w", err)
	}

	return nil
}

// WriteInput 将前端的终端输入写入 PTY。
func (s *Session) WriteInput(data []byte) (int, error) {
	if s == nil || s.ptmx == nil {
		return 0, os.ErrClosed
	}

	return s.ptmx.Write(data)
}

// ReadOutput 读取 PTY 输出。
func (s *Session) ReadOutput(buffer []byte) (int, error) {
	if s == nil || s.ptmx == nil {
		return 0, os.ErrClosed
	}

	return s.ptmx.Read(buffer)
}

// Close 关闭终端并清理子进程。
// 可以重复调用，不会重复执行清理流程。
func (s *Session) Close() {
	if s == nil {
		return
	}

	s.closeOnce.Do(func() {
		if s.ptmx != nil {
			_ = s.ptmx.Close()
		}

		if s.cmd != nil && s.cmd.Process != nil {
			_ = s.cmd.Process.Kill()
		}

		if s.cmd != nil {
			_ = s.cmd.Wait()
		}
	})
}

// suPath 返回 su 的路径。不同发行版位置不同，本地开发可用 FNTERM_SU_PATH 指定。
func suPath() string {
	if p := strings.TrimSpace(os.Getenv("FNTERM_SU_PATH")); p != "" {
		return p
	}

	for _, candidate := range []string{"/usr/bin/su", "bin/su"} {
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}

	return "/usr/bin/su"
}
