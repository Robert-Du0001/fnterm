import { useEffect, useState } from "react";
import Login from "@/components/Login";
import Term from "@/components/Term";
import { toast } from "@/components/ui/toast";

interface LoginInfoMessage {
  type: "login_info";
  username: string;
  loginable: boolean;
  message?: string;
}

interface LoginResultMessage {
  type: "login_result";
  success: boolean;
  username?: string;
  message?: string;
}

type ServerMessage = LoginInfoMessage | LoginResultMessage;

const THEME_KEY = "fnterm-theme";

export default function App() {
  const [socket, setSocket] = useState<WebSocket | null>(null);

  const [socketReady, setSocketReady] = useState(false);
  const [loggedIn, setLoggedIn] = useState(false);

  const [username, setUsername] = useState("");
  const [loginable, setLoginable] = useState(false);
  const [loginError, setLoginError] = useState("");

  // 密码已发出、还在等后端验证（su/PAM）的那段时间
  const [submitting, setSubmitting] = useState(false);

  // 用于 WebSocket 断开后重新建立连接
  const [connectionKey, setConnectionKey] = useState(0);

  const [dark, setDark] = useState(() => {
    const theme = localStorage.getItem(THEME_KEY);

    if (theme === "dark") {
      document.documentElement.setAttribute("data-theme", "dark");
      return true;
    }

    document.documentElement.removeAttribute("data-theme");
    return false;
  });

  const toggleTheme = () => {
    const nextDark = !dark;

    setDark(nextDark);

    if (nextDark) {
      document.documentElement.setAttribute("data-theme", "dark");
      localStorage.setItem(THEME_KEY, "dark");
    } else {
      document.documentElement.removeAttribute("data-theme");
      localStorage.setItem(THEME_KEY, "light");
    }
  };

  useEffect(() => {
    let disposed = false;
    let shouldReconnect = true;

    const wsProtocol = window.location.protocol === "https:" ? "wss:" : "ws:";

    const ws = new WebSocket(
      `${wsProtocol}//${window.location.host}/app/fnterm/ws`,
    );

    ws.binaryType = "arraybuffer";

    const handleOpen = () => {
      if (disposed) {
        return;
      }

      console.log("WebSocket connected");

      setSocket(ws);
      setSocketReady(true);
    };

    const handleMessage = (event: MessageEvent) => {
      if (disposed) {
        return;
      }

      // 登录阶段只处理文本 JSON。
      if (typeof event.data !== "string") {
        return;
      }

      let data: ServerMessage;

      try {
        data = JSON.parse(event.data) as ServerMessage;
      } catch {
        console.error("WebSocket 消息解析失败:", event.data);
        return;
      }

      switch (data.type) {
        case "login_info":
          setUsername(data.username);
          setLoginable(data.loginable);

          if (!data.loginable) {
            shouldReconnect = false;
            setLoginError(data.message ?? "当前用户无法登录");
          } else {
            setLoginError("");
          }

          break;

        case "login_result":
          setSubmitting(false);

          if (data.success) {
            setLoggedIn(true);
            setLoginError("");
          } else {
            setLoginError(data.message ?? "登录失败");
          }

          break;
      }
    };

    const handleError = (event: Event) => {
      if (disposed) {
        return;
      }

      console.error("WebSocket error:", event);
    };

    const handleClose = () => {
      if (disposed) {
        return;
      }

      console.log("WebSocket closed");

      setSocket(null);
      setSocketReady(false);
      setSubmitting(false);

      setLoggedIn(false);

      if (shouldReconnect) {
        // 当前连接已经失效，重新执行 effect 建立新连接。
        setConnectionKey((value) => value + 1);
      }
    };

    ws.addEventListener("open", handleOpen);
    ws.addEventListener("message", handleMessage);
    ws.addEventListener("error", handleError);
    ws.addEventListener("close", handleClose);

    return () => {
      disposed = true;

      ws.removeEventListener("open", handleOpen);
      ws.removeEventListener("message", handleMessage);
      ws.removeEventListener("error", handleError);
      ws.removeEventListener("close", handleClose);

      ws.close();
    };
  }, [connectionKey]);

  useEffect(() => {
    if (!loginError) {
      return;
    }

    toast.add({
      type: "error",
      title: "发生错误",
      description: loginError,
    });
  }, [loginError]);

  const handleLogin = (password: string) => {
    if (!socket || socket.readyState !== WebSocket.OPEN) {
      setLoginError("终端连接尚未建立");
      return;
    }

    if (!loginable) {
      setLoginError("当前用户无法登录");
      return;
    }

    if (!password) {
      setLoginError("请输入密码");
      return;
    }

    // 切到"登录中"：从密码发出到收到 login_result 之间不允许再点
    setLoginError("");
    setSubmitting(true);

    socket.send(
      JSON.stringify({
        type: "login",
        password,
      }),
    );
  };

  // 按钮的忙碌态：先等 WebSocket 建连，再等后端验证密码
  const loginLoading = !socketReady
    ? "connecting"
    : submitting
      ? "submitting"
      : null;

  if (!loggedIn) {
    return (
      <Login
        username={username}
        loginable={loginable}
        loading={loginLoading}
        dark={dark}
        toggleTheme={toggleTheme}
        onLogin={handleLogin}
      />
    );
  }

  if (!socket) {
    return null;
  }

  return <Term socket={socket} dark={dark} />;
}
