import { useEffect, useState } from "react";
import { api, ApiError } from "../api";
import { Empty, EnumSelect, ErrNote, PanelCard, SkeletonRows } from "../ui";
import { fieldWord, kindWord } from "../format";
import { FIELD_TYPES, type FieldDef, type Location, type Person } from "../types";
import { Button } from "../components/ui/button";
import { Checkbox } from "../components/ui/checkbox";
import { Input } from "../components/ui/input";
import { Label } from "../components/ui/label";
import { Textarea } from "../components/ui/textarea";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../components/ui/table";

type Session = { login: string; role: string };

// форма в карточке: подпись и поле в две колонки, отступ от краев карточки
const FORM = "grid max-w-[620px] grid-cols-[minmax(150px,max-content)_1fr] items-center gap-x-4 gap-y-3 pt-6";

export function Registry(props: { session: Session }) {
  const [defs, setDefs] = useState<FieldDef[] | null>(null);
  const [people, setPeople] = useState<Person[] | null>(null);
  const [locations, setLocations] = useState<Location[] | null>(null);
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

  const can = props.session.role === "operator";

  const load = () => {
    setState("loading");
    Promise.all([
      api<{ fields: FieldDef[] | null }>("GET", "/fields"),
      api<{ people: Person[] | null }>("GET", "/people"),
      api<{ locations: Location[] | null }>("GET", "/locations"),
    ])
      .then(([f, p, l]) => {
        setDefs(f.fields);
        setPeople(p.people);
        setLocations(l.locations);
        setErr(null);
      })
      .catch((e) => setErr(e as ApiError))
      .finally(() => setState("ok"));
  };

  useEffect(load, []);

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
        <>
          <PanelCard title="Поля машины" hint="набор полей не зашит: панель работает с тем, что создаёт оператор">
            {!defs || defs.length === 0 ? (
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
            ) : null}
          </PanelCard>

          <PanelCard title="Люди" hint="справочник для поля «владелец»">
            {!people || people.length === 0 ? (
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
            ) : null}
          </PanelCard>

          <PanelCard title="Помещения" hint="город → помещение; машины привязываются через поле «местоположение»">
            {!locations || locations.length === 0 ? (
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
            ) : null}
          </PanelCard>
        </>
      ) : null}
    </>
  );
}
