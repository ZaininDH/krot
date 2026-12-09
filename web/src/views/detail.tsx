import { useCallback, useEffect, useState, type ReactNode } from "react";
import { api, ago, fmtStamp, ApiError } from "../api";
import { Badge, Chip, Empty, EnumSelect, ErrNote, Row, SkeletonRows, Tile, Usage } from "../ui";
import { eventWord, moduleWord, pct, payloadText, pluralDays, size, uptime } from "../format";
import {
  type DetailResp,
  type DeviceGroup,
  type FieldDef,
  type Hardware,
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
import { cn } from "../lib/utils";

type Session = { login: string; role: string };

// NOTABLE: события, которые нужно видеть сразу. Рутинные приглушены.
const NOTABLE = ["hardware_changed", "machine_left_office", "block", "credential_revoked", "approve"];

// OPS_JOURNAL: «Журнал устройства» показывает только действия людей на сайте —
// учётные поля, группы, привязка, блокировки и credential-операции. События,
// которые агент присылает сам (репорты, входы), живут в «Журнале машины».
const OPS_JOURNAL = [
  "approve",
  "block",
  "unblock",
  "credential_revoked",
  "credential_reissued",
  "link",
  "unlink",
  "field_updated",
  "device_group_set",
];

// Вкладки карточки: своё подменю слева, состояние запоминается (krot.detailtab).
const TABS: [string, string][] = [
  ["main", "Главная"],
  ["specs", "Технические характеристики"],
  ["disks", "Диски"],
  ["ops", "Журнал устройства"],
  ["events", "Журнал машины"],
  ["snapshots", "Снимки"],
];
const TAB_KEY = "krot.detailtab";

function loadTab(): string {
  try {
    const t = localStorage.getItem(TAB_KEY);
    return TABS.some(([id]) => id === t) ? (t as string) : "main";
  } catch {
    return "main";
  }
}

// Значение поля пишет только оператор; агентные поля сюда не попадают (spec §18).
// Ячейка сетки «Учёта»: подпись сверху, контрол во всю ширину ячейки.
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
        className="w-full fs-s"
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
        className="w-full fs-s"
      />
    );
  } else if (def.type === "date") {
    control = (
      <Input type="date" value={value} onChange={(e) => commit(e.target.value)} disabled={!props.canWrite} aria-label={def.name} className="w-full fs-s" />
    );
  } else if (def.type === "bool") {
    control = (
      <EnumSelect
        value={value}
        onChange={commit}
        disabled={!props.canWrite}
        ariaLabel={def.name}
        className="w-full"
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
        className="w-full"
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
        className="w-full"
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
        className="w-full"
        options={[
          { value: "", label: "—" },
          ...props.locations.map((l) => ({ value: String(l.id), label: l.city + (l.room ? " / " + l.room : "") })),
        ]}
      />
    );
  }

  return (
    <div className="min-w-0">
      <div className="fs-xs text-muted-foreground mb-1">
        {def.name}
        {def.required ? " *" : ""}
        {!props.canWrite ? " · только чтение" : ""}
      </div>
      {control}
      {note ? (
        <div className={note === "сохраняем…" ? "fs-xs text-muted-foreground mt-1" : "fs-xs text-online mt-1"} aria-live="polite">
          {note}
        </div>
      ) : null}
    </div>
  );
}

// ---- Технические характеристики: компактные таблички «параметр — значение» ----

function SpecBlock(props: { title: string; children: ReactNode }) {
  return (
    <div className="mb-3 rounded-lg border bg-card px-4 py-3">
      <div className="fs-s font-semibold mb-1">{props.title}</div>
      {props.children}
    </div>
  );
}

function Spec(props: { k: string; v: ReactNode }) {
  return (
    <div className="flex items-baseline justify-between gap-4 border-t border-border/50 py-1 first:border-t-0">
      <span className="fs-xs text-muted-foreground whitespace-nowrap">{props.k}</span>
      <span className="fs-xs text-right min-w-0 break-words">{props.v}</span>
    </div>
  );
}

// Модуль не прислан: это не «пусто», а «агент не собрал» (spec §18).
function MissingNote(props: { module: string }) {
  return <div className="fs-xs text-muted-foreground/70 py-0.5">модуль «{moduleWord(props.module)}» агент не прислал</div>;
}

// Компактная таблица: тот же Table, но плотные строки и мелкий шрифт.
const CT = "text-xs [&_th]:h-7 [&_th]:px-2 [&_th]:fs-xs [&_td]:px-2 [&_td]:py-1";

function CompactNetwork(props: { list: HwIface[] }) {
  return (
    <Table className={CT}>
      <TableHeader>
        <TableRow>
          <TableHead>Интерфейс</TableHead>
          <TableHead>MAC</TableHead>
          <TableHead>IPv4</TableHead>
          <TableHead>Шлюз</TableHead>
          <TableHead className="text-right">Мбит/с</TableHead>
          <TableHead>DHCP</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {props.list.map((n) => (
          <TableRow key={n.name + n.mac}>
            <TableCell className="fs-xs">
              {n.name} {n.is_primary ? <Badge accent>осн.</Badge> : null}
            </TableCell>
            <TableCell className="fs-xs font-mono">{n.mac}</TableCell>
            <TableCell className="fs-xs font-mono">{n.ipv4}</TableCell>
            <TableCell className="fs-xs font-mono">{n.gateway}</TableCell>
            <TableCell className="fs-xs text-right tabular-nums">{n.speed_mbps || "—"}</TableCell>
            <TableCell className="fs-xs">{n.dhcp ? "да" : "нет"}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

function CompactMonitors(props: { list: HwMonitor[] }) {
  return (
    <Table className={CT}>
      <TableHeader>
        <TableRow>
          <TableHead>Производитель</TableHead>
          <TableHead>Модель</TableHead>
          <TableHead className="text-right">Разрешение</TableHead>
          <TableHead>Серийный номер</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {props.list.map((m, i) => (
          <TableRow key={m.edid_hash + i}>
            <TableCell className="fs-xs font-medium">{m.manufacturer}</TableCell>
            <TableCell className="fs-xs">{m.model || "—"}</TableCell>
            <TableCell className="fs-xs text-right tabular-nums whitespace-nowrap">
              {m.native_w && m.native_h ? m.native_w + " × " + m.native_h : "—"}
            </TableCell>
            <TableCell className="fs-xs font-mono">{m.serial || "—"}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

function CompactUsers(props: { list: HwUser[] }) {
  return (
    <Table className={CT}>
      <TableHeader>
        <TableRow>
          <TableHead>Учётная запись</TableHead>
          <TableHead>Последний вход</TableHead>
          <TableHead>Права</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {props.list.map((u) => (
          <TableRow key={u.name}>
            <TableCell className="fs-xs font-medium">{u.name}</TableCell>
            <TableCell className="fs-xs text-muted-foreground whitespace-nowrap">{u.last_logon ? fmtStamp(u.last_logon) : "—"}</TableCell>
            <TableCell className="fs-xs">{u.is_admin ? "администратор" : "обычная"}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

// Общий вид журнала: таблица событий.
function EventsTable(props: { events: any[] }) {
  if (!props.events || props.events.length === 0) return <Empty text="событий нет" />;
  return (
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
        {props.events.map((e) => (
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
  );
}

export function DeviceDetail(props: { code: string; session: Session }) {
  const [data, setData] = useState<DetailResp | null>(null);
  const [defs, setDefs] = useState<FieldDef[] | null>(null);
  const [people, setPeople] = useState<Person[] | null>(null);
  const [locations, setLocations] = useState<Location[] | null>(null);
  const [groups, setGroups] = useState<DeviceGroup[] | null>(null);
  const [events, setEvents] = useState<any[] | null>(null);
  const [state, setState] = useState<"loading" | "ok">("loading");
  const [err, setErr] = useState<ApiError | null>(null);
  const [busy, setBusy] = useState(false);
  const [reason, setReason] = useState("");
  const [revoke, setRevoke] = useState(false);
  const [tab, setTab] = useState<string>(loadTab);

  function pickTab(t: string) {
    setTab(t);
    try {
      localStorage.setItem(TAB_KEY, t);
    } catch {
      /* приватный режим: вкладка не запомнится */
    }
  }

  const load = useCallback(async () => {
    setState("loading");
    try {
      const d = await api<DetailResp>("GET", "/devices/" + props.code);
      setData(d);
      setErr(null);
      const evs = await api<{ events: any[] | null }>("GET", "/events?device_id=" + d.device.id + "&limit=200");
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
      const g = await api<{ groups: DeviceGroup[] | null }>("GET", "/groups");
      setGroups(g.groups);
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

  async function saveGroup(groupId: number) {
    try {
      await api("POST", "/devices/" + props.code + "/group", { group_id: groupId });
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
  const opsEvents = (events ?? []).filter((e) => OPS_JOURNAL.includes(e.type));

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
      <div className="fs-xs text-muted-foreground mt-1 mb-5">
        последний репорт {ago(dev.last_report_at)}
        {dev.last_report_at ? " · " + fmtStamp(dev.last_report_at) : ""}
      </div>

      <div className="flex flex-col gap-6 md:flex-row">
        {/* подменю карточки: слева на широком экране, лентой сверху на узком */}
        <nav aria-label="разделы карточки" className="flex shrink-0 flex-row flex-wrap gap-1 md:w-56 md:flex-col">
          {TABS.map(([id, label]) => (
            <button
              key={id}
              type="button"
              aria-current={tab === id ? "page" : undefined}
              onClick={() => pickTab(id)}
              className={cn(
                "fs-s rounded-md px-3 py-2 text-left text-muted-foreground transition-colors hover:bg-accent hover:text-foreground",
                tab === id && "bg-secondary font-medium text-foreground"
              )}
            >
              {label}
            </button>
          ))}
        </nav>

        <div className="min-w-0 flex-1">
          {tab === "main" ? (
            <>
              <div className="grid gap-3 mb-6 grid-cols-1 sm:grid-cols-2 lg:grid-cols-4">
                <Tile k="За компьютером" v={hw.base?.logged_user || "—"} sub={hw.base ? "консоль: " + (hw.base.console_user || "—") : ""} />
                <Tile k="RustDesk" v={hw.rustdesk?.id || "—"} sub={hw.rustdesk ? "версия " + (hw.rustdesk.version || "—") : ""} />
                <Tile k="Последний репорт" v={ago(dev.last_report_at)} sub={dev.last_report_at ? fmtStamp(dev.last_report_at) : "репортов не было"} />
                <Tile k="Версия агента" v={data.snapshots?.[0]?.agent_version || "—"} sub="из последнего принятого репорта" />
              </div>

              <div className="rounded-lg border bg-card mb-6">
                <div className="px-6 pt-5 pb-1">
                  <div className="fs-m font-semibold">Машина</div>
                </div>
                <div className="px-6 pb-5">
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
                  <Row name="Публичный адрес" desc="ip, с которого пришёл последний репорт агента">
                    <span className="fs-s font-mono">{dev.seen_public_ip || "—"}</span>
                  </Row>
                  <Row name="Без перезагрузки" desc="uptime из последнего репорта">
                    <span className="fs-s font-mono whitespace-nowrap">{hw.base ? uptime(hw.base.uptime_sec) : "—"}</span>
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
                </div>
              </div>

              <div className="rounded-lg border bg-card mb-6">
                <div className="px-6 pt-5 pb-1">
                  <div className="fs-m font-semibold">Учёт</div>
                  <div className="fs-xs text-muted-foreground mt-1">поля заполняет оператор, агент их не трогает; группы создаются в справочниках</div>
                </div>
                <div className="px-6 pb-5 pt-3">
                  <div className="grid gap-x-6 gap-y-4 sm:grid-cols-2">
                    <div className="min-w-0">
                      <div className="fs-xs text-muted-foreground mb-1">Группа</div>
                      {can ? (
                        <EnumSelect
                          value={String(dev.group_id ?? 0)}
                          onChange={(v) => saveGroup(Number(v))}
                          ariaLabel="группа машины"
                          className="w-full"
                          options={[{ value: "0", label: "без группы" }, ...(groups ?? []).map((g) => ({ value: String(g.id), label: g.name }))]}
                        />
                      ) : (
                        <div className="fs-s">{(groups ?? []).find((g) => g.id === dev.group_id)?.name ?? "без группы"}</div>
                      )}
                    </div>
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
                  </div>
                </div>
              </div>
            </>
          ) : null}

          {tab === "specs" ? (
            <>
              <div className="fs-xs text-muted-foreground mb-4">данные последнего принятого репорта агента</div>

              <SpecBlock title="Система">
                {hw.base ? (
                  <>
                    <Spec k="Имя машины" v={hw.base.hostname} />
                    <Spec k="Операционная система" v={hw.base.os_name} />
                    <Spec k="Сборка" v={<span className="font-mono">{hw.base.os_build}</span>} />
                    <Spec k="Разрядность" v={hw.base.arch} />
                    <Spec k="Без перезагрузки" v={uptime(hw.base.uptime_sec)} />
                    <Spec k="Вошёл в систему" v={hw.base.logged_user || "—"} />
                    <Spec k="Консольный пользователь" v={hw.base.console_user || "—"} />
                  </>
                ) : (
                  <MissingNote module="base" />
                )}
              </SpecBlock>

              <SpecBlock title="Процессор">
                {cpu ? (
                  <>
                    <Spec k="Модель" v={cpu.name} />
                    <Spec k="Частота" v={<span className="font-mono">{cpu.speed_mhz} МГц</span>} />
                    <Spec k="Ядер / потоков" v={<span className="font-mono tabular-nums">{cpu.cores} / {cpu.logical}</span>} />
                  </>
                ) : (
                  <MissingNote module="cpu" />
                )}
              </SpecBlock>

              <SpecBlock title="Память">
                {mem ? (
                  <>
                    <Spec k="Всего" v={size(mem.total_mb)} />
                    <Spec k="Занято" v={size(mem.used_mb) + " · " + pct(mem.used_mb, mem.total_mb) + "%"} />
                    {mem.slots && mem.slots.length > 0
                      ? mem.slots.map((s, i) => (
                          <Spec
                            key={s.serial + i}
                            k={"Планка " + (i + 1)}
                            v={size(s.size_mb) + " " + s.type + (s.speed ? " · " + s.speed + " МГц" : "") + (s.serial ? " · " + s.serial : "")}
                          />
                        ))
                      : <Spec k="Планки" v="модуль собрался, но планок не нашёл" />}
                  </>
                ) : (
                  <MissingNote module="memory" />
                )}
              </SpecBlock>

              <SpecBlock title="Видеокарты">
                {hw.gpu && hw.gpu.length > 0 ? (
                  hw.gpu.map((g, i) => (
                    <Spec key={g.name + i} k={g.name} v={"видеопамять " + size(g.vram_mb) + (g.driver_version ? " · драйвер " + g.driver_version : "")} />
                  ))
                ) : (
                  <MissingNote module="gpu" />
                )}
              </SpecBlock>

              <SpecBlock title="Плата и BIOS">
                {hw.board ? (
                  <>
                    <Spec k="Плата" v={(hw.board.manufacturer ? hw.board.manufacturer + " " : "") + hw.board.product} />
                    <Spec k="Серийный номер" v={<span className="font-mono break-all">{hw.board.serial || "—"}</span>} />
                    <Spec k="UUID" v={<span className="font-mono break-all">{hw.board.uuid || "—"}</span>} />
                  </>
                ) : (
                  <MissingNote module="board" />
                )}
                {hw.bios ? (
                  <>
                    <Spec k="BIOS" v={(hw.bios.manufacturer ? hw.bios.manufacturer + " " : "") + hw.bios.version} />
                    <Spec k="Дата релиза BIOS" v={<span className="font-mono">{hw.bios.release_date || "—"}</span>} />
                  </>
                ) : (
                  <MissingNote module="bios" />
                )}
              </SpecBlock>

              <SpecBlock title="Сеть">
                {hw.network && hw.network.length > 0 ? <CompactNetwork list={hw.network} /> : <MissingNote module="network" />}
              </SpecBlock>

              <SpecBlock title="Мониторы">
                {hw.monitors && hw.monitors.length > 0 ? <CompactMonitors list={hw.monitors} /> : <MissingNote module="monitors" />}
              </SpecBlock>

              <SpecBlock title="Пользователи Windows">
                {hw.users && hw.users.length > 0 ? <CompactUsers list={hw.users} /> : <MissingNote module="users" />}
              </SpecBlock>

              <SpecBlock title="Удалённый доступ (RustDesk)">
                {hw.rustdesk ? (
                  <>
                    <Spec k="ID" v={<span className="font-mono">{hw.rustdesk.id}</span>} />
                    <Spec k="Версия" v={<span className="font-mono">{hw.rustdesk.version}</span>} />
                    <Spec k="Путь конфигурации" v={<span className="font-mono break-all">{hw.rustdesk.config_path}</span>} />
                  </>
                ) : (
                  <MissingNote module="rustdesk" />
                )}
              </SpecBlock>
            </>
          ) : null}

          {tab === "disks" ? (
            <>
              <div className="fs-xs text-muted-foreground mb-4">данные последнего принятого репорта агента</div>
              {disks.length === 0 ? (
                <MissingNote module="disks" />
              ) : (
                <>
                  <SpecBlock title="Всего по накопителям">
                    <Spec k="Объём" v={size(diskTotal)} />
                    <Spec k="Занято" v={size(diskTotal - diskFree) + " · " + pct(diskTotal - diskFree, diskTotal) + "%"} />
                    <Spec k="Свободно" v={size(diskFree)} />
                    <div className="pt-2">
                      <Usage used={size(diskTotal - diskFree)} total={size(diskTotal)} pct={pct(diskTotal - diskFree, diskTotal)} />
                    </div>
                  </SpecBlock>
                  {disks.map((d, i) => {
                    const used = d.size_mb - d.free_mb;
                    const h = (hw.disk_health ?? []).find((x) => x.serial && x.serial === d.serial);
                    return (
                      <SpecBlock key={d.serial + i} title={d.name || "Накопитель " + (i + 1)}>
                        <div className="py-1.5">
                          <Usage used={size(used)} total={size(d.size_mb)} pct={pct(used, d.size_mb)} />
                        </div>
                        <Spec k="Тип" v={d.type || "—"} />
                        <Spec k="Занято" v={size(used) + " · " + pct(used, d.size_mb) + "%"} />
                        <Spec k="Свободно" v={size(d.free_mb)} />
                        <Spec k="Роль" v={d.system ? "системный" : "данные"} />
                        <Spec k="Серийный номер" v={<span className="font-mono break-all">{d.serial || "—"}</span>} />
                        {h ? (
                          <>
                            <Spec
                              k="Здоровье"
                              v={
                                <span className={h.health && h.health !== "Healthy" ? "text-amber-400" : ""}>
                                  {h.health || "—"}
                                </span>
                              }
                            />
                            <Spec k="Температура" v={h.temperature_c ? h.temperature_c + " °C" : "—"} />
                            <Spec k="Износ" v={h.wear_percent ? h.wear_percent + "%" : "—"} />
                            <Spec k="Резерв" v={h.available_spare ? h.available_spare + "%" : "—"} />
                            <Spec k="Наработка" v={h.power_on_hours ? h.power_on_hours.toLocaleString("ru-RU") + " ч" : "—"} />
                            <Spec k="Ошибки чтения/записи" v={h.media_errors ? String(h.media_errors) : "нет"} />
                          </>
                        ) : (
                          <Spec k="Здоровье" v={<span className="fs-xs text-muted-foreground/60">SMART не прислан (нужен новый агент)</span>} />
                        )}
                      </SpecBlock>
                    );
                  })}

                  {hw.security ? (
                    <>
                      <SpecBlock title="Шифрование BitLocker">
                        {(hw.security.bitlocker ?? []).length > 0 ? (
                          hw.security.bitlocker.map((b) => (
                            <Spec
                              key={b.name}
                              k={b.name + (b.os_drive ? " · системный" : "")}
                              v={
                                b.protection === "On"
                                  ? "включено · зашифровано " + b.encryption_percent + "%"
                                  : "выключено" + (b.encryption_percent ? " · зашифровано " + b.encryption_percent + "%" : "")
                              }
                            />
                          ))
                        ) : (
                          <div className="fs-xs text-muted-foreground">томов с BitLocker не найдено</div>
                        )}
                      </SpecBlock>
                      <SpecBlock title="Защитник Windows">
                        <Spec
                          k="Защита в реальном времени"
                          v={<span className={hw.security.defender?.realtime ? "" : "text-amber-400"}>{hw.security.defender?.realtime ? "включена" : "выключена"}</span>}
                        />
                        <Spec
                          k="Возраст сигнатур"
                          v={
                            hw.security.defender?.signature_age_days != null
                              ? hw.security.defender.signature_age_days + " " + pluralDays(hw.security.defender.signature_age_days)
                              : "—"
                          }
                        />
                      </SpecBlock>
                    </>
                  ) : null}
                </>
              )}
            </>
          ) : null}

          {tab === "ops" ? (
            <div className="rounded-lg border bg-card">
              <div className="px-6 pt-5 pb-3">
                <div className="fs-m font-semibold">Журнал устройства</div>
                <div className="fs-xs text-muted-foreground mt-1">
                  действия людей на сайте: учётные поля, группа, привязка, блокировки. События агента — во вкладке «Журнал машины»
                </div>
              </div>
              <div className="px-4 pb-4">
                <EventsTable events={opsEvents} />
              </div>
            </div>
          ) : null}

          {tab === "events" ? (
            <div className="rounded-lg border bg-card">
              <div className="px-6 pt-5 pb-3">
                <div className="fs-m font-semibold">Журнал машины</div>
                <div className="fs-xs text-muted-foreground mt-1">все события по машине, включая репорты агента; заметные — акцентом</div>
              </div>
              <div className="px-4 pb-4">
                <EventsTable events={events ?? []} />
              </div>
            </div>
          ) : null}

          {tab === "snapshots" ? (
            <div className="rounded-lg border bg-card">
              <div className="px-6 pt-5 pb-3">
                <div className="fs-m font-semibold">Снимки</div>
                <div className="fs-xs text-muted-foreground mt-1">каждый репорт хранится отдельным снимком; повтор одного и того же тела не заводится</div>
              </div>
              <div className="px-4 pb-4">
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
                  <div className="fs-xs text-muted-foreground px-2 pt-3">первый снимок: {fmtStamp(data.first_snapshot_at)}</div>
                ) : null}
              </div>
            </div>
          ) : null}
        </div>
      </div>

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