import { Loader2, Moon, Sun } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import Login from "@/components/Login";
import TabBar from "@/components/TabBar";
import Term from "@/components/Term";
import { Button } from "@/components/ui/button";
import { toast } from "@/components/ui/toast";

type Phase = "connecting" | "auto" | "login" | "terminal";

interface Tab {
  id: string;
  socket: WebSocket;
  phase: Phase;
  username: string;
  loginable: boolean;
  submitting: boolean;
  /** 服务端是否支持"记住密码"（商店版为 false） */
  rememberAllowed: boolean;
}

interface ServerEvent {
  type?: string;
  success?: boolean;
  auto?: boolean;
  username?: string;
  loginable?: boolean;
  remember_allowed?: boolean;
  message?: string;
  reason?: string;
}

const THEME_KEY = "fnterm-theme";
const REMEMBER_KEY = "fnterm-remember";

// 不用 crypto.randomUUID：局域网 http 不是安全上下文，那个 API 不存在
let tabSeq = 0;
const nextTabId = () => {
  tabSeq += 1;
  return `t${Date.now().toString(36)}-${tabSeq}`;
};

function waitClosed(socket: WebSocket): Promise<void> {
  if (socket.readyState === WebSocket.CLOSED) {
    return Promise.resolve();
  }

  return new Promise((resolve) => {
    const timer = window.setTimeout(resolve, 1000);

    socket.addEventListener(
      "close",
      () => {
        window.clearTimeout(timer);
        resolve();
      },
      { once: true },
    );
  });
}

export default function App() {
  const [tabs, setTabs] = useState<Tab[]>([]);
  const [activeId, setActiveId] = useState("");
  const [offline, setOffline] = useState(false);

  const [remember, setRemember] = useState(
    () => localStorage.getItem(REMEMBER_KEY) === "1",
  );

  const [dark, setDark] = useState(() => {
    const theme = localStorage.getItem(THEME_KEY);

    if (theme === "dark") {
      document.documentElement.setAttribute("data-theme", "dark");
      return true;
    }

    document.documentElement.removeAttribute("data-theme");
    return false;
  });

  // socket 事件回调里读最新值，避免闭包拿到旧 state
  const tabsRef = useRef<Tab[]>([]);
  const activeIdRef = useRef("");
  const bootedRef = useRef(false);

  function applyTabs(next: Tab[]) {
    tabsRef.current = next;
    setTabs(next);
  }

  function patchTab(id: string, patch: Partial<Tab>) {
    applyTabs(
      tabsRef.current.map((tab) =>
        tab.id === id ? { ...tab, ...patch } : tab,
      ),
    );
  }

  function selectTab(id: string) {
    activeIdRef.current = id;
    setActiveId(id);
  }

  function toggleTheme() {
    const nextDark = !dark;

    setDark(nextDark);

    if (nextDark) {
      document.documentElement.setAttribute("data-theme", "dark");
      localStorage.setItem(THEME_KEY, "dark");
    } else {
      document.documentElement.removeAttribute("data-theme");
      localStorage.setItem(THEME_KEY, "light");
    }
  }

  function handleRememberChange(next: boolean) {
    setRemember(next);
    localStorage.setItem(REMEMBER_KEY, next ? "1" : "0");
  }

  function createTab() {
    const id = nextTabId();
    const wsProtocol = window.location.protocol === "https:" ? "wss:" : "ws:";

    const socket = new WebSocket(
      `${wsProtocol}//${window.location.host}/app/fnterm/ws`,
    );
    socket.binaryType = "arraybuffer";

    applyTabs([
      ...tabsRef.current,
      {
        id,
        socket,
        phase: "connecting",
        username: "",
        loginable: true,
        submitting: false,
        rememberAllowed: false,
      },
    ]);
    selectTab(id);

    socket.addEventListener("message", (event) => {
      if (typeof event.data !== "string") {
        return;
      }

      let data: ServerEvent;

      try {
        data = JSON.parse(event.data) as ServerEvent;
      } catch {
        return;
      }

      switch (data.type) {
        case "login_info":
          patchTab(id, {
            username: data.username ?? "",
            loginable: data.loginable ?? false,
            rememberAllowed: data.remember_allowed === true,
          });

          if (!data.loginable) {
            patchTab(id, { phase: "login" });
            toast.add({
              type: "error",
              title: "无法登录",
              description: data.message ?? "当前用户无法登录",
            });
            return;
          }

          if (data.auto) {
            patchTab(id, { phase: "auto" });
            return;
          }

          patchTab(id, { phase: "login" });

          if (data.message) {
            toast.add({
              type: "warning",
              title: "需要密码",
              description: data.message,
            });
          }

          break;

        case "login_result":
          patchTab(id, { submitting: false });

          if (data.success) {
            patchTab(id, { phase: "terminal" });
            break;
          }

          if (data.reason === "shell_exit") {
            const closing = tabsRef.current.find((tab) => tab.id === id);
            const isLast = tabsRef.current.every((tab) => tab.id === id);

            // 只有"最后一个窗口 + 该构建真的会缓存密码"时才提示；
            // 商店版根本没有密码缓存，退回登录页是正常流程，不需要弹框。
            if (isLast && closing?.rememberAllowed) {
              toast.add({
                type: "info",
                title: "已退出终端",
                description: "下次进入需要重新输入密码",
              });
            }

            void closeTab(id);
            break;
          }

          patchTab(id, { phase: "login" });
          toast.add({
            type: "error",
            title: "登录失败",
            description: data.message ?? "登录失败",
          });

          break;
      }
    });

    socket.addEventListener("close", () => {
      const tab = tabsRef.current.find((item) => item.id === id);

      if (!tab) {
        return;
      }

      // 连都没连上（服务没起来 / 网络断），不要把重试打成死循环
      if (tab.phase === "connecting") {
        if (tabsRef.current.every((item) => item.phase !== "terminal")) {
          applyTabs([]);
          selectTab("");
          setOffline(true);
        }

        return;
      }

      void closeTab(id);
    });
  }

  async function closeTab(id: string) {
    const tab = tabsRef.current.find((item) => item.id === id);

    if (!tab) {
      return;
    }

    const remaining = tabsRef.current.filter((item) => item.id !== id);
    // 只有一条都不剩才算"退出登录"；还有别的标签在连，就别把缓存删了
    const lastTerminal = remaining.length === 0;

    if (lastTerminal) {
      // 关掉最后一个窗口 = 退出登录：让服务端把缓存清掉
      try {
        tab.socket.send(JSON.stringify({ type: "logout" }));
      } catch {
        // 连接已经断了就算了
      }
    }

    applyTabs(remaining);

    if (activeIdRef.current === id) {
      selectTab(remaining[0]?.id ?? "");
    }

    tab.socket.close();

    if (lastTerminal) {
      // 等旧连接真正断掉，免得新连接抢在服务端处理完 logout 之前读到缓存
      await waitClosed(tab.socket);
      createTab();
    }
  }

  function submitLogin(tab: Tab, password: string) {
    if (tab.socket.readyState !== WebSocket.OPEN) {
      return;
    }

    patchTab(tab.id, { submitting: true });

    // 商店版（rememberAllowed=false）永远不带 remember
    tab.socket.send(
      JSON.stringify({
        type: "login",
        password,
        remember: tab.rememberAllowed && remember,
      }),
    );
  }

  useEffect(() => {
    if (bootedRef.current) {
      return;
    }

    bootedRef.current = true;
    createTab();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const activeTab = tabs.find((tab) => tab.id === activeId) ?? tabs[0];
  const terminalTabs = tabs.filter((tab) => tab.phase === "terminal");

  if (offline) {
    return (
      <StatusScreen
        dark={dark}
        toggleTheme={toggleTheme}
        text="无法连接到服务"
        action={
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => {
              setOffline(false);
              createTab();
            }}
          >
            重试
          </Button>
        }
      />
    );
  }

  if (!activeTab) {
    // 关掉最后一个窗口后、新连接建立前的短暂空档
    return (
      <StatusScreen dark={dark} toggleTheme={toggleTheme} text="正在连接…" />
    );
  }

  if (terminalTabs.length === 0) {
    if (activeTab.phase === "login") {
      return (
        <Login
          username={activeTab.username}
          loginable={activeTab.loginable}
          loading={
            activeTab.submitting
              ? "submitting"
              : activeTab.socket.readyState === WebSocket.OPEN
                ? null
                : "connecting"
          }
          remember={remember}
          onRememberChange={handleRememberChange}
          rememberable={activeTab.rememberAllowed}
          dark={dark}
          toggleTheme={toggleTheme}
          onLogin={(password) => submitLogin(activeTab, password)}
        />
      );
    }

    return (
      <StatusScreen
        dark={dark}
        toggleTheme={toggleTheme}
        text={activeTab.phase === "auto" ? "正在自动登录…" : "正在连接…"}
      />
    );
  }

  return (
    <div className="flex h-screen flex-col overflow-hidden bg-background">
      <TabBar
        tabs={tabs}
        activeId={activeTab.id}
        onSelect={selectTab}
        onCreate={createTab}
        onClose={(id) => void closeTab(id)}
        dark={dark}
        toggleTheme={toggleTheme}
      />

      <div className="relative min-h-0 flex-1">
        {terminalTabs.map((tab) => (
          <div
            key={tab.id}
            className={tab.id === activeTab.id ? "h-full" : "hidden"}
          >
            <Term
              socket={tab.socket}
              dark={dark}
              active={tab.id === activeTab.id}
            />
          </div>
        ))}

        {activeTab.phase === "login" && (
          <div className="absolute inset-0">
            <Login
              embedded
              username={activeTab.username}
              loginable={activeTab.loginable}
              loading={
                activeTab.submitting
                  ? "submitting"
                  : activeTab.socket.readyState === WebSocket.OPEN
                    ? null
                    : "connecting"
              }
              remember={remember}
              onRememberChange={handleRememberChange}
              rememberable={activeTab.rememberAllowed}
              dark={dark}
              toggleTheme={toggleTheme}
              onLogin={(password) => submitLogin(activeTab, password)}
            />
          </div>
        )}

        {(activeTab.phase === "auto" || activeTab.phase === "connecting") && (
          <div className="absolute inset-0 flex items-center justify-center bg-background">
            <div className="flex items-center gap-2 text-sm text-muted-foreground">
              <Loader2 className="size-4 animate-spin" />
              {activeTab.phase === "auto"
                ? "正在自动登录…"
                : "正在打开新终端…"}
            </div>
          </div>
        )}
      </div>
    </div>
  );
}

interface StatusScreenProps {
  dark: boolean;
  toggleTheme: () => void;
  text: string;
  action?: ReactNode;
}

function StatusScreen({ dark, toggleTheme, text, action }: StatusScreenProps) {
  return (
    <div className="relative flex min-h-screen items-center justify-center bg-background px-4">
      <Button
        type="button"
        variant="outline"
        size="icon"
        className="absolute top-4 right-4"
        onClick={toggleTheme}
        aria-label={dark ? "切换到浅色主题" : "切换到深色主题"}
      >
        {dark ? <Sun className="size-4" /> : <Moon className="size-4" />}
      </Button>

      <div className="flex flex-col items-center gap-4">
        <div className="flex items-center gap-2 text-sm text-muted-foreground">
          {!action && <Loader2 className="size-4 animate-spin" />}
          {text}
        </div>

        {action}
      </div>
    </div>
  );
}
