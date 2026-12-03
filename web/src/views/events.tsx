import { useEffect, useState } from "react";
import { api, fmtStamp, ApiError } from "../api";
import { Badge, Empty, EnumSelect, ErrNote, PanelCard, SkeletonRows } from "../ui";
import { eventWord, payloadText } from "../format";
import { Input } from "../components/ui/input";
import { Label } from "../components/ui/label";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../components/ui/table";

const TYPES = [
  "",
  "enroll",
  "approve",
  "block",
  "unblock",
  "credential_revoked",
  "credential_reissued",
  "link",
  "unlink",
  "field_updated",
  "machine_left_office",
  "hardware_changed",
  "user_login",
  "user_logout",
  "user_added",
  "user_deleted",
  "config_published",
];

type Codes = Record<string, string>;

export function Events() {
  const [events, setEvents] = useState<any[] | null>(null);
  const [codes, setCodes] = useState<Codes>({});
  const [state, setState] = useState<"loading" | "ok">("loading");
  const [err, setErr] = useState<ApiError | null>(null);
  const [type, setType] = useState("");
  const [actor, setActor] = useState("");
  const [device, setDevice] = useState("");

  useEffect(() => {
    api<{ devices: { id: number; code: string }[] | null }>("GET", "/devices?per_page=500")
      .then((d) => {
        const map: Codes = {};
        for (const dev of d.devices ?? []) map[String(dev.id)] = dev.code;
        setCodes(map);
      })
      .catch(() => {
        /* карта кодов украшение: лента читается и без неё */
      });
  }, []);

  useEffect(() => {
    setState("loading");
    const p = new URLSearchParams();
    if (type) p.set("type", type);
    if (actor) p.set("actor", actor);
    if (device) p.set("device_id", device);
    p.set("limit", "200");
    api<{ events: any[] | null }>("GET", "/events?" + p.toString())
      .then((d) => {
        setEvents(d.events);
        setErr(null);
      })
      .catch((e) => setErr(e as ApiError))
      .finally(() => setState("ok"));
  }, [type, actor, device]);

  return (
    <>
      <ErrNote err={err} />
      <div className="mb-6 flex flex-wrap items-center gap-x-3 gap-y-2">
        <Label htmlFor="etype" className="fs-xs">
          событие
        </Label>
        <EnumSelect
          value={type}
          onChange={setType}
          ariaLabel="тип события"
          className="w-[220px]"
          options={TYPES.map((t) => ({ value: t, label: t === "" ? "все" : eventWord(t) }))}
        />
        <Label htmlFor="eactor" className="fs-xs">
          кто
        </Label>
        <Input id="eactor" value={actor} onChange={(e) => setActor(e.target.value)} placeholder="имя оператора" className="w-[200px] fs-s" />
        <Label htmlFor="edev" className="fs-xs">
          код машины (id)
        </Label>
        <Input id="edev" inputMode="numeric" value={device} onChange={(e) => setDevice(e.target.value)} className="w-[110px] fs-s" />
        <span className="fs-xs text-muted-foreground">200 последних</span>
      </div>

      {state === "loading" ? <SkeletonRows rows={8} /> : null}

      {state === "ok" && (!events || events.length === 0) ? (
        <Empty text="событий нет" hint="журнал пишется на каждое изменение и на каждый репорт" />
      ) : null}

      {state === "ok" && events && events.length > 0 ? (
        <PanelCard title="Журнал" hint="обыдные события приглушены, заметные (железо, уезд, блок, отзыв) — акцентом">
          <Table>
            <TableHeader>
              <TableRow className="border-b border-border">
                <TableHead className="h-10 fs-xs">Событие</TableHead>
                <TableHead className="h-10 fs-xs">Машина</TableHead>
                <TableHead className="h-10 fs-xs">Кто</TableHead>
                <TableHead className="h-10 fs-xs">Когда</TableHead>
                <TableHead className="h-10 fs-xs">Подробности</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {events.map((e) => {
                const code = codes[String(e.device_id)];
                return (
                  <TableRow key={e.id}>
                    <TableCell className="fs-s">
                      <Badge
                        accent={[
                          "hardware_changed",
                          "machine_left_office",
                          "block",
                          "credential_revoked",
                          "approve",
                        ].includes(e.type)}
                      >
                        {eventWord(e.type)}
                      </Badge>
                    </TableCell>
                    <TableCell className="fs-s whitespace-nowrap">
                      {e.device_id ? (
                        code ? (
                          <a href={"#/device/" + code} className="font-mono font-semibold text-link-code">
                            {code}
                          </a>
                        ) : (
                          e.device_id
                        )
                      ) : (
                        <span className="text-muted-foreground/60">—</span>
                      )}
                    </TableCell>
                    <TableCell className="fs-s">{e.actor}</TableCell>
                    <TableCell className="fs-s whitespace-nowrap text-muted-foreground">{fmtStamp(e.at)}</TableCell>
                    <TableCell className="fs-s text-muted-foreground">{payloadText(e.payload)}</TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        </PanelCard>
      ) : null}
    </>
  );
}
