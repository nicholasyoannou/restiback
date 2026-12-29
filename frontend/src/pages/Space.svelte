<script lang="ts">
  import { onMount } from "svelte";
  import { LoaderCircle } from "@lucide/svelte";
  import { API, app, act, say } from "../lib/app.svelte";
  import { bytes, count, when } from "../lib/format";
  import Modal from "../lib/Modal.svelte";
  import Runs from "../lib/Runs.svelte";
  import type { ScanState, Removal } from "../../bindings/github.com/nicholasyoannou/restiback/models";
  import type { OffloadedItem } from "../../bindings/github.com/nicholasyoannou/restiback/internal/engine/models";

  let tab = $state<"projects" | "junk" | "offloaded">("projects");
  let scan = $state<ScanState | null>(null);
  let offloaded = $state<OffloadedItem[] | null>(null);
  let ticked = $state<string[]>([]);
  let chosen = $state<{ path: string; name: string; bytes: number; junk: number } | null>(null);
  let everything = $state(false);
  let deleting = $state(false);
  let working = $state(false);
  let removal = $state<Removal | null>(null); // goes on in the background

  const jobs = $derived((app.data?.active ?? []).filter((r) => r.kind === "offload" || r.kind === "restore"));
  const projects = $derived((scan?.report?.projects ?? []).filter((p) => !gone.has(p.path)));
  const junk = $derived(scan?.report?.junk ?? []);
  // Offloaded since the last measurement, and not brought back after that. Runs are listed newest first.
  const gone = $derived.by(() => {
    const paths = new Set<string>();
    for (const r of [...(app.data?.recent ?? [])].reverse()) {
      if (r.status !== "ok" || !scan?.report || new Date(r.finished!) < new Date(scan.report.time)) continue;
      if (r.kind === "offload") paths.add(r.job.path);
      if (r.kind === "restore") paths.delete(r.result.target);
    }
    return paths;
  });
  const busy = $derived(new Set(jobs.filter((r) => r.kind === "offload").map((r) => r.job.path.toLowerCase())));
  const away = $derived((offloaded ?? []).filter((o) => !o.onPC).length);
  const selected = $derived(junk.filter((j) => ticked.includes(j.path)).reduce((n, j) => n + j.bytes, 0));

  async function poll() {
    scan = await API.ScanState();
    if (scan.running) setTimeout(poll, 700);
  }
  async function watchRemoval() {
    removal = await API.Removal();
    if (removal.total > 0) setTimeout(watchRemoval, 500);
  }
  const start = () => act(async () => { await API.Scan(); await poll(); });
  const list = () => act(async () => { offloaded = (await API.Offloaded()) ?? []; });
  onMount(async () => { await poll(); if (!scan?.report && !scan?.running) start(); list(); watchRemoval(); });

  // Look again when an offload or restore ends.
  let before = 0;
  $effect(() => { const now = jobs.length; if (now < before) list(); before = now; });

  async function pickOther() {
    await act(async () => {
      const path = await API.PickFolder("Choose a folder to offload");
      if (path) { everything = false; chosen = { path, name: path.split("\\").pop() || path, bytes: 0, junk: 0 }; }
    });
  }
  async function offload() {
    const c = chosen!;
    if (await act(() => API.Offload(c.path, everything), "Offload started")) chosen = null;
  }
  async function clean() {
    working = true;
    await act(async () => {
      const problems = (await API.DeleteRebuildable($state.snapshot(ticked))) ?? [];
      if (problems.length) say(problems.join(" "), true);
    });
    working = deleting = false;
    ticked = [];
    await poll();
    watchRemoval();
  }
  const old = (t: string) => Date.now() - new Date(t).getTime() > 90 * 86_400_000;
</script>

<div class="stack" style="gap: 18px">
  <div class="row"><div class="grow"><h1>Free up space</h1><p class="soft">Move projects off this PC, or clear out folders that can be rebuilt.</p></div>
    {#if scan?.running}<span class="soft row"><LoaderCircle size={16} class="spin" />Measuring {scan.done} of {scan.total}</span>
    {:else}<button onclick={start}>Measure again</button>{/if}</div>
  <Runs runs={jobs} />
  {#if removal && removal.total > 0}
    <div class="card">
      <div class="row small"><LoaderCircle size={15} class="spin" /><b class="grow">Deleting rebuildable folders</b><span class="soft">{bytes(Math.min(removal.done, removal.total))} of {bytes(removal.total)}</span></div>
      <div class="bar" style="margin-top: 10px"><i style="width: {Math.min(100, (removal.done / removal.total) * 100)}%"></i></div>
    </div>
  {/if}
  <div class="row" role="tablist">
    {#each [["projects", "Offload projects"], ["junk", "Rebuildable folders"], ["offloaded", `Offloaded${away ? ` (${away})` : ""}`]] as [id, name]}
      <button role="tab" aria-selected={tab === id} class={tab === id ? "main" : ""} onclick={() => (tab = id as typeof tab)}>{name}</button>
    {/each}
  </div>

  {#if tab === "projects"}
    <div class="note small">Offloading saves a permanent copy, checks that copy, and only then removes the folder here. It never expires, and you can bring it back any time.</div>
    <div class="list">
      {#each projects as p (p.path)}
        <div class="row">
          <div class="grow"><b class="cut">{p.name}</b><p class="soft small cut" title={p.path}>Last changed {when(p.modified)}, {count(p.files, "file")}</p></div>
          {#if old(p.modified)}<span class="pill">Not used lately</span>{/if}
          <span class="soft small">{bytes(p.bytes + p.junk)}</span>
          <button onclick={() => { everything = false; chosen = p; }}>Offload</button>
        </div>
      {:else}<div class="empty">{scan?.running ? "Measuring your projects. This can take a few minutes." : "No projects found in your backed-up folders."}</div>{/each}
    </div>
    <button style="align-self: flex-start" onclick={pickOther}>Offload another folder</button>
  {:else if tab === "junk"}
    <div class="row"><p class="soft grow small">These are not in your backups because their tools make them again. Leave projects you are working on alone.</p>
      <button class="main" disabled={!ticked.length} onclick={() => (deleting = true)}>Delete {ticked.length ? bytes(selected) : "selected"}</button></div>
    <div class="list">
      {#each junk as j (j.path)}
        <label class="row" style="cursor: pointer"><input type="checkbox" bind:group={ticked} value={j.path} />
          <div class="grow"><div class="cut sel" title={j.path}>{j.path}</div><p class="soft small">Comes back with {j.kind}</p></div><span class="soft small">{bytes(j.bytes)}</span></label>
      {:else}<div class="empty">{scan?.running ? "Measuring" : "Nothing to clear out."}</div>{/each}
    </div>
  {:else}
    <div class="list">
      {#each (offloaded ?? []).filter((o) => !busy.has(o.path.toLowerCase())) as o (o.snapshot)}
        <div class="row"><div class="grow"><b>{o.name}</b><p class="soft small cut" title={o.path}>{o.path}. Saved {when(o.time)}</p></div>
          <span class="soft small">{bytes(o.bytes)}</span>
          {#if o.onPC}<span class="pill good">On this PC</span>{:else}<button onclick={() => act(() => API.Restore(o.snapshot, o.snapPath, false, ""), "Bringing it back")}>Bring back</button>{/if}</div>
      {:else}<div class="empty">{offloaded ? "Projects you offload are listed here." : "Looking"}</div>{/each}
    </div>
  {/if}
</div>

{#if chosen}
  {@const c = chosen}
  <Modal title="Offload {c.name}?" onclose={() => (chosen = null)}>
    {#snippet children()}
      <p class="sel soft small">{c.path}</p>
      <p>Restiback will save a permanent copy, download it again to check it, and then remove this folder from your PC. If anything is wrong or a file is in use, nothing is removed.</p>
      <label class="check"><input type="checkbox" bind:checked={everything} /><span>Also save rebuildable folders{c.junk ? ` (${bytes(c.junk)})` : ""}<br /><span class="soft small">Such as node_modules. Without this they are deleted, and your tools make them again later.</span></span></label>
      <p class="soft small">Big folders take a while. You can close the window meanwhile.</p>
    {/snippet}
    {#snippet actions()}<button onclick={() => (chosen = null)}>Cancel</button><button class="main" onclick={offload}>Offload</button>{/snippet}
  </Modal>
{/if}
{#if deleting}
  <Modal title="Delete {count(ticked.length, 'folder')}?" onclose={() => (deleting = false)}>
    {#snippet children()}<p>This frees {bytes(selected)}. The folders are deleted for good and are not in your backups, but the tools that made them can make them again.</p>{/snippet}
    {#snippet actions()}<button disabled={working} onclick={() => (deleting = false)}>Cancel</button><button class="danger" disabled={working} onclick={clean}>{working ? "Deleting" : "Delete"}</button>{/snippet}
  </Modal>
{/if}
