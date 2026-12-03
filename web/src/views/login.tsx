import { useState, type FormEvent } from "react";
import { api, ApiError } from "../api";
import type { Session } from "../api";
import { Button } from "../components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "../components/ui/card";
import { Input } from "../components/ui/input";
import { Label } from "../components/ui/label";

export function Login(props: { onLogin: (s: Session) => void }) {
  const [login, setLogin] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<ApiError | null>(null);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    try {
      const s = await api<Session>("POST", "/login", { login, password });
      props.onLogin(s);
    } catch (e) {
      setErr(e as ApiError);
    } finally {
      setBusy(false);
    }
  }

  return (
    <main className="mx-auto w-full max-w-sm px-4 pt-[12vh] pb-10">
      <div className="mb-6 font-mono fs-xl font-semibold">
        kr<span className="text-primary">ot</span>
      </div>
      <Card>
        <CardHeader>
          <CardTitle className="fs-m">Вход в панель</CardTitle>
          <CardDescription className="fs-xs">доступ выдаёт оператор панели</CardDescription>
        </CardHeader>
        {err ? (
          <div className="mx-6 mb-4 rounded-md border border-destructive/40 bg-destructive/10 p-3 fs-s" role="alert">
            <div className="font-semibold text-offline">{err.code}</div>
            <div className="mt-1">{err.message}</div>
            {err.retry_after > 0 ? <div className="fs-xs text-muted-foreground mt-1">повтор через {err.retry_after} с</div> : null}
            {err.request_id ? <div className="fs-xs text-muted-foreground mt-1 font-mono">request_id: {err.request_id}</div> : null}
          </div>
        ) : null}
        <CardContent>
          <form onSubmit={submit} className="space-y-4">
            <div className="space-y-1.5">
              <Label htmlFor="login" className="fs-xs">
                имя
              </Label>
              <Input
                id="login"
                value={login}
                onChange={(e) => setLogin(e.target.value)}
                autoComplete="username"
                autoCapitalize="off"
                required
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="password" className="fs-xs">
                пароль
              </Label>
              <Input
                id="password"
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                autoComplete="current-password"
                required
              />
            </div>
            <div className="flex items-center gap-3">
              <Button type="submit" disabled={busy}>
                {busy ? "проверяем…" : "войти"}
              </Button>
            </div>
          </form>
        </CardContent>
      </Card>
    </main>
  );
}
