package server

import (
	"net/http"
)

// NewHandler 创建应用的 HTTP Handler。
func NewHandler() http.Handler {
	mux := http.NewServeMux()

	// 前端静态资源。
	mux.Handle(
		"/app/fnterm/",
		http.StripPrefix(
			"/app/fnterm/",
			http.FileServer(http.Dir("public")),
		),
	)

	// WebSocket 终端接口。
	mux.HandleFunc(
		"/app/fnterm/ws",
		handleWebSocket,
	)

	return mux
}
