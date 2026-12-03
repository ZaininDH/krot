import { useCallback, useEffect, useState, type ReactNode } from "react";
import { api, ago, fmtStamp, ApiError } from "../api";
import { Badge, Chip, Empty, EnumSelect, ErrNote, GroupTitle, Row, Section, SkeletonRows, Tile, Usage } from "../ui";
import { eventWord, moduleWord, pct, payloadText, size, uptime } from "../format";
import {
  type DetailResp,
  type FieldDef,
  type Hardware,
  type HwDisk,
  type HwIface,
  type HwMonitor,
  type HwUser,
  type Location,
  type Person,
} from "../types";
import { AlertTriangle } from "lucide-react";
import { Button } from "../components/ui/button";
import { Input } from "../components/ui/input";
import { Label } from "../components/ui/label";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../components/ui/table";
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from "../components/ui/alert-dialog";

type Session = { login: string; role: string };

// NOTABLE: события, которые нужно видеть сразу. Рутинные приглушены.
const NOTABLE = ["hardware_changed", "machine_left_office", "block", "credential_revoked", "approve"];

// Сворачиваемые блоки карточки; порядок совпадает с порядком на странице.
// Свернутые блоки запоминаются: оператор наводит порядок один раз, а не
// после каждого перехода.
const SECTIONS = [
  "machine",
  "system",
  "cpu",
  "memory",
  "disks",
  "gpu",
  "network",
  "monitors",
  "users",
  "board",
  "rustdesk",
  "fields",
  "location",
  "snapshots",
  "events",
];
const SECTION_KEY = "krot.sections";

function loadSections(): Record<string, boolean> {
  try {
    const raw = localStorage.getItem(SECTION_KEY);
    return raw ? (JSON.parse(raw) as Record<string, boolean>) : {};
  } catch {
    return {};
  }
}

// Значение поля пишет только оператор; агентные поля сюда не попадают (spec §18).
function FieldControl(props: {
  def: FieldDef;
  value: string;
  people: Person[];
  locations: Location[];
  canWrite: boolean;
  onSave: (defId: number, v: string) => void;
}) {
  const def = props.def;
  const [value, setValue] = useState(props.value);
  const [note, setNote] = useState("");

  useEffect(() => {
    setValue(props.value);
    setNote("");
  }, [props.value]);

  function commit(v: string) {
    // optimistic: поле меняется сразу, откат показывается сообщением
    setValue(v);
    setNote("сохраняем…");
    props.onSave(def.id, v);
    setNote("сохранено");
  }

  const opts = def.options.split("\n").filter((x) => x !== "");

  let control: ReactNode = <span className="fs-xs text-muted-foreground">тип {def.type}</span>;
  if (def.type === "text") {
    control = (
      <Input
        value={value}
        onChange={(e) => setValue(e.target.value)}
        onBlur={() => commit(value)}
        disabled={!props.canWrite}
        aria-label={def.name}
        className="w-[240px] fs-s"
      />
    );
  } else if (def.type === "number") {
    control = (
      <Input
        inputMode="decimal"
        value={value}
        onChange={(e) => setValue(e.target.value)}
        onBlur={() => commit(value)}
        disabled={!props.canWrite}
        aria-label={def.name}
        className="w-[140px] fs-s"
      />
    );
  } else if (def.type === "date") {
    control = (
      <Input type="date" value={value} onChange={(e) => commit(e.target.value)} disabled={!props.canWrite} aria-label={def.name} className="w-[180px] fs-s" />
    );
  } else if (def.type === "bool") {
    control = (
      <EnumSelect
        value={value}
        onChange={commit}
        disabled={!props.canWrite}
        ariaLabel={def.name}
        className="w-[140px]"
        options={[
          { value: "", label: "—" },
          { value: "true", label: "да" },
          { value: "false", label: "нет" },
        ]}
      />
    );
  } else if (def.type === "select") {
    control = (
      <EnumSelect
        value={value}
        onChange={commit}
        disabled={!props.canWrite}
        ariaLabel={def.name}
        className="w-[240px]"
        options={[{ value: "", label: "—" }, ...opts.map((o) => ({ value: o, label: o }))]}
      />
    );
  } else if (def.type === "person") {
    control = (
      <EnumSelect
        value={value}
        onChange={commit}
        disabled={!props.canWrite}
        ariaLabel={def.name}
        className="w-[240px]"
        options={[{ value: "", label: "—" }, ...props.people.map((p) => ({ value: String(p.id), label: p.name }))]}
      />
    );
  } else if (def.type === "location") {
    control = (
      <EnumSelect
        value={value}
        onChange={commit}
        disabled={!props.canWrite}
        ariaLabel={def.name}
        className="w-[240px]"
        options={[
          { value: "", label: "—" },
          ...props.locations.map((l) => ({ value: String(l.id), label: l.city + (l.room ? " / " + l.room : "") })),
        ]}
      />
    );
  }

  return (
    <Row name={def.name + (def.required ? " *" : "")} desc={!props.canWrite ? "только чтение" : undefined}>
      {control}
      {note ? (
        <span className={note === "сохраняем…" ? "fs-xs text-muted-foreground" : "fs-xs text-online"} aria-live="polite">
          {note}
        </span>
      ) : null}
    </Row>
  );
}

// Модуль не прислан: это не «пусто», а «агент не собрал» (spec §18).
function Missing(props: { module: string }) {
  return (
    <Empty
      text={"модуль «" + moduleWord(props.module) + "» агент не прислал"}
      hint="сбор отключён в конфигурации или закончился ошибкой; список модулей — в конфигурации"
    />
  );
}

function NetworkTable(props: { list: HwIface[] }) {
  return (
    <Table>
      <TableHeader>
        <TableRow className="border-b border-border">
          <TableHead className="h-10 fs-xs">Интерфейс</TableHead>
          <TableHead className="h-10 fs-xs">MAC-адрес</TableHead>
          <TableHead className="h-10 fs-xs">IPv4</TableHead>
          <TableHead className="h-10 fs-xs">Шлюз</TableHead>
          <TableHead className="h-10 fs-xs text-right tabular-nums">Скорость</TableHead>
          <TableHead className="h-10 fs-xs">DHCP</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {props.list.map((n) => (
          <TableRow key={n.name + n.mac}>
            <TableCell className="fs-s">
              {n.name} {n.is_primary ? <Badge accent>основной</Badge> : null}
            </TableCell>
            <TableCell className="fs-s font-mono">{n.mac}</TableCell>
            <TableCell className="fs-s font-mono">{n.ipv4}</TableCell>
            <TableCell className="fs-s font-mono">{n.gateway}</TableCell>
            <TableCell className="fs-s text-right tabular-nums whitespace-nowrap">
              {n.speed_mbps ? n.speed_mbps + " Мбит/с" : "—"}
            </TableCell>
            <TableCell className="fs-s">{n.dhcp ? "да" : "нет"}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

function MonitorsTable(props: { list: HwMonitor[] }) {
  return (
    <Table>
      <TableHeader>
        <TableRow className="border-b border-border">
          <TableHead className="h-10 fs-xs">Производитель</TableHead>
          <TableHead className="h-10 fs-xs">Модель</TableHead>
          <TableHead className="h-10 fs-xs text-right tabular-nums">Разрешение</TableHead>
          <TableHead className="h-10 fs-xs">Серийный номер</TableHead>
          <TableHead className="h-10 fs-xs">EDID</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {props.list.map((m, i) => (
          <TableRow key={m.edid_hash + i}>
            <TableCell className="fs-s font-medium">{m.manufacturer}</TableCell>
            <TableCell className={"fs-s " + (m.model ? "" : "text-muted-foreground/60")}>{m.model || "—"}</TableCell>
            <TableCell className="fs-s text-right tabular-nums whitespace-nowrap">
              {m.native_w && m.native_h ? m.native_w + " × " + m.native_h : "—"}
            </TableCell>
            <TableCell className={"fs-s font-mono " + (m.serial ? "" : "text-muted-foreground/60")}>{m.serial || "—"}</TableCell>
            <TableCell className={"fs-s font-mono " + (m.edid_hash ? "" : "text-muted-foreground/60")}>
              {m.edid_hash ? m.edid_hash.slice(0, 12) : "—"}
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

function UsersTable(props: { list: HwUser[] }) {
  return (
    <Table>
      <TableHeader>
        <TableRow className="border-b border-border">
          <TableHead className="h-10 fs-xs">Учётная запись</TableHead>
          <TableHead className="h-10 fs-xs">Последний вход</TableHead>
          <TableHead className="h-10 fs-xs">Права</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {props.list.map((u) => (
          <TableRow key={u.name}>
            <TableCell className="fs-s font-medium">{u.name}</TableCell>
            <TableCell className="fs-s text-muted-foreground whitespace-nowrap">{u.last_logon ? fmtStamp(u.last_logon) : "—"}</TableCell>
            <TableCell className="fs-s">{u.is_admin ? <Badge accent>администратор</Badge> : <Badge>обычная</Badge>}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

// Диск рядом: название и характеристики слева, занятое место полосой справа.
function DiskRow(props: { d: HwDisk }) {
  const d = props.d;
  const used = d.size_mb - d.free_mb;
  return (
    <Row
      name={d.name || "накопитель"}
      desc={[d.type, "объём " + size(d.size_mb), "свободно " + size(d.free_mb), d.serial ? "серийник " + d.serial : ""]
        .filter((x) => x)
        .join(" · ")}
    >
      {d.system ? <Badge accent>системный</Badge> : null}
      <div className="w-[210px]">
        <Usage used={size(used)} total={size(d.size_mb)} pct={pct(used, d.size_mb)} />
      </div>
    </Row>
  );
}

function SlotRow(props: { s: { size_mb: number; type: string; speed: number; serial: string }; i: number }) {
  const s = props.s;
  return (
    <Row
      name={size(s.size_mb) + " " + s.type}
      desc={"слот " + (props.i + 1) + (s.speed ? " · " + s.speed + " МГц" : "") + (s.serial ? " · серийник " + s.serial : "")}
    >
      {null}
    </Row>
  );
}

export function DeviceDetail(props: { code: string; session: Session }) {
  const [data, setData] = useState<DetailResp | null>(null);
  const [defs, setDefs] = useState<FieldDef[] | null>(null);
  const [people, setPeople] = useState<Person[] | null>(null);
  const [locations, setLocations] = useState<Location[] | null>(null);
  const [events, setEvents] = useState<any[] | null>(null);
  const [state, setState] = useState<"loading" | "ok">("loading");
  const [err, setErr] = useState<ApiError | null>(null);
  const [busy, setBusy] = useState(false);
  const [reason, setReason] = useState("");
  const [linkCode, setLinkCode] = useState("");
  const [revoke, setRevoke] = useState(false);
  const [open, setOpen] = useState<Record<string, boolean>>(loadSections);

  const sec = (id: string) => open[id] !== false;
  function toggle(id: string, v: boolean) {
    const next = { ...open, [id]: v };
    setOpen(next);
    localStorage.setItem(SECTION_KEY, JSON.stringify(next));
  }
  function collapseAll(v: boolean) {
    const next: Record<string, boolean> = {};
    for (const id of SECTIONS) next[id] = v;
    setOpen(next);
    localStorage.setItem(SECTION_KEY, JSON.stringify(next));
  }
  const head = (id: string) => (v: boolean) => toggle(id, v);

  const load = useCallback(async () => {
    setState("loading");
    try {
      const d = await api<DetailResp>("GET", "/devices/" + props.code);
      setData(d);
      setErr(null);
      const evs = await api<{ events: any[] | null }>("GET", "/events?device_id=" + d.device.id + "&limit=50");
      setEvents(evs.events);
    } catch (e) {
      setErr(e as ApiError);
    }
    try {
      const f = await api<{ fields: FieldDef[] | null }>("GET", "/fields");
      setDefs(f.fields);
      const p = await api<{ people: Person[] | null }>("GET", "/people");
      setPeople(p.people);
      const l = await api<{ locations: Location[] | null }>("GET", "/locations");
      setLocations(l.locations);
    } catch (e) {
      setErr(e as ApiError);
    }
    setState("ok");
  }, [props.code]);

  useEffect(() => {
    load();
  }, [load]);

  const can = props.session.role === "operator";

  async function act(path: string, body: Record<string, string> = {}) {
    setBusy(true);
    try {
      await api("POST", "/devices/" + props.code + path, body);
      setErr(null);
      await load();
    } catch (e) {
      setErr(e as ApiError);
    }
    setBusy(false);
  }

  async function saveField(defId: number, value: string) {
    try {
      await api("POST", "/devices/" + props.code + "/fields", { field_id: defId, value });
      setErr(null);
      await load();
    } catch (e) {
      setErr(e as ApiError);
    }
  }

  if (state === "loading") return <SkeletonRows rows={10} />;

  if (!data)
    return (
      <>
        <ErrNote err={err} />
        <Empty text="карточка не получена" hint="проверьте код машины" />
      </>
    );

  const dev = data.device;
  const hw: Hardware = data.hardware ?? {};
  const disks = hw.disks ?? [];
  const diskTotal = disks.reduce((a, d) => a + d.size_mb, 0);
  const diskFree = disks.reduce((a, d) => a + d.free_mb, 0);
  const mem = hw.memory;
  const cpu = hw.cpu;

  return (
    <>
      <ErrNote err={err} />
      <div className="mb-2 fs-xs text-muted-foreground">
        <a href="#/devices">Машины</a> / <span className="font-mono">{dev.code}</span>
      </div>
      <div className="flex flex-wrap items-baseline gap-3">
        <span className="fs-xl font-semibold font-mono text-link-code">{dev.code}</span>
        <span className="fs-m text-muted-foreground">{dev.hostname || "имя не прислано"}</span>
      </div>
      <div className="fs-xs text-muted-foreground mt-1 mb-2 flex flex-wrap items-center gap-3">
        <span>последний репорт {ago(dev.last_report_at)}</span>
        <Button variant="outline" size="sm" onClick={() => collapseAll(false)}>
          свернуть всё
        </Button>
        <Button variant="outline" size="sm" onClick={() => collapseAll(true)}>
          развернуть всё
        </Button>
      </div>

      <div className="grid gap-3 mb-6 grid-cols-[repeat(auto-fit,minmax(180px,1fr))]">
        <Tile
          k="Процессор"
          v={cpu ? cpu.cores + " ядер · " + cpu.logical + " потоков" : "—"}
          sub={cpu ? cpu.name + " · " + cpu.speed_mhz + " МГц" : "модуль не прислан"}
        />
        {mem ? (
          <Tile
            k="Память"
            v={size(mem.used_mb) + " из " + size(mem.total_mb)}
            sub={pct(mem.used_mb, mem.total_mb) + "% занято"}
            pct={pct(mem.used_mb, mem.total_mb)}
          />
        ) : (
          <Tile k="Память" v="—" sub="модуль не прислан" />
        )}
        {disks.length > 0 ? (
          <Tile
            k="Накопители"
            v={size(diskTotal)}
            sub={"свободно " + size(diskFree) + " · " + disks.length + " шт"}
            pct={pct(diskTotal - diskFree, diskTotal)}
          />
        ) : (
          <Tile k="Накопители" v="—" sub="модуль не прислан" />
        )}
        <Tile k="За компьютером" v={hw.base?.logged_user || "—"} sub={hw.base ? "консоль: " + (hw.base.console_user || "—") : ""} />
        <Tile k="RustDesk" v={hw.rustdesk?.id || "—"} sub={hw.rustdesk ? "версия " + (hw.rustdesk.version || "—") : ""} />
        <Tile k="Последний репорт" v={ago(dev.last_report_at)} sub={dev.last_report_at ? fmtStamp(dev.last_report_at) : "репортов не было"} />
      </div>

      <Section id="machine" title="Машина" open={sec("machine")} onOpenChange={head("machine")}>
        <Row name="Состояние">
          <div className="flex flex-wrap items-center gap-4">
            {dev.state === "blocked" && dev.block_reason ? (
              <Chip state="blocked" text={"заблокировано: " + dev.block_reason} />
            ) : (
              <Chip state={dev.state} />
            )}
            <Chip state={data.online ? "online" : "offline"} />
            <Chip state="linked" text={"источник: " + (dev.source === "agent" ? "агент" : "ручная запись")} />
          </div>
        </Row>
        <Row name="Создана" desc="запись завелась при первом репорте агента">
          <span className="fs-s font-mono whitespace-nowrap">{fmtStamp(dev.created_at)}</span>
        </Row>
        <Row name="Одобрена">
          <span className="fs-s font-mono whitespace-nowrap">{fmtStamp(dev.approved_at)}</span>
        </Row>
        <Row name="Узнаваемый код машины" desc="не меняется после одобрения">
          <span className="fs-s font-mono font-semibold text-link-code">{dev.code}</span>
        </Row>
        <Row name="Идентификатор агента" desc="uuid, по которому агент узнаёт себя после переустановки">
          <span className="fs-s font-mono break-all">{dev.agent_uuid}</span>
        </Row>
        <Row name="Версия агента" desc="версия из последнего принятого репорта">
          <span className="fs-s font-mono whitespace-nowrap">{data.snapshots?.[0]?.agent_version || "—"}</span>
        </Row>
        {can ? (
          <Row name="Действия" stack>
            <div className="flex flex-wrap items-center justify-end gap-2">
              {dev.state === "pending" ? (
                <Button size="sm" onClick={() => act("/approve")} disabled={busy}>
                  одобрить
                </Button>
              ) : null}
              {dev.state === "blocked" ? (
                <Button size="sm" variant="outline" onClick={() => act("/unblock")} disabled={busy}>
                  разблокировать
                </Button>
              ) : null}
              {dev.state !== "blocked" ? (
                <form
                  onSubmit={(e) => {
                    e.preventDefault();
                    act("/block", { reason });
                  }}
                  className="flex items-center gap-2"
                >
                  <Label htmlFor="reason" className="fs-xs">
                    причина блокировки
                  </Label>
                  <Input id="reason" value={reason} onChange={(e) => setReason(e.target.value)} className="w-[220px] fs-s" />
                  <Button size="sm" variant="outline" type="submit" disabled={busy || reason === ""}>
                    заблокировать
                  </Button>
                </form>
              ) : null}
              <Button size="sm" variant="destructive" onClick={() => setRevoke(true)} disabled={busy}>
                отозвать credential
              </Button>
            </div>
          </Row>
        ) : null}
      </Section>

      {hw.base ? (
        <Section id="system" title="Система" open={sec("system")} onOpenChange={head("system")}>
          <Row name="Имя машины">
            <span className="fs-s">{hw.base.hostname}</span>
          </Row>
          <Row name="Операционная система">
            <span className="fs-s">{hw.base.os_name}</span>
          </Row>
          <Row name="Сборка">
            <span className="fs-s font-mono">{hw.base.os_build}</span>
          </Row>
          <Row name="Разрядность">
            <span className="fs-s">{hw.base.arch}</span>
          </Row>
          <Row name="Без перезагрузки">
            <span className="fs-s">{uptime(hw.base.uptime_sec)}</span>
          </Row>
          <Row name="Вошёл в систему">
            <span className="fs-s">{hw.base.logged_user}</span>
          </Row>
          <Row name="Консольный пользователь">
            <span className="fs-s">{hw.base.console_user}</span>
          </Row>
        </Section>
      ) : (
        <Section id="system" title="Система" open={sec("system")} onOpenChange={head("system")}>
          <Missing module="base" />
        </Section>
      )}

      {cpu ? (
        <Section id="cpu" title="Процессор" open={sec("cpu")} onOpenChange={head("cpu")}>
          <Row name={cpu.name}>
            <span className="fs-s font-mono whitespace-nowrap">{cpu.speed_mhz} МГц</span>
          </Row>
          <Row name="Ядер и потоков">
            <span className="fs-s font-mono tabular-nums">
              {cpu.cores} / {cpu.logical}
            </span>
          </Row>
        </Section>
      ) : (
        <Section id="cpu" title="Процессор" open={sec("cpu")} onOpenChange={head("cpu")}>
          <Missing module="cpu" />
        </Section>
      )}

      {mem ? (
        <Section id="memory" title="Память" open={sec("memory")} onOpenChange={head("memory")}>
          <Row name="Всего и занято">
            <div className="w-[240px]">
              <Usage used={size(mem.used_mb)} total={size(mem.total_mb)} pct={pct(mem.used_mb, mem.total_mb)} />
            </div>
          </Row>
          {mem.slots && mem.slots.length > 0 ? (
            <>
              <GroupTitle text="Планки памяти" />
              {mem.slots.map((s, i) => (
                <SlotRow key={s.serial + i} s={s} i={i} />
              ))}
            </>
          ) : (
            <Row name="Планки памяти" desc="модуль собрался, но планок не нашёл">
              {null}
            </Row>
          )}
        </Section>
      ) : (
        <Section id="memory" title="Память" open={sec("memory")} onOpenChange={head("memory")}>
          <Missing module="memory" />
        </Section>
      )}

      {disks.length > 0 ? (
        <Section id="disks" title="Накопители" open={sec("disks")} onOpenChange={head("disks")}>
          {disks.map((d, i) => (
            <DiskRow key={d.serial + i} d={d} />
          ))}
        </Section>
      ) : (
        <Section id="disks" title="Накопители" open={sec("disks")} onOpenChange={head("disks")}>
          <Missing module="disks" />
        </Section>
      )}

      {hw.gpu && hw.gpu.length > 0 ? (
        <Section id="gpu" title="Видеокарты" open={sec("gpu")} onOpenChange={head("gpu")}>
          {hw.gpu.map((g, i) => (
            <Row key={g.name + i} name={g.name} desc={"видеопамять " + size(g.vram_mb) + (g.driver_version ? " · драйвер " + g.driver_version : "")}>
              {null}
            </Row>
          ))}
        </Section>
      ) : (
        <Section id="gpu" title="Видеокарты" open={sec("gpu")} onOpenChange={head("gpu")}>
          <Missing module="gpu" />
        </Section>
      )}

      {hw.network && hw.network.length > 0 ? (
        <Section id="network" title="Сеть" open={sec("network")} onOpenChange={head("network")}>
          <NetworkTable list={hw.network} />
        </Section>
      ) : (
        <Section id="network" title="Сеть" open={sec("network")} onOpenChange={head("network")}>
          <Missing module="network" />
        </Section>
      )}

      {hw.monitors && hw.monitors.length > 0 ? (
        <Section id="monitors" title="Мониторы" open={sec("monitors")} onOpenChange={head("monitors")}>
          <MonitorsTable list={hw.monitors} />
        </Section>
      ) : (
        <Section id="monitors" title="Мониторы" open={sec("monitors")} onOpenChange={head("monitors")}>
          <Missing module="monitors" />
        </Section>
      )}

      {hw.users && hw.users.length > 0 ? (
        <Section id="users" title="Пользователи Windows" open={sec("users")} onOpenChange={head("users")}>
          <UsersTable list={hw.users} />
        </Section>
      ) : (
        <Section id="users" title="Пользователи Windows" open={sec("users")} onOpenChange={head("users")}>
          <Missing module="users" />
        </Section>
      )}

      {hw.board || hw.bios ? (
        <Section id="board" title="Плата и BIOS" open={sec("board")} onOpenChange={head("board")}>
          {hw.board ? (
            <>
              <Row name="Плата" desc={hw.board.product}>
                <span className="fs-s">{hw.board.manufacturer}</span>
              </Row>
              <Row name="Серийный номер платы">
                <span className="fs-s font-mono break-all">{hw.board.serial}</span>
              </Row>
              <Row name="UUID">
                <span className="fs-s font-mono break-all">{hw.board.uuid}</span>
              </Row>
            </>
          ) : (
            <Missing module="board" />
          )}
          {hw.bios ? (
            <>
              <Row name="BIOS" desc={hw.bios.version}>
                <span className="fs-s">{hw.bios.manufacturer}</span>
              </Row>
              <Row name="Дата релиза BIOS">
                <span className="fs-s font-mono whitespace-nowrap">{hw.bios.release_date}</span>
              </Row>
            </>
          ) : (
            <Missing module="bios" />
          )}
        </Section>
      ) : null}

      <Section id="rustdesk" title="Удалённый доступ (RustDesk)" open={sec("rustdesk")} onOpenChange={head("rustdesk")}>
        {hw.rustdesk ? (
          <>
            <Row name="ID">
              <span className="fs-s font-mono">{hw.rustdesk.id}</span>
            </Row>
            <Row name="Версия">
              <span className="fs-s font-mono">{hw.rustdesk.version}</span>
            </Row>
            <Row name="Путь конфигурации">
              <span className="fs-s font-mono break-all">{hw.rustdesk.config_path}</span>
            </Row>
          </>
        ) : (
          <Missing module="rustdesk" />
        )}
      </Section>

      <Section id="fields" title="Учёт" hint="поля заполняет оператор; агент их не трогает" open={sec("fields")} onOpenChange={head("fields")}>
        {!defs || defs.length === 0 ? (
          <Empty text="полей нет" hint="определения создаются в справочниках" />
        ) : (
          defs.map((d) => (
            <FieldControl
              key={d.id}
              def={d}
              value={data.fields?.find((v) => v.field_def_id === d.id)?.value ?? ""}
              people={people ?? []}
              locations={locations ?? []}
              canWrite={can}
              onSave={saveField}
            />
          ))
        )}
      </Section>

      <Section id="location" title="Местоположение и связь" open={sec("location")} onOpenChange={head("location")}>
        <Row name="Наблюдаемый ip" desc="агент прислает ip, с которого шёл репорт">
          <span className="fs-s font-mono">{dev.seen_public_ip || "—"}</span>
        </Row>
        <Row name="Наблюдаемый город">
          <span className="fs-s">{dev.seen_geo || "—"}</span>
        </Row>
        <Row name="Связь с ручной записью" desc="машина, заведенная руками, привязывается по коду">
          {dev.linked_device_id ? <Chip state="linked" text={"связано с записью id " + dev.linked_device_id} /> : <span className="fs-xs text-muted-foreground">связи нет</span>}
        </Row>
        {can ? (
          <Row name="Привязать запись" stack>
            <form
              onSubmit={(e) => {
                e.preventDefault();
                act("/link", { target_code: linkCode });
              }}
              className="flex flex-wrap items-center gap-2"
            >
              <Label htmlFor="link" className="fs-xs">
                код машины
              </Label>
              <Input id="link" value={linkCode} onChange={(e) => setLinkCode(e.target.value)} placeholder="KR-XXXX" className="w-[150px] fs-s" />
              <Button size="sm" type="submit" disabled={busy || linkCode === ""}>
                связать
              </Button>
              {dev.linked_device_id ? (
                <Button size="sm" variant="outline" type="button" onClick={() => act("/unlink")} disabled={busy}>
                  развязать
                </Button>
              ) : null}
            </form>
          </Row>
        ) : null}
      </Section>

      <Section id="snapshots" title="Снимки" hint="каждый репорт хранится отдельным снимком; повтор одного и того же тела не заводится" open={sec("snapshots")} onOpenChange={head("snapshots")}>
        {!data.snapshots || data.snapshots.length === 0 ? (
          <Empty text="снимков нет" />
        ) : (
          <Table>
            <TableHeader>
              <TableRow className="border-b border-border">
                <TableHead className="h-10 fs-xs">Собрано</TableHead>
                <TableHead className="h-10 fs-xs">Принято</TableHead>
                <TableHead className="h-10 fs-xs">Агент</TableHead>
                <TableHead className="h-10 fs-xs text-right tabular-nums">Размер</TableHead>
                <TableHead className="h-10 fs-xs">Контрольная сумма</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {data.snapshots.map((s) => (
                <TableRow key={s.collected_at + s.sha256}>
                  <TableCell className="fs-s whitespace-nowrap">{fmtStamp(s.collected_at)}</TableCell>
                  <TableCell className="fs-s text-muted-foreground whitespace-nowrap">{fmtStamp(s.accepted_at)}</TableCell>
                  <TableCell className="fs-s font-mono whitespace-nowrap">{s.agent_version || "—"}</TableCell>
                  <TableCell className="fs-s text-right tabular-nums">{(s.size / 1024).toFixed(1)} КБ</TableCell>
                  <TableCell className="fs-s font-mono">{s.sha256.slice(0, 16)}…</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
        {data.first_snapshot_at ? (
          <div className="fs-xs text-muted-foreground pt-3">первый снимок: {fmtStamp(data.first_snapshot_at)}</div>
        ) : null}
      </Section>

      <Section id="events" title="Журнал машины" open={sec("events")} onOpenChange={head("events")}>
        {!events || events.length === 0 ? (
          <Empty text="событий по машине нет" />
        ) : (
          <Table>
            <TableHeader>
              <TableRow className="border-b border-border">
                <TableHead className="h-10 fs-xs">Событие</TableHead>
                <TableHead className="h-10 fs-xs">Кто</TableHead>
                <TableHead className="h-10 fs-xs">Когда</TableHead>
                <TableHead className="h-10 fs-xs">Подробности</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {events.map((e) => (
                <TableRow key={e.id}>
                  <TableCell className="fs-s">
                    <Badge accent={NOTABLE.includes(e.type)}>{eventWord(e.type)}</Badge>
                  </TableCell>
                  <TableCell className="fs-s">{e.actor}</TableCell>
                  <TableCell className="fs-s text-muted-foreground whitespace-nowrap">{fmtStamp(e.at)}</TableCell>
                  <TableCell className="fs-s text-muted-foreground">{payloadText(e.payload)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </Section>

      {/* отзыв credential: отдельный подтверждающий диалог, не confirm() */}
      <AlertDialog open={revoke} onOpenChange={setRevoke}>
        <AlertDialogContent className="max-w-md">
          <AlertDialogHeader>
            <AlertDialogTitle className="fs-m">
              <span className="flex items-center gap-2">
                <AlertTriangle className="size-4 text-warn" aria-hidden="true" />
                Отозвать credential {dev.code}?
              </span>
            </AlertDialogTitle>
            <AlertDialogDescription className="fs-xs">
              агент перестанет отправлять данные. Восстановить credential можно только выдав новый и переустановив агент.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>отмена</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() => {
                setRevoke(false);
                act("/revoke");
              }}
            >
              отозвать
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
