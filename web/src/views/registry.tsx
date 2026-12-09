import { useEffect, useState } from "react";
import { api, ApiError } from "../api";
import { Empty, EnumSelect, ErrNote, PanelCard, SkeletonRows } from "../ui";
import { fieldWord, kindWord } from "../format";
import { FIELD_TYPES, type DeviceGroup, type FieldDef, type Location, type Person } from "../types";
import { Button } from "../components/ui/button";
import { Checkbox } from "../components/ui/checkbox";
import { Input } from "../components/ui/input";
import { Label } from "../components/ui/label";
import { Textarea } from "../components/ui/textarea";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../components/ui/table";
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from "../components/ui/alert-dialog";
import { cn } from "../lib/utils";

type Session = { login: string; role: string };

// Вкладки справочников: своё подменю слева, как в карточке машины;
// активная вкладка запоминается (krot.registrytab).
const TABS: [string, string][] = [
  ["fields", "Поля машины"],
  ["people", "Люди"],
  ["locations", "Помещения"],
  ["groups", "Группы"],
];
const TAB_KEY = "krot.registrytab";

function loadTab(): string {
  try {
    const t = localStorage.getItem(TAB_KEY);
    return TABS.some(([id]) => id === t) ? (t as string) : "fields";
  } catch {
    return "fields";
  }
}

// форма в карточке: подпись и поле в две колонки, отступ от краев карточки
const FORM = "grid max-w-[620px] grid-cols-[minmax(150px,max-content)_1fr] items-center gap-x-4 gap-y-3 pb-5";

export function Registry(props: { session: Session }) {
  const [defs, setDefs] = useState<FieldDef[] | null>(null);
  const [people, setPeople] = useState<Person[] | null>(null);
  const [locations, setLocations] = useState<Location[] | null>(null);
  const [groups, setGroups] = useState<DeviceGroup[] | null>(null);
  const [state, setState] = useState<"loading" | "ok">("loading");
  const [err, setErr] = useState<ApiError | null>(null);

  const [name, setName] = useState("");
  const [ftype, setFtype] = useState("text");
  const [options, setOptions] = useState("");
  const [required, setRequired] = useState(false);
  const [personName, setPersonName] = useState("");
  const [personNote, setPersonNote] = useState("");
  const [city, setCity] = useState("");
  const [room, setRoom] = useState("");
  const [kind, setKind] = useState("office");
  const [gname, setGname] = useState("");
  const [gdesc, setGdesc] = useState("");
  const [editId, setEditId] = useState(0);
  const [editName, setEditName] = useState("");
  const [editDesc, setEditDesc] = useState("");
  const [del, setDel] = useState<DeviceGroup | null>(null);
  const [tab, setTab] = useState<string>(loadTab);

  function pickTab(t: string) {
    setTab(t);
    try {
      localStorage.setItem(TAB_KEY, t);
    } catch {
      /* приватный режим: вкладка не запомнится */
    }
  }

  const can = props.session.role === "operator";

  const load = () => {
    setState("loading");
    Promise.all([
      api<{ fields: FieldDef[] | null }>("GET", "/fields"),
      api<{ people: Person[] | null }>("GET", "/people"),
      api<{ locations: Location[] | null }>("GET", "/locations"),
      api<{ groups: DeviceGroup[] | null }>("GET", "/groups"),
    ])
      .then(([f, p, l, g]) => {
        setDefs(f.fields);
        setPeople(p.people);
        setLocations(l.locations);
        setGroups(g.groups);
        setErr(null);
      })
      .catch((e) => setErr(e as ApiError))
      .finally(() => setState("ok"));
  };

  useEffect(load, []);

  // перестановка: два PUT с обменом позиций (отдельного endpoint-а «move» нет)
  async function moveGroup(a: DeviceGroup, b: DeviceGroup) {
    try {
      await api("PUT", "/groups/" + a.id, { name: a.name, description: a.description, position: b.position });
      await api("PUT", "/groups/" + b.id, { name: b.name, description: b.description, position: a.position });
      setErr(null);
      load();
    } catch (e) {
      setErr(e as ApiError);
    }
  }

  async function run(method: string, path: string, body: Record<string, unknown>) {
    try {
      await api(method, path, body);
      setErr(null);
      load();
    } catch (e) {
      setErr(e as ApiError);
    }
  }

  return (
    <>
      {state === "loading" ? <SkeletonRows rows={10} /> : null}
      <ErrNote err={err} />

      {state === "ok" ? (
        <div className="flex flex-col gap-6 md:flex-row">
          <nav aria-label="разделы справочников" className="flex shrink-0 flex-row flex-wrap gap-1 md:w-56 md:flex-col">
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
          {tab === "fields" ? (
          <PanelCard title="Поля машины" hint="набор полей не зашит: панель работает с тем, что создаёт оператор">

            {can ? (
              <form
                className={FORM}
                onSubmit={(e) => {
                  e.preventDefault();
                  run("POST", "/fields", {
                    name,
                    type: ftype,
                    options,
                    required,
                    position: defs?.length ?? 0,
                    visible: true,
                  });
                  setName("");
                  setOptions("");
                }}
              >
                <Label htmlFor="fname" className="fs-xs">
                  имя поля
                </Label>
                <Input id="fname" value={name} onChange={(e) => setName(e.target.value)} required />
                <Label htmlFor="ftype" className="fs-xs">
                  тип
                </Label>
                <EnumSelect
                  value={ftype}
                  onChange={setFtype}
                  ariaLabel="тип поля"
                  className="w-[220px]"
                  options={FIELD_TYPES.map((t) => ({ value: t, label: fieldWord(t) }))}
                />
                <Label htmlFor="fopts" className="fs-xs">
                  значения списка
                </Label>
                <Textarea
                  id="fopts"
                  rows={3}
                  value={options}
                  onChange={(e) => setOptions(e.target.value)}
                  placeholder="одно значение на строку"
                />
                <div className="fs-xs" id="freq-label">
                  обязательное
                </div>
                <div className="flex items-center gap-2.5">
                  <Checkbox
                    id="freq"
                    checked={required}
                    onCheckedChange={(v) => setRequired(v === true)}
                    aria-labelledby="freq-label"
                  />
                  <span className="fs-xs text-muted-foreground">поле должно быть заполнено</span>
                </div>
                <div className="col-span-2 flex gap-2 pt-1">
                  <Button type="submit">добавить поле</Button>
                </div>
              </form>
            ) : null}            {!defs || defs.length === 0 ? (
              <Empty text="полей нет" hint="поле создаётся здесь и сразу появляется в карточке машины" />
            ) : (
              <Table>
                <TableHeader>
                  <TableRow className="border-b border-border">
                    <TableHead className="h-10 fs-xs">Поле</TableHead>
                    <TableHead className="h-10 fs-xs">Тип</TableHead>
                    <TableHead className="h-10 fs-xs">Значения</TableHead>
                    <TableHead className="h-10 fs-xs">Обязательное</TableHead>
                    <TableHead className="h-10 fs-xs">Видимое</TableHead>
                    <TableHead className="h-10 fs-xs"></TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {defs.map((d) => (
                    <TableRow key={d.id}>
                      <TableCell className="fs-s font-medium">{d.name}</TableCell>
                      <TableCell className="fs-s text-muted-foreground">{fieldWord(d.type)}</TableCell>
                      <TableCell className="fs-s font-mono text-muted-foreground">
                        {d.options.split("\n").filter((x) => x).join(" · ") || "—"}
                      </TableCell>
                      <TableCell className="fs-s">{d.required ? "да" : "нет"}</TableCell>
                      <TableCell className="fs-s">{d.visible ? "да" : "нет"}</TableCell>
                      <TableCell className="fs-s">
                        {can ? (
                          <div className="flex justify-end">
                            <Button size="sm" variant="destructive" onClick={() => run("DELETE", "/fields/" + d.id, {})}>
                              удалить
                            </Button>
                          </div>
                        ) : null}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </PanelCard>
          ) : null}

          {tab === "people" ? (
          <PanelCard title="Люди" hint="справочник для поля «владелец»">

            {can ? (
              <form
                className={FORM}
                onSubmit={(e) => {
                  e.preventDefault();
                  run("POST", "/people", { name: personName, note: personNote, remote: false });
                  setPersonName("");
                  setPersonNote("");
                }}
              >
                <Label htmlFor="pname" className="fs-xs">
                  имя
                </Label>
                <Input id="pname" value={personName} onChange={(e) => setPersonName(e.target.value)} required />
                <Label htmlFor="pnote" className="fs-xs">
                  заметка
                </Label>
                <Input id="pnote" value={personNote} onChange={(e) => setPersonNote(e.target.value)} />
                <div className="col-span-2 flex gap-2 pt-1">
                  <Button type="submit">добавить человека</Button>
                </div>
              </form>
            ) : null}            {!people || people.length === 0 ? (
              <Empty text="людей нет" hint="добавьте человека и выберите его в поле «владелец» карточки машины" />
            ) : (
              <Table>
                <TableHeader>
                  <TableRow className="border-b border-border">
                    <TableHead className="h-10 fs-xs">Имя</TableHead>
                    <TableHead className="h-10 fs-xs">Заметка</TableHead>
                    <TableHead className="h-10 fs-xs">Работает удалённо</TableHead>
                    <TableHead className="h-10 fs-xs"></TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {people.map((p) => (
                    <TableRow key={p.id}>
                      <TableCell className="fs-s font-medium">{p.name}</TableCell>
                      <TableCell className={"fs-s " + (p.note ? "text-muted-foreground" : "text-muted-foreground/60")}>
                        {p.note || "—"}
                      </TableCell>
                      <TableCell className="fs-s">{p.remote ? "да" : "нет"}</TableCell>
                      <TableCell className="fs-s">
                        {can ? (
                          <div className="flex justify-end">
                            <Button size="sm" variant="destructive" onClick={() => run("DELETE", "/people/" + p.id, {})}>
                              удалить
                            </Button>
                          </div>
                        ) : null}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </PanelCard>
          ) : null}

          {tab === "locations" ? (
          <PanelCard title="Помещения" hint="город → помещение; машины привязываются через поле «местоположение»">

            {can ? (
              <form
                className={FORM}
                onSubmit={(e) => {
                  e.preventDefault();
                  run("POST", "/locations", { city, room, kind });
                  setCity("");
                  setRoom("");
                }}
              >
                <Label htmlFor="lcity" className="fs-xs">
                  город
                </Label>
                <Input id="lcity" value={city} onChange={(e) => setCity(e.target.value)} required />
                <Label htmlFor="lroom" className="fs-xs">
                  помещение
                </Label>
                <Input id="lroom" value={room} onChange={(e) => setRoom(e.target.value)} />
                <Label htmlFor="lkind" className="fs-xs">
                  тип
                </Label>
                <EnumSelect
                  value={kind}
                  onChange={setKind}
                  ariaLabel="тип помещения"
                  className="w-[220px]"
                  options={["office", "remote", "storage", "other"].map((k) => ({ value: k, label: kindWord(k) }))}
                />
                <div className="col-span-2 flex gap-2 pt-1">
                  <Button type="submit">добавить помещение</Button>
                </div>
              </form>
            ) : null}            {!locations || locations.length === 0 ? (
              <Empty text="помещений нет" hint="город, помещение и тип: офис, удалённо, склад, другое" />
            ) : (
              <Table>
                <TableHeader>
                  <TableRow className="border-b border-border">
                    <TableHead className="h-10 fs-xs">Город</TableHead>
                    <TableHead className="h-10 fs-xs">Помещение</TableHead>
                    <TableHead className="h-10 fs-xs">Тип</TableHead>
                    <TableHead className="h-10 fs-xs text-right tabular-nums">Машин</TableHead>
                    <TableHead className="h-10 fs-xs"></TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {locations.map((l) => (
                    <TableRow key={l.id}>
                      <TableCell className="fs-s font-medium">{l.city}</TableCell>
                      <TableCell className={"fs-s " + (l.room ? "" : "text-muted-foreground/60")}>{l.room || "—"}</TableCell>
                      <TableCell className="fs-s text-muted-foreground">{kindWord(l.kind)}</TableCell>
                      <TableCell className="fs-s text-right tabular-nums">{l.devices}</TableCell>
                      <TableCell className="fs-s">
                        {can ? (
                          <div className="flex justify-end">
                            <Button size="sm" variant="destructive" onClick={() => run("DELETE", "/locations/" + l.id, {})}>
                              удалить
                            </Button>
                          </div>
                        ) : null}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </PanelCard>
          ) : null}

          {tab === "groups" ? (
          <PanelCard title="Группы" hint="ручные группы машин: секции в списке, порядок задаётся стрелками">

            {can ? (
              <form
                className={FORM}
                onSubmit={(e) => {
                  e.preventDefault();
                  run("POST", "/groups", { name: gname, description: gdesc });
                  setGname("");
                  setGdesc("");
                }}
              >
                <Label htmlFor="gname" className="fs-xs">
                  имя группы
                </Label>
                <Input id="gname" value={gname} onChange={(e) => setGname(e.target.value)} required />
                <Label htmlFor="gdesc" className="fs-xs">
                  описание
                </Label>
                <Input id="gdesc" value={gdesc} onChange={(e) => setGdesc(e.target.value)} placeholder="показывается под заголовком секции" />
                <div className="col-span-2 flex gap-2 pt-1">
                  <Button type="submit">добавить группу</Button>
                </div>
              </form>
            ) : null}            {!groups || groups.length === 0 ? (
              <Empty text="групп нет" hint="например: «Офис МСК», «удалёнка», «Дом». Без групп все машины лежат в секции «Без группы»" />
            ) : (
              <Table>
                <TableHeader>
                  <TableRow className="border-b border-border">
                    <TableHead className="h-10 fs-xs">Имя</TableHead>
                    <TableHead className="h-10 fs-xs">Описание</TableHead>
                    <TableHead className="h-10 fs-xs"></TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {groups.map((g, i) =>
                    editId === g.id ? (
                      <TableRow key={g.id}>
                        <TableCell>
                          <Input
                            value={editName}
                            onChange={(e) => setEditName(e.target.value)}
                            aria-label="имя группы"
                            className="fs-s"
                            autoFocus
                          />
                        </TableCell>
                        <TableCell>
                          <Input
                            value={editDesc}
                            onChange={(e) => setEditDesc(e.target.value)}
                            aria-label="описание группы"
                            className="fs-s"
                          />
                        </TableCell>
                        <TableCell className="fs-s">
                          <div className="flex justify-end gap-2">
                            <Button
                              size="sm"
                              onClick={() => {
                                run("PUT", "/groups/" + g.id, {
                                  name: editName,
                                  description: editDesc,
                                  position: g.position,
                                });
                                setEditId(0);
                              }}
                            >
                              сохранить
                            </Button>
                            <Button size="sm" variant="ghost" onClick={() => setEditId(0)}>
                              отмена
                            </Button>
                          </div>
                        </TableCell>
                      </TableRow>
                    ) : (
                      <TableRow key={g.id}>
                        <TableCell className="fs-s font-medium">{g.name}</TableCell>
                        <TableCell className={"fs-s " + (g.description ? "text-muted-foreground" : "text-muted-foreground/60")}>
                          {g.description || "—"}
                        </TableCell>
                        <TableCell className="fs-s">
                          {can ? (
                            <div className="flex justify-end gap-2">
                              <Button
                                size="sm"
                                variant="ghost"
                                disabled={i === 0}
                                aria-label={"поднять: " + g.name}
                                onClick={() => moveGroup(g, groups[i - 1])}
                              >
                                ↑
                              </Button>
                              <Button
                                size="sm"
                                variant="ghost"
                                disabled={i === groups.length - 1}
                                aria-label={"опустить: " + g.name}
                                onClick={() => moveGroup(g, groups[i + 1])}
                              >
                                ↓
                              </Button>
                              <Button
                                size="sm"
                                variant="ghost"
                                onClick={() => {
                                  setEditId(g.id);
                                  setEditName(g.name);
                                  setEditDesc(g.description);
                                }}
                              >
                                изменить
                              </Button>
                              <Button size="sm" variant="destructive" onClick={() => setDel(g)}>
                                удалить
                              </Button>
                            </div>
                          ) : null}
                        </TableCell>
                      </TableRow>
                    )
                  )}
                </TableBody>
              </Table>
            )}
          </PanelCard>
          ) : null}
          </div>
        </div>
      ) : null}

      {/* удаление группы: машины не удаляются, остаются без группы */}
      <AlertDialog open={del !== null} onOpenChange={(open) => !open && setDel(null)}>
        <AlertDialogContent className="max-w-md">
          <AlertDialogHeader>
            <AlertDialogTitle className="fs-m">Удалить группу «{del?.name}»?</AlertDialogTitle>
            <AlertDialogDescription className="fs-xs">
              Машины группы останутся без группы и переедут в секцию «Без группы». Сами машины не удаляются.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>отмена</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                if (del) run("DELETE", "/groups/" + del.id, {});
              }}
            >
              удалить
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
