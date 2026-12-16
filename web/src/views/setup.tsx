import { useEffect, useRef, useState } from "react";
import { api, ApiError, csrfToken } from "../api";
import { ErrNote, PanelCard, SkeletonRows } from "../ui";
import { Button } from "../components/ui/button";
import { Input } from "../components/ui/input";
import { Label } from "../components/ui/label";

type Session = { login: string; role: string };
type SetupInfo = {
  uploaded: boolean;
  version?: string;
  uploaded_by?: string;
  uploaded_at?: string;
  sha256?: string;
  size?: number;
};

// Инсталлятор агента (план 2026-12-16): машины скачивают krot-setup.exe
// по анонимной ссылке /install.exe; оператор загружает новые сборки здесь.
export function Setup(props: { session: Session }) {
  const [info, setInfo] = useState<SetupInfo | null>(null);
  const [err, setErr] = useState<ApiError | null>(null);
  const [ok, setOk] = useState("");
  const [version, setVersion] = useState("");
  const [busy, setBusy] = useState(false);
  const fileRef = useRef<HTMLInputElement>(null);
  const can = props.session.role === "operator";

  function load() {
    api<SetupInfo>("GET", "/setup")
      .then((d) => {
        setInfo(d);
        setErr(null);
      })
      .catch((e) => setErr(e as ApiError));
  }
  useEffect(load, []);

  async function upload() {
    setBusy(true);
    setErr(null);
    setOk("");
    try {
      const f = fileRef.current?.files?.[0];
      if (!f) throw new ApiError("field_validation", "выберите файл krot-setup.exe", "", 0, 0);
      const fd = new FormData();
      fd.append("version", version.trim());
      fd.append("file", f, f.name);
      const res = await fetch("/api/v1/setup", {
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
      setOk("инсталлятор загружен");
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
      <div className="fs-l font-semibold">Установка</div>
      <div className="fs-xs text-muted-foreground mt-1 mb-6">
        инсталлятор агента: окно, статус, обновление и починка на машине
      </div>
      <ErrNote err={err} />
      {ok ? <div className="fs-s text-primary mb-4">{ok}</div> : null}

      <PanelCard title="Скачивание для машин" hint="анонимная ссылка; инсталлятор сам берёт свежий агент с сервера">
        {info === null ? (
          <SkeletonRows rows={2} />
        ) : (
          <div className="flex flex-col gap-3">
            <div className="fs-s">
              {info.uploaded ? (
                <>
                  версия: <b className="font-mono">{info.version || "—"}</b> · загрузил{" "}
                  {info.uploaded_by || "—"} · {(info.uploaded_at ?? "").slice(0, 16).replace("T", " ")} ·
                  sha256 <span className="font-mono text-muted-foreground">{(info.sha256 ?? "").slice(0, 12)}</span>
                  {info.size ? ` · ${(info.size / 1048576).toFixed(1)} МБ` : ""}
                </>
              ) : (
                "инсталлятор ещё не загружен"
              )}
            </div>
            <div>
              <Button asChild disabled={!info.uploaded}>
                <a href="/install.exe">скачать krot-setup.exe</a>
              </Button>
            </div>
          </div>
        )}
      </PanelCard>

      {can ? (
        <PanelCard title="Новая сборка" hint="загруженный файл заменяет прежний; машины всегда качают последний">
          <div className="grid max-w-[560px] grid-cols-[minmax(160px,max-content)_1fr] items-center gap-x-4 gap-y-3">
            <Label htmlFor="sver" className="fs-xs">
              версия
            </Label>
            <Input
              id="sver"
              placeholder="1.0.0"
              value={version}
              onChange={(e) => setVersion(e.target.value)}
              disabled={busy}
            />
            <Label htmlFor="sfile" className="fs-xs">
              krot-setup.exe
            </Label>
            <Input id="sfile" ref={fileRef} type="file" accept=".exe" disabled={busy} />
          </div>
          <div className="flex flex-wrap items-center gap-3 pt-5">
            <Button onClick={upload} disabled={busy}>
              {busy ? "загрузка…" : "загрузить инсталлятор"}
            </Button>
            <span className="fs-xs text-muted-foreground">
              файл должен быть собран для Windows (GOOS=windows, без консоли)
            </span>
          </div>
        </PanelCard>
      ) : (
        <div className="fs-xs text-muted-foreground">загрузка инсталлятора — только для оператора</div>
      )}
    </>
  );
}