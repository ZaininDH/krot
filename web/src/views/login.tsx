import { useState, type FormEvent } from "react";
import { api, ApiError } from "../api";
import type { Session } from "../api";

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
    <main className="login">
      <div className="wordmark">
        kr<span>ot</span>
      </div>
      <section className="card">
        <h2>Вход в панель</h2>
        {err ? (
          <div className="err" role="alert">
            <div className="code">{err.code}</div>
            <div>{err.message}</div>
            {err.retry_after > 0 ? <div className="small">повтор через {err.retry_after} с</div> : null}
            {err.request_id ? <div className="req">request_id: {err.request_id}</div> : null}
          </div>
        ) : null}
        <form onSubmit={submit} className="form">
          <label htmlFor="login">имя</label>
          <input
            id="login"
            value={login}
            onChange={(e) => setLogin(e.target.value)}
            autoComplete="username"
            autoCapitalize="off"
            required
          />
          <label htmlFor="password">пароль</label>
          <input
            id="password"
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            autoComplete="current-password"
            required
          />
          <div className="wide actions">
            <button type="submit" className="primary" disabled={busy}>
              {busy ? "проверяем…" : "войти"}
            </button>
            <span className="hint">доступ выдаёт оператор панели</span>
          </div>
        </form>
      </section>
    </main>
  );
}
