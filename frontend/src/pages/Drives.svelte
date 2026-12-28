<script lang="ts">
  import { Cloud, LoaderCircle } from "@lucide/svelte";
  import { API, app, act } from "../lib/app.svelte";
  import { count } from "../lib/format";
  import Modal from "../lib/Modal.svelte";
  import type { DriveView } from "../../bindings/github.com/nicholasyoannou/restiback/models";
  const drives = $derived(app.data?.drives ?? []);
  const possible = $derived(!!app.data?.storage?.ssh);
  let adding = $state(false);
  let name = $state("");
  let letter = $state("");
  let letters = $state<string[]>([]);
  let busy = $state("");
  let removing = $state<DriveView | null>(null);

  async function run(id: string, action: () => Promise<unknown>, done = "") {
    busy = id;
    const ok = await act(action, done);
    busy = "";
    return ok;
  }
  const openForm = () => act(async () => {
    letters = (await API.FreeDriveLetters()) ?? [];
    letter = letters.includes("R:") ? "R:" : (letters[0] ?? "");
    name = "";
    adding = true;
  });
</script>

<div class="stack" style="gap: 18px">
  <div class="row"><div class="grow"><h1>Cloud drive</h1><p class="soft">Files that live in your storage and open like a normal drive. They take up almost no space here.</p></div>
    {#if possible && app.data?.driveHelper}<button class="main" onclick={openForm}>New cloud drive</button>{/if}</div>
  <div class="note warn small"><b>A cloud drive is not a backup.</b> Its files exist only in your storage. It suits videos and big files you rarely open, not code you are working on.</div>
  {#if !possible}
    <div class="card empty">Cloud drives need a Storage Box or your own SFTP server as storage.</div>
  {:else if !app.data?.driveHelper}
    <div class="card stack"><h2>One thing to install first</h2><p class="soft">Windows needs a small free helper called WinFsp to show cloud drives. Windows will ask for your permission.</p>
      <button class="main" style="align-self: flex-start" disabled={!!busy} onclick={() => run("helper", () => API.InstallDriveHelper(), "Installed")}>{#if busy}<LoaderCircle size={16} class="spin" /> Installing{:else}Install{/if}</button></div>
  {:else}
    {#each drives as d (d.id)}
      <div class="card row">
        <Cloud size={24} color={d.status.connected ? "var(--accent)" : "var(--soft)"} />
        <div class="grow"><h2>{d.name} ({d.letter})</h2>
          <p class="small" style="color: {d.status.error ? 'var(--bad)' : 'var(--soft)'}">{d.status.error || (!d.status.connected ? "Not connected" : d.status.uploading ? `${count(d.status.uploading, "file")} still uploading` : "Connected, everything uploaded")}</p></div>
        {#if d.status.connected}<button onclick={() => act(() => API.Open(d.letter + "\\"))}>Open</button>{/if}
        <button disabled={busy === d.id} onclick={() => run(d.id, () => API.SetDrive(d.id, !d.status.connected))}>{busy === d.id ? "One moment" : d.status.connected ? "Disconnect" : "Connect"}</button>
        <button class="plain danger" onclick={() => (removing = d)}>Remove</button>
      </div>
    {:else}<div class="card empty">No cloud drives yet.</div>{/each}
  {/if}
</div>

{#if adding}
  <Modal title="New cloud drive" onclose={() => (adding = false)}>
    {#snippet children()}
      <label class="field"><span>Name</span><input bind:value={name} placeholder="Videos" maxlength="31" /></label>
      <label class="field"><span>Drive letter</span><select bind:value={letter}>{#each letters as l}<option>{l}</option>{/each}</select></label>
      <p class="soft small">It connects by itself when you start your PC.</p>
    {/snippet}
    {#snippet actions()}<button onclick={() => (adding = false)}>Cancel</button><button class="main" disabled={!name.trim() || busy === "new"} onclick={async () => { if (await run("new", () => API.AddDrive(name, letter), "Connected")) adding = false; }}>{busy === "new" ? "Connecting" : "Create"}</button>{/snippet}
  </Modal>
{/if}
{#if removing}
  {@const d = removing}
  <Modal title="Remove {d.name}?" onclose={() => (removing = null)}>
    {#snippet children()}<p>The drive disappears from this PC. Its files stay in your storage, in the folder <span class="sel">{d.remotePath}</span>.</p>{/snippet}
    {#snippet actions()}<button onclick={() => (removing = null)}>Cancel</button><button class="danger" onclick={async () => { if (await act(() => API.RemoveDrive(d.id))) removing = null; }}>Remove</button>{/snippet}
  </Modal>
{/if}
