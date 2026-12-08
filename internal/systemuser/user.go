package systemuser

import (
	"fmt"
	"net/http"
	"os"
	"os/user"
	"strconv"
	"strings"
)

// SystemUser 表示当前飞牛网关认证对应的系统用户。
type SystemUser struct {
	UID       string
	Username  string
	Shell     string
	Loginable bool
}

// ResolveGatewayUser 根据飞牛统一网关注入的 UID 获取系统用户信息。
func ResolveGatewayUser(r *http.Request) (*SystemUser, error) {
	// 直接使用飞牛统一网关的请求头
	uid := strings.TrimSpace(r.Header.Get("X-Trim-Userid"))
	if uid == "" {
		// 本地开发没有网关，用 FNTERM_DEV_USER 模拟一个"已登录用户"。
		if dev := strings.TrimSpace(os.Getenv("FNTERM_DEV_USER")); dev != "" {
			return resolveDevUser(dev)
		}

		return nil, fmt.Errorf("缺少 X-Trim-Userid 请求头")
	}

	// 根据 UID 查询系统用户。
	u, err := user.LookupId(uid)
	if err != nil {
		return nil, fmt.Errorf("查询系统用户失败: %w", err)
	}

	// 从 /etc/passwd 获取用户配置的登录 Shell。
	shell, err := lookupUserShell(u.Username)
	if err != nil {
		return nil, fmt.Errorf("查询用户 Shell 失败: %w", err)
	}

	// 判断该 Shell 是否允许登录。
	loginable, err := isValidLoginShell(shell)
	if err != nil {
		return nil, fmt.Errorf("检查登录 Shell 失败: %w", err)
	}

	return &SystemUser{
		UID:       u.Uid,
		Username:  u.Username,
		Shell:     shell,
		Loginable: loginable,
	}, nil
}

func resolveDevUser(value string) (*SystemUser, error) {
	var (
		u   *user.User
		err error
	)

	if _, parseErr := strconv.Atoi(value); parseErr == nil {
		u, err = user.LookupId(value)
	} else {
		u, err = user.Lookup(value)
	}

	if err != nil {
		return nil, fmt.Errorf("FNTERM_DEV_USER 解析失败: %w", err)
	}

	shell, err := lookupUserShell(u.Username)
	if err != nil || shell == "" {
		shell = "/bin/bash"
	}

	if ok, _ := isValidLoginShell(shell); !ok {
		shell = "/bin/bash"
	}

	return &SystemUser{
		UID:       u.Uid,
		Username:  u.Username,
		Shell:     shell,
		Loginable: true,
	}, nil
}

// lookupUserShell 从 /etc/passwd 获取用户配置的登录 Shell。
func lookupUserShell(username string) (string, error) {
	data, err := os.ReadFile("/etc/passwd")
	if err != nil {
		return "", fmt.Errorf("读取 /etc/passwd 失败: %w", err)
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

	return "", fmt.Errorf("用户 %q 不存在于 /etc/passwd", username)
}

// isValidLoginShell 判断 Shell 是否存在于 /etc/shells 中。
func isValidLoginShell(shell string) (bool, error) {
	if shell == "" {
		return false, nil
	}

	data, err := os.ReadFile("/etc/shells")
	if err != nil {
		return false, fmt.Errorf("读取 /etc/shells 失败: %w", err)
	}

	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)

		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		if line == shell {
			return true, nil
		}
	}

	return false, nil
}
