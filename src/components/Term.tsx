import { FitAddon } from "@xterm/addon-fit";
import "@xterm/xterm/css/xterm.css";
import { Terminal } from "@xterm/xterm";
import { useEffect, useRef } from "react";
import { lightTheme, darkTheme } from "@/config";
interface TermProps {
  socket: WebSocket;
  dark: boolean;
  active: boolean;
}

// 用一次性 textarea 走 execCommand 复制
const execCopy = (text: string) => {
  const previous = document.activeElement;
  const textarea = document.createElement("textarea");

  textarea.value = text;
  textarea.setAttribute("readonly", "");
  textarea.style.position = "fixed";
  textarea.style.top = "-1000px";
  textarea.style.opacity = "0";

  document.body.appendChild(textarea);
  textarea.select();
  document.execCommand("copy");
  textarea.remove();

  // 临时 textarea 会抢走焦点，复制完还回去，键盘输入不中断
  if (previous instanceof HTMLElement) {
    previous.focus();
  }
};

// 写剪贴板。http（非安全上下文）没有 Clipboard API，退回 execCommand。
const copyToClipboard = (text: string) => {
  if (navigator.clipboard && window.isSecureContext) {
    void navigator.clipboard.writeText(text).catch(() => execCopy(text));
    return;
  }

  execCopy(text);
};

export default function Term({ socket, dark, active }: TermProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  const termRef = useRef<Terminal | null>(null);
  const fitRef = useRef<FitAddon | null>(null);

  useEffect(() => {
    if (!containerRef.current) {
      return;
    }

    const term = new Terminal({
      cursorBlink: true,
      fontSize: 18,
      fontFamily: "JetBrains Mono, monospace",
      // 右键不要顺手选中一个单词（会和我们自己的「右键复制」打架）
      rightClickSelectsWord: false,
    });
    termRef.current = term;

    const fitAddon = new FitAddon();

    const encoder = new TextEncoder();

    term.loadAddon(fitAddon);
    fitRef.current = fitAddon;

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

    // 复制当前选中内容，然后收起选中（和常见终端一致）
    const copySelection = () => {
      const text = term.getSelection();

      if (!text) {
        return;
      }

      copyToClipboard(text);
      term.clearSelection();
      // 焦点还给终端，复制完还能直接敲键盘
      term.focus();
    };

    // Ctrl+Shift+C / Cmd+C / Ctrl+Insert：有选中就复制
    // Ctrl+C：有选中时复制，没选中照常发给 PTY（SIGINT）
    term.attachCustomKeyEventHandler((event) => {
      if (event.type === "keyup" || !term.hasSelection()) {
        return true;
      }

      const isCopyShortcut =
        (event.ctrlKey && event.shiftKey && event.code === "KeyC") ||
        (event.metaKey && event.code === "KeyC") ||
        (event.ctrlKey && event.code === "Insert") ||
        (event.ctrlKey &&
          !event.shiftKey &&
          !event.altKey &&
          event.code === "KeyC");

      if (!isCopyShortcut) {
        return true;
      }

      // 拦住浏览器默认动作，连带 keypress 一起掐掉，
      // 否则 keypress 那条路径仍可能把 ^C 发给 PTY
      event.preventDefault();
      copySelection();

      // 返回 false：别再把这个按键当输入发到 PTY
      return false;
    });

    // 右键：有选中就复制
    const handleContextMenu = (event: MouseEvent) => {
      if (!term.hasSelection()) {
        return;
      }

      event.preventDefault();
      copySelection();
    };

    term.element?.addEventListener("contextmenu", handleContextMenu);

    window.addEventListener("resize", resize);

    // 先绑定 socket.onmessage，再通知后端
    // 这样不会漏掉刚开始的 PTY 输出
    terminalReady();

    return () => {
      socket.removeEventListener("message", handleMessage);
      socket.removeEventListener("error", handleError);

      term.element?.removeEventListener("contextmenu", handleContextMenu);

      window.removeEventListener("resize", resize);

      termRef.current = null;
      fitRef.current = null;
      term.dispose();
    };
  }, [socket]);

  // 从隐藏切回显示时，xterm 之前量到的尺寸是 0，
  // 需要重新 fit 一次并把新尺寸告诉后端（会触发 SIGWINCH 重绘）。
  useEffect(() => {
    if (!active) {
      return;
    }

    const term = termRef.current;
    const fit = fitRef.current;

    if (!term || !fit) {
      return;
    }

    const frame = requestAnimationFrame(() => {
      fit.fit();

      const dims = fit.proposeDimensions();

      if (dims && socket.readyState === WebSocket.OPEN) {
        socket.send(
          JSON.stringify({
            type: "resize",
            cols: dims.cols,
            rows: dims.rows,
          }),
        );
      }

      term.focus();
    });

    return () => cancelAnimationFrame(frame);
  }, [active, socket]);

  // 动态切换主题
  useEffect(() => {
    const term = termRef.current;

    if (!term) {
      return;
    }

    term.options.theme = dark ? darkTheme : lightTheme;
  }, [dark]);

  return (
    <div className="h-full overflow-hidden rounded-lg bg-[#f8fafc] dark:bg-[#0f1117] p-2">
      <div ref={containerRef} className="h-full w-full" />
    </div>
  );
}
