import { CircleX, Loader2, Moon, Sun, Terminal } from "lucide-react";
import { useState, type SubmitEvent } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

interface LoginProps {
  username: string;
  loginable: boolean;

  /** 非空表示按钮忙着：connecting = 等 WebSocket，submitting = 等后端验证 */
  loading: "connecting" | "submitting" | null;

  /** 是否勾选"记住密码"（只是偏好，不存密码） */
  remember: boolean;
  onRememberChange: (next: boolean) => void;

  /** 服务端是否支持"记住密码"。商店版为 false，直接隐藏勾选项 */
  rememberable: boolean;

  /** 嵌在终端标签里时用，不铺满全屏 */
  embedded?: boolean;

  dark: boolean;
  toggleTheme: () => void;
  onLogin: (password: string) => void;
}

export default function Login({
  username,
  loginable,
  loading,
  remember,
  onRememberChange,
  rememberable,
  embedded = false,
  dark,
  toggleTheme,
  onLogin,
}: LoginProps) {
  const [password, setPassword] = useState("");

  const handleSubmit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();

    if (!loginable || loading !== null || !password) {
      return;
    }

    onLogin(password);
  };

  const buttonLabel = !loginable
    ? "无终端登录权限"
    : loading === "connecting"
      ? "连接中..."
      : loading === "submitting"
        ? "登录中..."
        : "登录";

  return (
    <div
      className={
        embedded
          ? "relative flex h-full items-center justify-center bg-background px-4"
          : "relative flex min-h-screen items-center justify-center bg-background px-4"
      }
    >
      {!embedded && (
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
      )}

      <div className="w-full max-w-sm">
        <div className="mb-8 text-center">
          <div className="mx-auto mb-4 flex size-12 items-center justify-center rounded-xl bg-primary/10 text-primary">
            <Terminal className="size-6" />
          </div>

          <h1 className="text-xl font-semibold text-foreground">
            fnOS Terminal
          </h1>

          <p className="mt-1 text-sm text-muted-foreground">登录后进入终端</p>
        </div>

        <form className="space-y-4" onSubmit={handleSubmit}>
          <div className="space-y-2">
            <Label htmlFor="username">当前用户</Label>

            <Input id="username" value={username} readOnly disabled />
          </div>

          <div className="space-y-2">
            <Label htmlFor="password">密码</Label>

            <Input
              id="password"
              name="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              type="password"
              placeholder="请输入密码"
              autoComplete="current-password"
              disabled={!loginable || loading === "submitting"}
            />
          </div>

          {rememberable && (
            <div className="flex items-start gap-2">
              <input
                id="remember"
                type="checkbox"
                checked={remember}
                onChange={(e) => onRememberChange(e.target.checked)}
                disabled={!loginable || loading === "submitting"}
                className="mt-0.5 size-4 shrink-0 rounded border-input accent-primary"
              />

              <div className="space-y-1">
                <Label
                  htmlFor="remember"
                  className="text-sm font-normal leading-none"
                >
                  记住密码，下次自动登录
                </Label>
                <p className="text-xs text-muted-foreground">
                  密码以加密形式仅保存在服务端内存，服务重启后失效
                </p>
              </div>
            </div>
          )}

          <Button
            type="submit"
            className="w-full"
            disabled={!loginable || loading !== null || !password}
            variant={loginable ? "default" : "destructive"}
          >
            {!loginable ? (
              <CircleX className="size-4" />
            ) : (
              loading !== null && <Loader2 className="size-4 animate-spin" />
            )}
            {buttonLabel}
          </Button>
        </form>
      </div>
    </div>
  );
}
