import { FitAddon } from "@xterm/addon-fit";
import "@xterm/xterm/css/xterm.css";
import { Terminal } from "@xterm/xterm";
import { useEffect, useRef } from "react";
interface TermProps {
  socket: WebSocket;
  dark: boolean;
}

const lightTheme = {
  background: "#f8fafc",
  foreground: "#475569",
  cursor: "#475569",

  black: "#64748b",
  red: "#f09a9a",
  green: "#86c98f",
  yellow: "#dbc27b",
  blue: "#82b1e5",
  magenta: "#b89ad0",
  cyan: "#7bc9c4",
  white: "#b9c0ca",

  brightBlack: "#94a3b8",
  brightRed: "#f3a3a3",
  brightGreen: "#a5d9aa",
  brightYellow: "#e4cd91",
  brightBlue: "#94bce8",
  brightMagenta: "#c9b0da",
  brightCyan: "#92d5d0",
  brightWhite: "#e2e8f0",
};

const darkTheme = {
  background: "#0f1117",
  foreground: "#d4d4d8",
  cursor: "#ffffff",

  black: "#000000",
  red: "#f87171",
  green: "#4ade80",
  yellow: "#facc15",
  blue: "#60a5fa",
  magenta: "#c084fc",
  cyan: "#22d3ee",
  white: "#d4d4d8",

  brightBlack: "#71717a",
  brightRed: "#fca5a5",
  brightGreen: "#86efac",
  brightYellow: "#fde047",
  brightBlue: "#93c5fd",
  brightMagenta: "#d8b4fe",
  brightCyan: "#67e8f9",
  brightWhite: "#ffffff",
};

export default function Term({ socket, dark }: TermProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  const termRef = useRef<Terminal | null>(null);

  useEffect(() => {
    if (!containerRef.current) {
      return;
    }

    const term = new Terminal({
      cursorBlink: true,
      fontSize: 18,
      fontFamily: "JetBrains Mono, monospace",
    });
    termRef.current = term;

    const fitAddon = new FitAddon();

    const encoder = new TextEncoder();

    term.loadAddon(fitAddon);

    term.open(containerRef.current);

    fitAddon.fit();

    const resize = () => {
      fitAddon.fit();

      if (socket.readyState !== WebSocket.OPEN) {
        return;
      }

      const dims = fitAddon.proposeDimensions();

      if (!dims) {
        return;
      }

      socket.send(
        JSON.stringify({
          type: "resize",
          cols: dims.cols,
          rows: dims.rows,
        }),
      );
    };

    // 登录完成后，告诉后端：
    // “现在 Term 已经准备好，可以开始把 PTY 输出发给我了”
    const terminalReady = () => {
      if (socket.readyState !== WebSocket.OPEN) {
        return;
      }

      const dims = fitAddon.proposeDimensions();

      if (!dims) {
        return;
      }

      socket.send(
        JSON.stringify({
          type: "terminal_ready",
          cols: dims.cols,
          rows: dims.rows,
        }),
      );
    };

    const handleMessage = (event: MessageEvent) => {
      // PTY 输出
      if (event.data instanceof ArrayBuffer) {
        term.write(new Uint8Array(event.data));
        return;
      }

      // 后续可能还有控制消息
      if (typeof event.data === "string") {
        console.log("终端控制消息:", event.data);
      }
    };

    const handleError = (event: Event) => {
      console.error("WebSocket error:", event);
    };

    socket.addEventListener("message", handleMessage);
    socket.addEventListener("error", handleError);

    term.onData((data) => {
      if (socket.readyState === WebSocket.OPEN) {
        socket.send(encoder.encode(data));
      }
    });

    window.addEventListener("resize", resize);

    // 先绑定 socket.onmessage，再通知后端
    // 这样不会漏掉刚开始的 PTY 输出
    terminalReady();

    return () => {
      socket.removeEventListener("message", handleMessage);
      socket.removeEventListener("error", handleError);

      window.removeEventListener("resize", resize);

      termRef.current = null;
      term.dispose();
    };
  }, [socket]);

  // 动态切换主题
  useEffect(() => {
    const term = termRef.current;

    if (!term) {
      return;
    }

    term.options.theme = dark ? darkTheme : lightTheme;
  }, [dark]);

  return (
    <div className="h-screen overflow-hidden rounded-lg bg-[#f8fafc] dark:bg-[#0f1117] p-2">
      <div ref={containerRef} className="h-full w-full" />
    </div>
  );
}
