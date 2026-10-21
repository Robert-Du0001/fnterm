package main

import (
	"log"
	"net"
	"net/http"
	"os"

	"fnterm/internal/server"
)

const socketPath = "../app.sock"

func main() {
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
