import { FitAddon } from "@xterm/addon-fit";
import "@xterm/xterm/css/xterm.css";
import { Terminal } from "@xterm/xterm";
import { useEffect, useRef } from "react";

export default function App() {
  const containerRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    console.log("EFFECT SETUP");
    if (!containerRef.current) {
      return;
    }

    const term = new Terminal({
      cursorBlink: true,
      fontSize: 16,
      fontFamily: "JetBrains Mono, monospace",
      theme: {
        background: "#0f1117",
        foreground: "#d4d4d8",
        cursor: "#ffffff",
      },
    });

    const fitAddon = new FitAddon();

    // 二进制帧只传终端数据，必须按 UTF-8 字节发，不能发字符串
    const encoder = new TextEncoder();

    const socket = new WebSocket("ws://172.22.178.18:8080/ws");
    socket.binaryType = "arraybuffer";

    term.loadAddon(fitAddon);

    term.open(containerRef.current);

    fitAddon.fit();

    // 尺寸变动时，需要通知 PTY
    const resize = () => {
      fitAddon.fit();

      // 未连接时 send 会抛错（CONNECTING）或被丢弃（CLOSED）
      if (socket.readyState !== WebSocket.OPEN) {
        return;
      }

      const dims = fitAddon.proposeDimensions();

      if (dims) {
        socket.send(
          JSON.stringify({
            type: "resize",
            cols: dims.cols,
            rows: dims.rows,
          }),
        );
      }
    };

    term.writeln("Welcome to fnOS Terminal");
    term.writeln("");

    socket.onopen = () => {
      resize();

      term.writeln("\x1b[32mConnected\x1b[0m");
      term.write("\r\n");
    };

    socket.onmessage = (event) => {
      // 二进制帧 = 终端输出
      if (event.data instanceof ArrayBuffer) {
        term.write(new Uint8Array(event.data));
        return;
      }

      // 文本帧 = 控制消息
      console.log("控制消息:", JSON.parse(event.data as string));
    };

    term.onData((data) => {
      console.log("输入:", JSON.stringify(data));

      if (socket.readyState === WebSocket.OPEN) {
        socket.send(encoder.encode(data));
      }
    });

    socket.onerror = (error) => {
      console.error("WebSocket error:", error);
    };

    socket.onclose = () => {
      term.writeln("");
      term.writeln("\x1b[31mDisconnected\x1b[0m");
    };

    window.addEventListener("resize", resize);

    return () => {
      console.log("EFFECT CLEANUP");

      socket.close();
      term.dispose();
      window.removeEventListener("resize", resize);
    };
  }, []);

  return (
    <div className="h-screen overflow-hidden rounded-lg bg-[#0f1117]">
      <div ref={containerRef} className="h-full w-full" />
    </div>
  );
}
