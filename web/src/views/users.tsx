import { useEffect, useState } from "react";
import { api, ApiError } from "../api";
import { Empty, EnumSelect, ErrNote, PanelCard, SkeletonRows } from "../ui";
import type { PanelUser } from "../types";
import { AlertTriangle } from "lucide-react";
import { Button } from "../components/ui/button";
import { Input } from "../components/ui/input";
import { Label } from "../components/ui/label";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../components/ui/table";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "../components/ui/dialog";
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from "../components/ui/alert-dialog";

type Session = { login: string; role: string };

const ROLE_WORDS: Record<string, string> = { operator: "оператор", viewer: "наблюдатель" };

export function Users(props: { session: Session }) {
  const [users, setUsers] = useState<PanelUser[] | null>(null);
  const [state, setState] = useState<"loading" | "ok">("loading");
  const [err, setErr] = useState<ApiError | null>(null);
  const [login, setLogin] = useState("");
  const [password, setPassword] = useState("");
  const [role, setRole] = useState("viewer");
  const [pwUser, setPwUser] = useState<PanelUser | null>(null);
  const [pw, setPw] = useState("");
  const [del, setDel] = useState<PanelUser | null>(null);

  const can = props.session.role === "operator";

  const load = () => {
    setState("loading");
    api<{ users: PanelUser[] | null }>("GET", "/users")
      .then((d) => {
        setUsers(d.users);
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
      <ErrNote err={err} />
      {state === "loading" ? <SkeletonRows rows={5} /> : null}

      {state === "ok" ? (
        <PanelCard title="Доступ к панели" hint="оператор правит и одобряет; наблюдатель только читает">
          {!users || users.length === 0 ? (
            <Empty text="аккаунтов нет" />
          ) : (
            <Table>
              <TableHeader>
                <TableRow className="border-b border-border">
                  <TableHead className="h-10 fs-xs">Имя</TableHead>
                  <TableHead className="h-10 fs-xs">Роль</TableHead>
                  <TableHead className="h-10 fs-xs"></TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {users.map((u) => (
                  <TableRow key={u.id}>
                    <TableCell className="fs-s font-medium">{u.login}</TableCell>
                    <TableCell className="fs-s">{ROLE_WORDS[u.role] ?? u.role}</TableCell>
                    <TableCell className="fs-s">
                      {can ? (
                        <div className="flex flex-wrap items-center justify-end gap-2">
                          <Button size="sm" variant="outline" onClick={() => run("PUT", "/users/" + u.id, { role: u.role === "operator" ? "viewer" : "operator", password: "" })}>
                            {u.role === "operator" ? "сделать наблюдателем" : "сделать оператором"}
                          </Button>
                          <Button size="sm" variant="outline" onClick={() => { setPwUser(u); setPw(""); }}>
                            сменить пароль
                          </Button>
                          <Button size="sm" variant="destructive" onClick={() => setDel(u)}>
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
              className="grid max-w-[620px] grid-cols-[minmax(140px,max-content)_1fr] items-center gap-x-4 gap-y-3 pt-6"
              onSubmit={(e) => {
                e.preventDefault();
                run("POST", "/users", { login, password, role });
                setLogin("");
                setPassword("");
              }}
            >
              <Label htmlFor="ulogin" className="fs-xs">
                имя
              </Label>
              <Input id="ulogin" value={login} onChange={(e) => setLogin(e.target.value)} required />
              <Label htmlFor="upw" className="fs-xs">
                пароль
              </Label>
              <Input id="upw" type="password" value={password} onChange={(e) => setPassword(e.target.value)} required placeholder="не короче 10 знаков" />
              <Label htmlFor="urole" className="fs-xs">
                роль
              </Label>
              <EnumSelect
                value={role}
                onChange={setRole}
                ariaLabel="роль аккаунта"
                className="w-[220px]"
                options={[
                  { value: "viewer", label: "наблюдатель" },
                  { value: "operator", label: "оператор" },
                ]}
              />
              <div className="col-span-2 flex gap-2 pt-1">
                <Button type="submit">создать аккаунт</Button>
              </div>
            </form>
          ) : null}
        </PanelCard>
      ) : null}

      {/* смена пароля — диалог, не prompt: поле с подсказкой и понятной отменой */}
      <Dialog open={pwUser !== null} onOpenChange={(open) => !open && setPwUser(null)}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle className="fs-m">Сменить пароль: {pwUser?.login}</DialogTitle>
            <DialogDescription className="fs-xs">новый пароль не короче 10 знаков</DialogDescription>
          </DialogHeader>
          <form
            className="space-y-4"
            onSubmit={(e) => {
              e.preventDefault();
              if (!pwUser) return;
              run("PUT", "/users/" + pwUser.id, { role: pwUser.role, password: pw });
              setPwUser(null);
              setPw("");
            }}
          >
            <Input id="newpw" type="password" value={pw} onChange={(e) => setPw(e.target.value)} autoFocus />
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setPwUser(null)}>
                отмена
              </Button>
              <Button type="submit" disabled={pw.length < 10}>
                сменить
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* удаление аккаунта: подтверждение отдельным диалогом (AlertDialog) */}
      <AlertDialog open={del !== null} onOpenChange={(open) => !open && setDel(null)}>
        <AlertDialogContent className="max-w-md">
          <AlertDialogHeader>
            <AlertDialogTitle className="fs-m">
              <span className="flex items-center gap-2">
                <AlertTriangle className="size-4 text-warn" aria-hidden="true" />
                Удалить аккаунт {del?.login}?
              </span>
            </AlertDialogTitle>
            <AlertDialogDescription className="fs-xs">
              аккаунт исчезает сразу, сессия этого человека перестает действовать. Отменить нельзя.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>отмена</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() => {
                if (del) run("DELETE", "/users/" + del.id, {});
                setDel(null);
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

