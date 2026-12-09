// Человеческие подписи и форматирование. Агент присылает ключи (base.logged_user,
// disks[].size_mb), панель переводит их в строки, которые читает оператор:
// русская подпись, единицы, «—» вместо пустоты.

const nf = new Intl.NumberFormat("ru-RU", { maximumFractionDigits: 1 });

// size: мегабайты агента в гигабайты. Меньше гигабайта — мегабайты.
export function size(mb: number): string {
  if (!mb) return "—";
  if (mb >= 1024) {
    const gb = mb / 1024;
    return nf.format(Math.round(gb * 10) / 10) + " ГБ";
  }
  return nf.format(mb) + " МБ";
}

// pct: доля занятого места, целые проценты.
export function pct(used: number, total: number): number {
  if (!total) return 0;
  return Math.round((used / total) * 100);
}

// uptime: секунды без перезагрузки в сутки и часы.
export function uptime(sec: number): string {
  if (!sec || sec < 0) return "—";
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (d > 0) return d + " сут " + h + " ч";
  if (h > 0) return h + " ч " + m + " мин";
  return m + " мин";
}

export function yesno(v: boolean): string {
  return v ? "да" : "нет";
}

// Подписи ключей модулей. Ключевые имена модулей совпадают с model.Modules.
export const LABELS: Record<string, string> = {
  hostname: "Имя машины",
  os_name: "Операционная система",
  os_build: "Сборка",
  arch: "Разрядность",
  uptime_sec: "Без перезагрузки",
  logged_user: "Вошёл в систему",
  console_user: "Консольный пользователь",

  name: "Название",
  cores: "Ядер",
  logical: "Потоков",
  speed_mhz: "Частота",

  total_mb: "Всего",
  used_mb: "Занято",
  slots: "Планки",
  size_mb: "Объём",
  type: "Тип",
  speed: "Частота",
  serial: "Серийный номер",

  manufacturer: "Производитель",
  product: "Модель",
  uuid: "UUID",
  version: "Версия",
  release_date: "Дата релиза",

  vram_mb: "Видеопамять",
  driver_version: "Драйвер",

  free_mb: "Свободно",
  system: "Системный",

  model: "Модель",
  native_w: "Ширина",
  native_h: "Высота",
  edid_hash: "EDID",

  mac: "MAC-адрес",
  ipv4: "IPv4",
  gateway: "Шлюз",
  is_primary: "Основной",
  speed_mbps: "Скорость",
  dhcp: "DHCP",

  id: "ID",
  config_path: "Путь конфигурации",

  last_logon: "Последний вход",
  is_admin: "Администратор",
};

export function label(key: string): string {
  return LABELS[key] ?? key;
}

// EVENT_WORDS: типы событий журнала по-человечески.
export const EVENT_WORDS: Record<string, string> = {
  enroll: "регистрация агента",
  approve: "одобрение",
  block: "блокировка",
  unblock: "разблокировка",
  credential_revoked: "отзыв credential",
  credential_reissued: "выпуск credential",
  link: "связь с записью",
  unlink: "разрыв связи",
  field_updated: "поле изменено",
  machine_left_office: "машина уехала из офиса",
  hardware_changed: "железо изменилось",
  user_login: "вход оператора",
  user_logout: "выход оператора",
  user_added: "аккаунт создан",
  user_deleted: "аккаунт удалён",
  config_published: "конфигурация опубликована",
  group_added: "группа создана",
  group_removed: "группа удалена",
  device_group_set: "группа машины изменена",
};

export function eventWord(t: string): string {
  return EVENT_WORDS[t] ?? t;
}

// MODULE_WORDS: заголовки групп железа. Список модулей зашит в agent и сервер
// (model.Modules), панель показывает их по-русски.
export const MODULE_WORDS: Record<string, string> = {
  base: "Система",
  cpu: "Процессор",
  memory: "Память",
  board: "Плата",
  bios: "BIOS",
  gpu: "Видеокарты",
  disks: "Накопители",
  monitors: "Мониторы",
  network: "Сеть",
  rustdesk: "Удалённый доступ",
  users: "Пользователи Windows",
  disk_health: "Здоровье дисков",
  security: "Защита",
};

export function moduleWord(m: string): string {
  return MODULE_WORDS[m] ?? m;
}

// payloadEventWord: payload — JSON с ключами field/old/new/city/baseline/ip.
// Голые JSON-строки в журнале читаются плохо, поэтому пары подписываются.
const PAYLOAD_LABELS: Record<string, string> = {
  field: "поле",
  old: "было",
  new: "стало",
  city: "город",
  baseline: "где видели раньше",
  ip: "ip",
  reason: "причина",
  code: "код",
  changes: "изменения",
  group: "группа",
};

// changeText: одно изменение между снимками (model.Change: module/path/from/to).
// join() по массиву объектов давал «[object Object]» — изменения подписываются.
export function changeText(c: Record<string, unknown>): string {
  const mod = moduleWord(String(c.module ?? ""));
  const path = String(c.path ?? "");
  const from = String(c.from ?? "");
  const to = String(c.to ?? "");
  if (from === "" && to !== "") return mod + ": добавлен " + path + " «" + to + "»";
  if (to === "" && from !== "") return mod + ": удалён " + path + " «" + from + "»";
  return mod + ": " + path + " «" + from + "» → «" + to + "»";
}

export function payloadText(payload: string): string {
  if (!payload) return "—";
  let obj: Record<string, unknown> | null = null;
  try {
    obj = JSON.parse(payload) as Record<string, unknown>;
  } catch {
    return payload;
  }
  if (!obj || typeof obj !== "object") return payload;
  const parts: string[] = [];
  for (const [k, v] of Object.entries(obj)) {
    const l = PAYLOAD_LABELS[k] ?? k;
    if (k === "changes" && Array.isArray(v)) {
      const shown = v.slice(0, 3).map((c) => changeText(c as Record<string, unknown>));
      if (v.length > 3) shown.push("ещё " + (v.length - 3));
      parts.push(l + ": " + shown.join(" · "));
    } else if (Array.isArray(v)) parts.push(l + ": " + v.join(", "));
    else if (v === "" || v === null) parts.push(l + ": —");
    else parts.push(l + " «" + String(v) + "»");
  }
  return parts.join(" · ");
}

// kind: тип помещения; значения справочника — office/remote/storage/other
export const KIND_WORDS: Record<string, string> = {
  office: "офис",
  remote: "удалённо",
  storage: "склад",
  other: "другое",
};

export function kindWord(k: string): string {
  return KIND_WORDS[k] ?? k;
}

// FIELD_WORDS: типы полей по-русски. Значения в API остаются кодом (spec §15).
export const FIELD_WORDS: Record<string, string> = {
  text: "текст",
  number: "число",
  select: "список",
  bool: "да / нет",
  date: "дата",
  person: "человек",
  location: "помещение",
};

export function fieldWord(t: string): string {
  return FIELD_WORDS[t] ?? t;
}

// pluralDays: «день / дня / дней» — для возраста сигнатур и наработки.
export function pluralDays(n: number): string {
  const a = Math.abs(n) % 100;
  const b = a % 10;
  if (a > 10 && a < 20) return "дней";
  if (b > 1 && b < 5) return "дня";
  if (b === 1) return "день";
  return "дней";
}
