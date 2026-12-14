package protocol

// ClientMessage 表示客户端发送的控制消息。
//
// 文本帧使用 JSON 格式；二进制帧用于传输终端原始数据。
type ClientMessage struct {
	Type     string `json:"type"`
	Password string `json:"password,omitempty"`
	Remember bool   `json:"remember,omitempty"` // 登录时是否记住密码
	Cols     uint16 `json:"cols,omitempty"`
	Rows     uint16 `json:"rows,omitempty"`
}

// LoginInfo 表示服务器返回的当前用户信息。
type LoginInfo struct {
	Type      string `json:"type"`
	Username  string `json:"username"`
	Loginable bool   `json:"loginable"`
	Auto      bool   `json:"auto,omitempty"` // 服务端已记住密码，正在自动登录
	// RememberAllowed 表示当前构建是否支持"记住密码"。
	// 商店版为 false，前端据此隐藏勾选项。
	RememberAllowed bool   `json:"remember_allowed,omitempty"`
	Message         string `json:"message,omitempty"`
}

// LoginResult 表示登录认证结果。
type LoginResult struct {
	Type     string `json:"type"`
	Success  bool   `json:"success"`
	Auto     bool   `json:"auto,omitempty"` // 这条成功是自动登录得来的
	Username string `json:"username,omitempty"`
	Message  string `json:"message,omitempty"`
	Reason   string `json:"reason,omitempty"` // shell_exit 表示用户主动退出终端
}
