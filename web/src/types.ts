// Формы ответов совпадают с internal/store: панель не выдумывает поля.

export type Device = {
  id: number;
  agent_uuid: string;
  source: string;
  state: string;
  code: string;
  hostname: string;
  block_reason: string;
  last_report_at: string;
  seen_public_ip: string;
  seen_geo: string;
  linked_device_id: number;
  group_id: number;
  created_at: string;
  approved_at: string;
};

// DeviceGroup — ручная группа машин; позиция задаёт порядок секций в списке.
export type DeviceGroup = {
  id: number;
  name: string;
  description: string;
  position: number;
};

export type Hint = {
  device_id: number;
  cpu: string;
  memory_mb: number;
  used_mb: number;
  free_mb: number;
  total_mb: number;
  agent_version: string;
  user: string;
  rustdesk_id: string;
  rustdesk_version: string;
  city: string;
  room: string;
  owner: string;
  location_id: number;
  owner_id: number;
};

export type FieldDef = {
  id: number;
  name: string;
  type: string;
  options: string;
  required: boolean;
  position: number;
  visible: boolean;
};

export type FieldValue = {
  device_id: number;
  field_def_id: number;
  value: string;
  updated_by: string;
  updated_at: string;
};

export type Person = { id: number; name: string; note: string; remote: boolean };

export type Location = { id: number; city: string; room: string; kind: string; devices: number };

export type PanelUser = { id: number; login: string; role: string };

export type Event = { id: number; type: string; device_id: number; actor: string; payload: string; at: string };

export type Summary = {
  by_city: { city: string; room: string; count: number; kind: string }[] | null;
  offline: { id: number; code: string; hostname: string; last_report_at: string }[] | null;
  machine_left_office: Event[] | null;
  no_data_share: number;
  total: number;
};

export type ConfigDoc = {
  fleet_id: string;
  config_version: number;
  interval_sec: number;
  offline_after_sec: number;
  modules: string[];
  endpoints: string[];
  panel: string;
  channel: string;
};

export type DevicesResp = {
  devices: Device[] | null;
  total: number;
  fields: FieldDef[] | null;
  hints: Record<string, Hint> | null;
};

export type DetailResp = {
  device: Device;
  fields: FieldValue[] | null;
  hardware: Hardware | null;
  snapshots: { collected_at: string; sha256: string; accepted_at: string; size: number; agent_version: string }[] | null;
  first_snapshot_at: string;
  online: boolean;
};

// Железо по модулям: формы совпадают с internal/model (agent присылает эти ключи).
export type HwBase = {
  hostname: string;
  os_name: string;
  os_build: string;
  arch: string;
  uptime_sec: number;
  logged_user: string;
  console_user: string;
};

export type HwCpu = { name: string; cores: number; logical: number; speed_mhz: number };

export type HwSlot = { size_mb: number; type: string; speed: number; serial: string };

export type HwMemory = { total_mb: number; used_mb: number; slots: HwSlot[] };

export type HwBoard = { manufacturer: string; product: string; serial: string; uuid: string };

export type HwBios = { manufacturer: string; version: string; release_date: string };

export type HwGpu = { name: string; vram_mb: number; driver_version: string };

export type HwDisk = {
  name: string;
  serial: string;
  size_mb: number;
  free_mb: number;
  type: string;
  system: boolean;
};

export type HwMonitor = {
  manufacturer: string;
  model: string;
  serial: string;
  native_w: number;
  native_h: number;
  edid_hash: string;
};

export type HwIface = {
  name: string;
  mac: string;
  ipv4: string;
  gateway: string;
  is_primary: boolean;
  speed_mbps: number;
  dhcp: boolean;
};

export type HwRustDesk = { id: string; version: string; config_path: string };

export type HwUser = { name: string; last_logon: string; is_admin: boolean };

export type HwDiskHealth = {
  name: string;
  serial: string;
  health: string;
  temperature_c: number;
  wear_percent: number;
  power_on_hours: number;
  media_errors: number;
  available_spare: number;
};

export type HwBitLocker = { name: string; protection: string; encryption_percent: number; os_drive: boolean };

export type HwDefender = { realtime: boolean; signature_age_days: number };

export type HwSecurity = { bitlocker: HwBitLocker[]; defender: HwDefender };

export type Hardware = {
  base?: HwBase;
  cpu?: HwCpu;
  memory?: HwMemory;
  board?: HwBoard;
  bios?: HwBios;
  gpu?: HwGpu[];
  disks?: HwDisk[];
  monitors?: HwMonitor[];
  network?: HwIface[];
  rustdesk?: HwRustDesk;
  users?: HwUser[];
  disk_health?: HwDiskHealth[];
  security?: HwSecurity;
};

export const MODULES = [
  "base",
  "cpu",
  "memory",
  "board",
  "bios",
  "gpu",
  "disks",
  "monitors",
  "network",
  "rustdesk",
  "users",
  "disk_health",
  "security",
];

export const FIELD_TYPES = ["text", "number", "select", "bool", "date", "person", "location"];
