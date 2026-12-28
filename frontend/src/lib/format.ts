import type { Run, Folder } from "./app.svelte";

export function bytes(n: number): string {
  if (n < 1000) return `${n} B`;
  let i = -1;
  do {
    n /= 1000;
    i++;
  } while (n >= 999.5 && i < 4);
  return `${n < 10 ? n.toFixed(1) : Math.round(n)} ${["kB", "MB", "GB", "TB", "PB"][i]}`;
}

export const count = (n: number, one: string, many = one + "s") => `${n.toLocaleString()} ${n === 1 ? one : many}`;

export function duration(seconds: number): string {
  if (seconds < 60) return `${Math.max(1, Math.round(seconds))} sec`;
  if (seconds < 3600) return `${Math.round(seconds / 60)} min`;
  const h = Math.floor(seconds / 3600);
  const m = Math.round((seconds % 3600) / 60);
  return m ? `${h} h ${m} min` : `${h} h`;
}

const clock = new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit" });
const date = new Intl.DateTimeFormat(undefined, { day: "numeric", month: "short", year: "numeric" });

export function when(t: string | null | undefined): string {
  if (!t) return "never";
  const d = new Date(t);
  const day = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const diff = Math.round((day(d) - day(new Date())) / 86_400_000);
  const at = clock.format(d);
  if (diff === 0) return `today ${at}`;
  if (diff === -1) return `yesterday ${at}`;
  if (diff === 1) return `tomorrow ${at}`;
  return `${date.format(d)}, ${at}`;
}

export const weekdays = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];

export function schedule(f: Folder): string {
  const s = f.schedule;
  switch (s.every) {
    case "hourly":
      return "Every hour";
    case "daily":
      return `Every day at ${s.at}`;
    case "weekly":
      return `Every ${weekdays[s.weekday]} at ${s.at}`;
  }
  return "Only when you start it";
}

export function status(r: Run): { text: string; tone: string } {
  switch (r.status) {
    case "ok":
      return { text: "Done", tone: "good" };
    case "partial":
      return { text: `${r.problemCount.toLocaleString()} skipped`, tone: "warn" };
    case "failed":
      return { text: "Failed", tone: "bad" };
    case "cancelled":
      return { text: "Stopped", tone: "" };
    case "waiting":
      return { text: "Waiting", tone: "now" };
  }
  return { text: "Running", tone: "now" };
}

export function what(r: Run): string {
  const verb: Record<string, string> = { backup: "Backup of", offload: "Offload of", restore: "Restore of" };
  return verb[r.kind] ? `${verb[r.kind]} ${r.name}` : r.name;
}

export function outcome(r: Run): string {
  const x = r.result;
  if (r.status === "failed") return r.error;
  if (r.status === "cancelled") return "Stopped before it finished";
  switch (r.kind) {
    case "backup":
      return `${count(x.filesNew + x.filesChanged, "new or changed file")}, ${bytes(x.bytesAdded)} uploaded`;
    case "offload":
      return `${bytes(x.bytesFreed)} freed on this PC`;
    case "restore":
      return `${bytes(x.bytesTotal)} restored to ${x.target}`;
    case "restoreTest":
      return `${count(x.filesTotal, "file")} restored and checked`;
  }
  return "Storage checked";
}
