import { Events } from "@wailsio/runtime";
import * as API from "../../bindings/github.com/nicholasyoannou/restiback/api";
import type { Overview, FolderView } from "../../bindings/github.com/nicholasyoannou/restiback/models";
import type { Folder, Run } from "../../bindings/github.com/nicholasyoannou/restiback/internal/store/models";

export { API };
export type { Overview, FolderView, Folder, Run };

export type Page = "overview" | "folders" | "restore" | "space" | "drives" | "activity" | "settings";

export const app = $state({
  data: null as Overview | null,
  page: (location.hash.slice(1) || "overview") as Page,
  restoreFolder: "", // folder to show when Restore opens
  message: "",
  messageBad: false,
});

export async function refresh() {
  try {
    app.data = await API.Overview();
  } catch (e) {
    say(words(e), true);
  }
}

let waiting = false;
Events.On("changed", () => {
  if (waiting) return;
  waiting = true;
  setTimeout(() => {
    waiting = false;
    refresh();
  }, 150);
});

/** The readable part of an error from Go. */
export function words(e: unknown): string {
  let text = e instanceof Error ? e.message : String(e);
  try {
    text = JSON.parse(text).message ?? text;
  } catch {}
  return text.charAt(0).toUpperCase() + text.slice(1);
}

let timer: ReturnType<typeof setTimeout>;
export function say(text: string, bad = false) {
  app.message = text;
  app.messageBad = bad;
  clearTimeout(timer);
  timer = setTimeout(() => (app.message = ""), bad ? 9000 : 4000);
}

/** Runs an action, shows its error if it fails, and says whether it worked. */
export async function act(action: () => Promise<unknown>, done = ""): Promise<boolean> {
  try {
    await action();
    if (done) say(done);
    return true;
  } catch (e) {
    say(words(e), true);
    return false;
  }
}

export function go(page: Page) {
  app.page = page;
}
