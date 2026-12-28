<script lang="ts">
  import { onMount } from "svelte";
  import { House, Folder, History, HardDrive, Cloud, List, Settings as Cog } from "@lucide/svelte";
  import { app, refresh, go, type Page } from "./lib/app.svelte";
  import Setup from "./pages/Setup.svelte";
  import Overview from "./pages/Overview.svelte";
  import Folders from "./pages/Folders.svelte";
  import Restore from "./pages/Restore.svelte";
  import Space from "./pages/Space.svelte";
  import Drives from "./pages/Drives.svelte";
  import Activity from "./pages/Activity.svelte";
  import Settings from "./pages/Settings.svelte";

  const pages: { id: Page; name: string; icon: typeof House; view: any }[] = [
    { id: "overview", name: "Overview", icon: House, view: Overview },
    { id: "folders", name: "Folders", icon: Folder, view: Folders },
    { id: "restore", name: "Restore", icon: History, view: Restore },
    { id: "space", name: "Free up space", icon: HardDrive, view: Space },
    { id: "drives", name: "Cloud drive", icon: Cloud, view: Drives },
    { id: "activity", name: "Activity", icon: List, view: Activity },
    { id: "settings", name: "Settings", icon: Cog, view: Settings },
  ];
  let changing = $state(false); // connecting another storage from Settings
  let welcome = $state(false); // stays on until the whole guide is done, not just until storage is set
  $effect(() => { if (app.data && !app.data.storage) welcome = true; });
  const Current = $derived(pages.find((p) => p.id === app.page)!.view);
  onMount(refresh);
</script>

{#if app.data && (welcome || changing)}
  <Setup canCancel={changing} onfinish={() => (changing = welcome = false)} />
{:else if app.data}
  <div class="shell">
    <nav aria-label="Pages">
      <strong class="brand">Restiback</strong>
      {#each pages as p (p.id)}
        <button class={["plain", { on: app.page === p.id }]} aria-current={app.page === p.id ? "page" : undefined} onclick={() => go(p.id)}>
          <p.icon size={17} />{p.name}
        </button>
      {/each}
    </nav>
    <main>
      <Current changeStorage={() => (changing = true)} />
    </main>
  </div>
{/if}

<div class={["say", { bad: app.messageBad, shown: app.message }]} role="status" aria-live="polite">{app.message}</div>

<style>
  .shell { display: grid; grid-template-columns: 196px minmax(0, 1fr); height: 100vh; }
  nav { background: var(--side); border-right: 1px solid var(--line); padding: 16px 10px; display: flex; flex-direction: column; gap: 2px; }
  .brand { font-size: 16px; padding: 2px 12px 14px; }
  nav button { justify-content: flex-start; padding: 8px 12px; color: var(--soft); }
  nav button.on { background: var(--card); border-color: var(--line); color: var(--text); font-weight: 600; }
  main { overflow-y: auto; padding: 26px 30px 60px; }
  .say {
    position: fixed; right: 20px; bottom: 20px; max-width: 460px; padding: 11px 16px; border-radius: 10px; background: var(--text); color: var(--bg);
    opacity: 0; pointer-events: none; transition: opacity 0.2s; user-select: text;
  }
  .say.shown { opacity: 1; pointer-events: auto; }
  .say.bad { background: var(--bad-soft); color: var(--bad); border: 1px solid var(--bad); }
</style>
