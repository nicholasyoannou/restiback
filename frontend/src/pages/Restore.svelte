<script lang="ts">
  import { Folder as FolderIcon, File, ChevronRight, Search, LoaderCircle } from "@lucide/svelte";
  import { API, app, act, go } from "../lib/app.svelte";
  import { bytes, count, when } from "../lib/format";
  import Modal from "../lib/Modal.svelte";
  import RunCard from "../lib/RunCard.svelte";
  import type { Version, Changes, Found } from "../../bindings/github.com/nicholasyoannou/restiback/internal/engine/models";
  import type { Node } from "../../bindings/github.com/nicholasyoannou/restiback/internal/restic/models";

  const folders = $derived(app.data?.folders ?? []);
  let folder = $state("");
  let versions = $state<Version[]>([]);
  let at = $state(""); // chosen snapshot
  let dir = $state("");
  let items = $state<Node[]>([]);
  let busy = $state("");
  let text = $state("");
  let everywhere = $state(true);
  let found = $state<Found[] | null>(null);
  let changes = $state<Changes | null>(null);
  let chosen = $state<{ snapshot: string; path: string; name: string; isFile: boolean } | null>(null);
  let place = $state<"original" | "other">("original");

  const version = $derived(versions.find((v) => v.snapshot === at));
  const crumbs = $derived.by(() => {
    if (!version) return [];
    const parts = dir.slice(version.root.length).split("/").filter(Boolean);
    return [{ name: folders.find((f) => f.id === folder)?.name ?? "", path: version.root }, ...parts.map((name, i) => ({ name, path: version.root + "/" + parts.slice(0, i + 1).join("/") }))];
  });

  let request = 0; // answers can arrive out of order when clicking quickly
  async function load(id: string) {
    const mine = ++request;
    folder = id;
    app.restoreFolder = id;
    versions = []; items = []; found = null; at = "";
    busy = "Looking up versions";
    await act(async () => {
      const v = (await API.Versions(id)) ?? [];
      if (mine !== request) return;
      versions = v;
      if (v.length) await open(v[0].snapshot, v[0].root);
    });
    if (mine === request) busy = "";
  }
  async function open(snapshot: string, path: string) {
    const mine = ++request;
    at = snapshot; dir = path; found = null;
    busy = "Opening";
    await act(async () => {
      const n = (await API.Browse(snapshot, path)) ?? [];
      if (mine === request) items = n;
    });
    if (mine === request) busy = "";
  }
  async function search(e: Event) {
    e.preventDefault();
    if (!text.trim()) { found = null; return; }
    const mine = ++request;
    busy = "Searching";
    await act(async () => {
      const f = (await API.Search(everywhere ? "" : at, text)) ?? [];
      if (mine === request) found = f;
    });
    if (mine === request) busy = "";
  }
  async function compare() {
    const i = versions.findIndex((v) => v.snapshot === at);
    if (i < 0 || i + 1 >= versions.length) return;
    busy = "Comparing";
    await act(async () => { changes = await API.Compare(versions[i + 1].snapshot, at); });
    busy = "";
  }
  async function restore() {
    const c = chosen!;
    const ok = await act(async () => {
      let into = "";
      if (place === "other") {
        into = await API.PickFolder("Choose where to put it");
        if (!into) throw new Error("No folder was chosen.");
      }
      await API.Restore(c.snapshot, c.path, c.isFile, into);
    }, "Restore started");
    if (ok) chosen = null;
  }
  const local = (p: string) => (/^\/[A-Za-z]\//.test(p) ? p[1] + ":" + p.slice(2).replaceAll("/", "\\") : p);
  $effect(() => {
    if (!folder && folders.length) load(folders.some((f) => f.id === app.restoreFolder) ? app.restoreFolder : folders[0].id);
  });
</script>

<div class="stack" style="gap: 18px">
  <div><h1>Restore</h1><p class="soft">Bring back a file or folder from any saved version. Nothing on this PC is overwritten.</p></div>
  {#each (app.data?.active ?? []).filter((r) => r.kind === "restore") as run (run.id)}<RunCard {run} />{/each}
  {#if !folders.length}
    <div class="card empty">Add a folder first. Its versions will show up here.</div>
  {:else}
    <div class="row" style="align-items: flex-end">
      <label class="field" style="width: 210px"><span>Folder</span><select value={folder} onchange={(e) => load(e.currentTarget.value)}>{#each folders as f}<option value={f.id}>{f.name}</option>{/each}</select></label>
      <label class="field grow"><span>Version</span><select value={at} disabled={!versions.length} onchange={(e) => { const v = versions.find((x) => x.snapshot === e.currentTarget.value)!; open(v.snapshot, v.root); }}>
          {#each versions as v}<option value={v.snapshot}>{when(v.time)}{v.files ? ` (${count(v.files, "file")}, ${bytes(v.bytes)})` : ""}</option>{:else}<option value="">No versions yet</option>{/each}</select></label>
      <button disabled={!!busy || versions.findIndex((v) => v.snapshot === at) >= versions.length - 1} onclick={compare}>What changed</button>
    </div>
    <form class="row" onsubmit={search}>
      <input bind:value={text} placeholder="Find a file or folder by name" aria-label="Find a file or folder by name" />
      <select bind:value={everywhere} style="width: 170px" aria-label="Where to search"><option value={true}>In every version</option><option value={false}>In this version</option></select>
      <button disabled={!!busy}><Search size={15} /> Search</button>
    </form>
    <div class="row crumbs">
      {#if found}<button class="plain" onclick={() => { found = null; text = ""; }}>Back to folders</button><span class="soft">{found.length === 300 ? "First 300 results" : count(found.length, "result")}, newest version of each</span>
      {:else}{#each crumbs as c, i}{#if i}<ChevronRight size={14} />{/if}<button class="plain" onclick={() => open(at, c.path)}>{c.name}</button>{/each}{/if}
      <span class="grow"></span>
      {#if busy}<span class="soft row"><LoaderCircle size={15} class="spin" />{busy}</span>
      {:else if version && !found}<button onclick={() => { place = "original"; chosen = { snapshot: at, path: dir, name: crumbs.at(-1)!.name, isFile: false }; }}>Restore this folder</button>{/if}
    </div>
    {#if found?.length || (!found && items.length)}
      <div class={["list", { dim: !!busy }]}>
        {#each found ?? items as n (n.path)}
          {@const snapshot = "snapshot" in n ? (n as Found).snapshot : at}
          <div class="row item">
            {#if n.type === "dir"}<FolderIcon size={17} color="var(--accent)" />{:else}<File size={17} color="var(--soft)" />{/if}
            {#if n.type === "dir" && !found}<button class="plain name grow cut" onclick={() => open(at, n.path)}>{n.name}</button>
            {:else}<div class="grow"><div class="cut">{n.name}</div>{#if found}<div class="soft small cut" title={local(n.path)}>{local(n.path)}, saved {when((n as Found).saved)}</div>{/if}</div>{/if}
            <span class="soft small">{n.type === "dir" ? "" : bytes(n.size)}</span>
            <span class="soft small date">{when(n.mtime)}</span>
            {#if n.type === "dir" || n.type === "file"}<button onclick={() => { place = "original"; chosen = { snapshot, path: n.path, name: n.name, isFile: n.type === "file" }; }}>Restore</button>{/if}
          </div>
        {/each}
      </div>
    {:else if !busy}<div class="card empty">{found ? "Nothing found with that name." : versions.length ? "This folder is empty." : "This folder has no versions yet."}</div>{/if}
  {/if}
</div>

{#if chosen}
  {@const c = chosen}
  <Modal title="Restore {c.name}" onclose={() => (chosen = null)}>
    {#snippet children()}
      <label class="check"><input type="radio" bind:group={place} value="original" /><span>Where it was<br /><span class="soft small sel">{local(c.path)}. If something is there already, the restored copy gets “(restored)” added to its name.</span></span></label>
      <label class="check"><input type="radio" bind:group={place} value="other" /><span>In another folder<br /><span class="soft small">You choose it next.</span></span></label>
    {/snippet}
    {#snippet actions()}<button onclick={() => (chosen = null)}>Cancel</button><button class="main" onclick={restore}>Restore</button>{/snippet}
  </Modal>
{/if}
{#if changes}
  {@const c = changes}
  <Modal title="What changed since the version before" onclose={() => (changes = null)}>
    {#snippet children()}
      <p>{c.added.toLocaleString()} added, {c.changed.toLocaleString()} changed, {c.removed.toLocaleString()} deleted</p>
      <div class="sel small">
        {#each c.items ?? [] as i}<div class="row"><span class="pill {i.kind === '+' ? 'good' : i.kind === '-' ? 'bad' : 'warn'}">{i.kind === "+" ? "Added" : i.kind === "-" ? "Deleted" : "Changed"}</span><span class="cut" title={local(i.path)}>{i.path.slice(version?.root.length ?? 0) || i.path}</span></div>{/each}
      </div>
      {#if c.items?.length === 500}<p class="soft small">Only the first 500 are listed.</p>{/if}
    {/snippet}
    {#snippet actions()}<button onclick={() => (changes = null)}>Close</button>{/snippet}
  </Modal>
{/if}

<style>
  .crumbs { gap: 2px; flex-wrap: wrap; min-height: 34px; }
  .item { padding-block: 6px; }
  .name { justify-content: flex-start; display: block; text-align: left; padding-left: 0; }
  .name:hover { background: none; text-decoration: underline; }
  .date { width: 170px; text-align: right; }
  .dim { opacity: 0.5; }
</style>
