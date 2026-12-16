import { useEffect, useState, type ReactNode } from "react";
import { api } from "./api";
import type { Session } from "./api";
import { Login } from "./views/login";
import { Devices } from "./views/devices";
import { DeviceDetail } from "./views/detail";
import { Events } from "./views/events";
import { Registry } from "./views/registry";
import { Users } from "./views/users";
import { Config } from "./views/config";
import { Releases } from "./views/releases";
import { Setup } from "./views/setup";
import { Badge, SkeletonRows } from "./ui";
import { Button } from "./components/ui/button";
import { cn } from "./lib/utils";

// NAV — разделы панели, сгруппированные с разделителями: machines отдельно,
// справочные разделы вместе, админ-разделы (доступ, конфиг, релизы, выгрузка)
// вместе.
const NAV: [string, string][][] = [
  [["devices", "Машины"]],
  [
    ["registry", "Справочники"],
    ["events", "Журнал"],
  ],
  [
    ["users", "Доступ"],
    ["config", "Конфигурация"],
    ["releases", "Релизы"],
    ["setup", "Установка"],
    ["export", "Выгрузка"],
  ],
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
      <main className="p-6 md:p-8">
        <SkeletonRows rows={8} />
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
    <div className="flex min-h-screen flex-col md:flex-row">
      <nav
        aria-label="разделы"
        className="flex shrink-0 flex-col border-b border-border pb-2 md:w-56 md:border-b-0 md:border-r md:pb-4"
      >
        <div className="px-5 py-4 font-mono fs-m font-semibold tracking-wide">
          kr<span className="text-primary">ot</span>
        </div>
        <div className="flex flex-wrap gap-1 px-2 md:flex-col">
          {NAV.map((group, gi) => (
            <div key={gi} className="contents">
              {gi > 0 ? <div className="my-2 hidden h-px w-full bg-border md:block" aria-hidden="true" /> : null}
              {group.map(([v, label]) => (
                <a
                  key={v}
                  href={"#/" + v}
                  aria-current={view === v ? "page" : undefined}
                  className={cn(
                    "fs-s rounded-md px-3 py-2 text-muted-foreground transition-colors hover:bg-accent hover:text-foreground",
                    view === v && "bg-secondary font-medium text-foreground"
                  )}
                >
                  {label}
                </a>
              ))}
            </div>
          ))}
        </div>
        <div className="flex flex-wrap items-center gap-2 px-5 py-4 fs-xs text-muted-foreground md:mt-auto">
          <b className="text-foreground">{session.login}</b>
          <Badge>{session.role === "operator" ? "оператор" : "наблюдатель"}</Badge>
          <Button variant="ghost" size="sm" className="fs-xs h-7 px-2" onClick={logout}>
            выйти
          </Button>
        </div>
      </nav>
      <div className="min-w-0 flex-1">
        <main className="w-full p-4 md:p-8">
          {view === "devices" ? <Devices /> : null}
          {view === "device" ? <DeviceDetail code={arg} session={session} /> : null}
          {view === "events" ? <Events /> : null}
          {view === "registry" ? <Registry session={session} /> : null}
          {view === "users" ? <Users session={session} /> : null}
          {view === "config" ? <Config session={session} /> : null}
          {view === "releases" ? <Releases session={session} /> : null}
          {view === "setup" ? <Setup session={session} /> : null}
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
      <div className="fs-l font-semibold">Выгрузка</div>
      <div className="fs-xs text-muted-foreground mt-1 mb-6">
        CSV со всеми машинами, полями и железом; кодировка UTF-8
      </div>
      <PanelRow title="Выгрузка машин" desc="поля, железо и состояния всех записей">
        <Button asChild>
          <a href="/api/v1/export.csv">скачать CSV</a>
        </Button>
      </PanelRow>
    </>
  );
}

// одна строка карточки без заголовка (карточка в виде списка рядов)
function PanelRow(props: { title: string; desc: string; children: ReactNode }) {
  return (
    <div className="rounded-lg border bg-card">
      <div className="flex items-center justify-between gap-6 px-6 py-5">
        <div>
          <div className="fs-s font-semibold">{props.title}</div>
          <div className="fs-xs text-muted-foreground mt-1">{props.desc}</div>
        </div>
        <div className="flex shrink-0 flex-wrap items-center gap-2">{props.children}</div>
      </div>
    </div>
  );
}
