import { useEffect, useRef, useState } from "react";
import { api, ApiError, csrfToken } from "../api";
import { Badge, Empty, EnumSelect, ErrNote, PanelCard, SkeletonRows } from "../ui";
import { Button } from "../components/ui/button";
import { Input } from "../components/ui/input";
import { Label } from "../components/ui/label";

type Session = { login: string; role: string };
type ReleaseAsset = { name: string; url: string; sha256: string; os: string; arch: string };
type Release = {
  channel: string;
  version: string;
  published_by: string;
  published_at: string;
  assets: ReleaseAsset[];
};

// Релизы агента на сервере (план 2026-12-16): список опубликованных версий
// и загрузка нового бинарника оператором. Сервер сам считает sha256,
// подписывает канал release-ключом и раздаёт файлы агентам.
export function Releases(props: { session: Session }) {
  const [rows, setRows] = useState<Release[] | null>(null);
  const [err, setErr] = useState<ApiError | null>(null);
  const [ok, setOk] = useState("");
  const [version, setVersion] = useState("");
  const [channel, setChannel] = useState("stable");
  const [busy, setBusy] = useState(false);
  const fileRef = useRef<HTMLInputElement>(null);
  const can = props.session.role === "operator";

  function load() {
    api<{ releases: Release[] }>("GET", "/releases")
      .then((d) => {
        setRows(d.releases ?? []);
        setErr(null);
      })
      .catch((e) => setErr(e as ApiError));
  }
  useEffect(load, []);

  async function publish() {
    setBusy(true);
    setErr(null);
    setOk("");
    try {
      const f = fileRef.current?.files?.[0];
      if (!f) throw new ApiError("field_validation", "выберите файл бинарника", "", 0, 0);
      const fd = new FormData();
      fd.append("version", version.trim());
      fd.append("channel", channel);
      fd.append("file", f, f.name);
      const res = await fetch("/api/v1/releases", {
        method: "POST",
        headers: { "X-CSRF-Token": csrfToken() },
        body: fd,
        credentials: "same-origin",
      });
      const text = await res.text();
      let data: any = null;
      try {
        data = text ? JSON.parse(text) : null;
      } catch {
        data = null;
      }
      if (!res.ok) {
        const e = (data && data.error ? data.error : {}) as Record<string, any>;
        throw new ApiError(
          e.code ?? "internal",
          e.message ?? text ?? res.statusText,
          e.request_id ?? res.headers.get("X-Request-Id") ?? "",
          res.status,
          Number(res.headers.get("Retry-After")) || 0
        );
      }
      setOk(`релиз ${data.version} опубликован`);
      setVersion("");
      if (fileRef.current) fileRef.current.value = "";
      load();
    } catch (e) {
      setErr(e as ApiError);
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <div className="fs-l font-semibold">Релизы</div>
      <div className="fs-xs text-muted-foreground mt-1 mb-6">
        бинарники агента и канал обновлений: агенты скачивают их с этого сервера
      </div>
      <ErrNote err={err} />
      {ok ? <div className="fs-s text-primary mb-4">{ok}</div> : null}

      <PanelCard title="Опубликованные релизы" hint="свежие первыми; канал подписан release-ключом">
        {rows === null ? (
          <SkeletonRows rows={3} />
        ) : rows.length === 0 ? (
          <Empty text="релизов ещё нет" hint="загрузите первый бинарник агента" />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full fs-s">
              <thead>
                <tr className="text-left text-muted-foreground fs-xs">
                  <th className="py-1 pr-4 font-medium">версия</th>
                  <th className="py-1 pr-4 font-medium">канал</th>
                  <th className="py-1 pr-4 font-medium">sha256</th>
                  <th className="py-1 pr-4 font-medium">опубликовал</th>
                  <th className="py-1 font-medium">файл</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((r) => (
                  <tr key={r.channel + r.version} className="border-t border-border">
                    <td className="py-2 pr-4 font-mono">{r.version}</td>
                    <td className="py-2 pr-4">
                      <Badge>{r.channel}</Badge>
                    </td>
                    <td className="py-2 pr-4 font-mono text-muted-foreground">
                      {r.assets?.[0]?.sha256?.slice(0, 12) ?? "—"}
                    </td>
                    <td className="py-2 pr-4">
                      {r.published_by} · {(r.published_at ?? "").slice(0, 16).replace("T", " ")}
                    </td>
                    <td className="py-2">
                      {(r.assets ?? []).map((a) => (
                        <a
                          key={a.url}
                          href={a.url}
                          className="text-primary underline-offset-2 hover:underline"
                        >
                          {a.name}
                        </a>
                      ))}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </PanelCard>

      {can ? (
        <PanelCard title="Новый релиз" hint="версия должна быть выше последней в канале">
          <div className="grid max-w-[560px] grid-cols-[minmax(160px,max-content)_1fr] items-center gap-x-4 gap-y-3">
            <Label htmlFor="rver" className="fs-xs">
              версия
            </Label>
            <Input
              id="rver"
              placeholder="1.4.0"
              value={version}
              onChange={(e) => setVersion(e.target.value)}
              disabled={busy}
            />
            <Label htmlFor="rch" className="fs-xs">
              канал
            </Label>
            <EnumSelect
              value={channel}
              onChange={setChannel}
              ariaLabel="канал"
              disabled={busy}
              className="w-[220px]"
              options={[
                { value: "stable", label: "stable" },
                { value: "beta", label: "beta" },
              ]}
            />
            <Label htmlFor="rfile" className="fs-xs">
              бинарник
            </Label>
            <Input id="rfile" ref={fileRef} type="file" disabled={busy} />
          </div>
          <div className="flex flex-wrap items-center gap-3 pt-5">
            <Button onClick={publish} disabled={busy || !version.trim()}>
              {busy ? "загрузка…" : "загрузить релиз"}
            </Button>
            <span className="fs-xs text-muted-foreground">
              сервер сам посчитает sha256 и подпишет канал
            </span>
          </div>
        </PanelCard>
      ) : (
        <div className="fs-xs text-muted-foreground">загрузка релизов — только для оператора</div>
      )}
    </>
  );
}