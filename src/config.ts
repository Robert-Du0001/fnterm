/** 浅色主题配色 */
const lightTheme = {
  background: "#f8fafc",
  foreground: "#475569",
  cursor: "#475569",

  // 默认的选中底色是半透明白，浅色背景上根本看不见
  selectionBackground: "rgba(96, 165, 250, 0.35)",
  selectionInactiveBackground: "rgba(148, 163, 184, 0.25)",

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

/** 深色主题配色 */
const darkTheme = {
  background: "#0f1117",
  foreground: "#d4d4d8",
  cursor: "#ffffff",

  selectionBackground: "rgba(96, 165, 250, 0.4)",
  selectionInactiveBackground: "rgba(113, 113, 122, 0.35)",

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

export { lightTheme, darkTheme };
