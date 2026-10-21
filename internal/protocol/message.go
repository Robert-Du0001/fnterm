package protocol

// ClientMessage 表示客户端发送的控制消息。
//
// 文本帧使用 JSON 格式；二进制帧用于传输终端原始数据。
type ClientMessage struct {
	Type     string `json:"type"`
	Password string `json:"password,omitempty"`
	Cols     uint16 `json:"cols,omitempty"`
	Rows     uint16 `json:"rows,omitempty"`
}

// LoginInfo 表示服务器返回的当前用户信息。
type LoginInfo struct {
	Type      string `json:"type"`
	Username  string `json:"username"`
	Loginable bool   `json:"loginable"`
	Message   string `json:"message,omitempty"`
}

// LoginResult 表示登录认证结果。
type LoginResult struct {
	Type     string `json:"type"`
	Success  bool   `json:"success"`
	Username string `json:"username,omitempty"`
	Message  string `json:"message,omitempty"`
}
