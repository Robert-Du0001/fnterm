package buildinfo

// Channel 是构建渠道，由打包脚本在编译时通过 -ldflags 注入：
//
//	go build -ldflags "-X fnterm/internal/buildinfo.Channel=store"
//
// 取值：
//   - "full"（默认）：个人版，支持"记住密码 / 自动登录"；
//   - "store"：商店版，不缓存密码、不提供自动登录，其余功能保持一致。
//
// 注意：这是编译期常量，运行时没有任何环境变量能改变它。
// 商店包里不存在"打开该功能"的开关。
var Channel = "full"

// RememberPassword 表示当前构建是否允许"记住密码 / 自动登录"。
//
// 商店版（store）返回 false：服务端不缓存密码，前端也不展示相关选项，
// 但多窗口仍然可用，只是每开一个新窗口都要重新登录。
func RememberPassword() bool {
	return Channel != "store"
}

// Name 返回当前渠道，用于启动日志。
func Name() string {
	if Channel == "store" {
		return "store"
	}

	return "full"
}
