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
  created_at: string;
  approved_at: string;
};

export type Hint = {
  device_id: number;
  cpu: string;
  memory_mb: number;
  free_mb: number;
  total_mb: number;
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
  hardware: Record<string, unknown> | null;
  snapshots: { collected_at: string; sha256: string; accepted_at: string; size: number }[] | null;
  first_snapshot_at: string;
  online: boolean;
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
];

export const FIELD_TYPES = ["text", "number", "select", "bool", "date", "person", "location"];
