package main

import (
	"log"
	"net"
	"net/http"
	"os"
	"strings"

	"fnterm/internal/buildinfo"
	"fnterm/internal/server"
)

const socketPath = "../app.sock"

func main() {
	// 打印构建渠道，方便确认装的是哪个包。
	log.Printf(
		"构建渠道: %s (记住密码: %t)",
		buildinfo.Name(),
		buildinfo.RememberPassword(),
	)

	// 本地开发：没有飞牛网关，直接监听 TCP。
	// 需要配合 FNTERM_DEV_USER 使用，二者都只在开发时设置。
	if addr := strings.TrimSpace(os.Getenv("FNTERM_DEV_ADDR")); addr != "" {
		log.Printf("fnterm dev server listening on tcp: %s", addr)
		log.Printf("浏览器打开 http://%s/app/fnterm/", addr)

		if err := http.ListenAndServe(addr, server.NewHandler()); err != nil {
			log.Fatal(err)
		}

		return
	}

	// 清理上次运行遗留的 Unix Socket 文件。
	if err := os.Remove(socketPath); err != nil &&
		!os.IsNotExist(err) {
		log.Fatal(err)
	}

	// 监听 Unix Socket。
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		log.Fatal(err)
	}
	defer listener.Close()

	if err := os.Chmod(socketPath, 0777); err != nil {
		log.Println("设置 socket 权限失败:", err)
	}

	log.Println("fnterm server listening on unix:", socketPath)

	// 启动 HTTP 服务。
	if err := http.Serve(listener, server.NewHandler()); err != nil {
		log.Fatal(err)
	}
}
