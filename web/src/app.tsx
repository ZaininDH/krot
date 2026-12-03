import { useEffect, useState } from "react";
import { api } from "./api";
import type { Session } from "./api";
import { Login } from "./views/login";
import { Devices } from "./views/devices";
import { DeviceDetail } from "./views/detail";
import { Events } from "./views/events";
import { Registry } from "./views/registry";
import { Users } from "./views/users";
import { Config } from "./views/config";
import { Skeleton } from "./ui";

const NAV = [
  ["devices", "Машины"],
  ["events", "Журнал"],
  ["registry", "Справочники"],
  ["users", "Доступ"],
  ["config", "Конфигурация"],
  ["export", "Выгрузка"],
];

function parseHash(): [string, string] {
  const h = location.hash.replace(/^#\//, "");
  const parts = h.split("/");
  return [parts[0] || "devices", parts.slice(1).join("/")];
}

export function App() {
  const [session, setSession] = useState<Session | null>(null);
  const [booted, setBooted] = useState(false);
  const [route, setRoute] = useState<[string, string]>(parseHash());

  useEffect(() => {
    if (!location.hash) location.hash = "#/devices";
    const f = () => setRoute(parseHash());
    window.addEventListener("hashchange", f);
    api<Session>("GET", "/session")
      .then(setSession)
      .catch(() => setSession(null))
      .finally(() => setBooted(true));
    return () => window.removeEventListener("hashchange", f);
  }, []);

  if (!booted)
    return (
      <main>
        <Skeleton rows={8} />
      </main>
    );

  if (!session) return <Login onLogin={setSession} />;

  const [view, arg] = route;

  async function logout() {
    try {
      await api("POST", "/logout", {});
    } catch (e) {
      /* выходим и при ошибке: сессия cookie снимается сервером */
    }
    setSession(null);
    location.hash = "#/devices";
  }

  return (
    <div className="shell">
      <nav className="sidebar" aria-label="разделы">
        <div className="wordmark">
          kr<span>ot</span>
        </div>
        <div className="side-links">
          {NAV.map(([v, label]) => (
            <a key={v} className="side-link" href={"#/" + v} aria-current={view === v ? "page" : undefined}>
              {label}
            </a>
          ))}
        </div>
        <div className="side-foot">
          <b>{session.login}</b>
          <span className="chip">{session.role === "operator" ? "оператор" : "наблюдатель"}</span>
          <button onClick={logout}>выйти</button>
        </div>
      </nav>
      <div className="content">
        <main>
          {view === "devices" ? <Devices /> : null}
          {view === "device" ? <DeviceDetail code={arg} session={session} /> : null}
          {view === "events" ? <Events /> : null}
          {view === "registry" ? <Registry session={session} /> : null}
          {view === "users" ? <Users session={session} /> : null}
          {view === "config" ? <Config session={session} /> : null}
          {view === "export" ? <Export /> : null}
        </main>
      </div>
    </div>
  );
}

// Выгрузка CSV — ссылкой, не запросом fetch: файл сохраняет браузер.
function Export() {
  return (
    <>
      <div className="page-title">Выгрузка</div>
      <div className="page-sub">CSV со всеми машинами, полями и железом; кодировка UTF-8</div>
      <section className="card">
        <div className="row">
          <div>
            <div className="name">Выгрузка машин</div>
            <div className="desc">поля, железо и состояния всех записей</div>
          </div>
          <div className="ctl">
            <a className="btn primary" href="/api/v1/export.csv">
              скачать CSV
            </a>
          </div>
        </div>
      </section>
    </>
  );
}
