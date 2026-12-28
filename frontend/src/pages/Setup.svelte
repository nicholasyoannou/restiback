<script lang="ts">
  import { Server, Usb, Cloud, Terminal, LoaderCircle } from "@lucide/svelte";
  import { API, act, refresh, say } from "../lib/app.svelte";
  import FolderEditor from "./FolderEditor.svelte";
  let { canCancel = false, onfinish }: { canCancel?: boolean; onfinish: () => void } = $props();

  const kinds = [
    { id: "box", name: "Hetzner Storage Box", about: "Online storage you rent by the month", icon: Server },
    { id: "local", name: "USB drive or folder", about: "Another disk, or a shared folder at home", icon: Usb },
    { id: "s3", name: "S3 storage", about: "Backblaze B2, Cloudflare R2, Amazon S3 and similar", icon: Cloud },
    { id: "sftp", name: "Your own server", about: "Any server you can reach with SFTP", icon: Terminal },
  ];
  let step = $state<"where" | "details" | "password" | "folder">("where");
  let kind = $state("");
  let q = $state({ kind: "", path: "", host: "", port: 22, user: "", password: "", folder: "", endpoint: "", bucket: "", keyID: "", secret: "", address: "" });
  let busy = $state(false);
  let exists = $state(false);
  let first = $state("");
  let second = $state("");
  let saved = $state(false);
  let more = $state(false);

  function choose(id: string) {
    kind = id;
    q.kind = id === "box" ? "sftp" : id;
    q.port = id === "box" ? 23 : 22;
    step = "details";
  }
  // The server name of a Storage Box follows from its user name.
  const boxHost = $derived(q.user.trim() ? `${q.user.trim()}.your-storagebox.de` : "");

  async function check(e: Event) {
    e.preventDefault();
    busy = true;
    await act(async () => {
      const r = await API.CheckStorage({ ...q, host: kind === "box" ? boxHost : q.host });
      exists = r.exists;
      q.password = "";
      step = "password";
    });
    busy = false;
  }

  async function finish(e: Event) {
    e.preventDefault();
    if (!exists && first !== second) return say("The two passwords are different.", true);
    busy = true;
    const ok = await act(() => API.UseStorage(first));
    busy = false;
    if (!ok) return;
    first = second = "";
    if (canCancel) {
      await refresh();
      onfinish();
    } else step = "folder";
  }
</script>

<div class="page">
  <div class="inner stack">
    {#if step === "where"}
      <h1>{canCancel ? "Choose another storage" : "Welcome to Restiback"}</h1>
      <p class="soft">Where should your backups go? They are encrypted before they leave this PC.</p>
      <div class="kinds">
        {#each kinds as k (k.id)}
          <button onclick={() => choose(k.id)}><k.icon size={22} /><span><b>{k.name}</b><small>{k.about}</small></span></button>
        {/each}
      </div>
      <button class="plain" style="align-self: flex-start" onclick={() => choose("custom")}>Advanced: use a restic address</button>
      {#if canCancel}<button style="align-self: flex-start" onclick={onfinish}>Cancel</button>{/if}
    {:else if step === "details"}
      <h1>{kinds.find((k) => k.id === kind)?.name ?? "Restic address"}</h1>
      <form class="stack" onsubmit={check}>
        {#if kind === "local"}
          <label class="field"><span>Folder for the backups</span>
            <div class="row"><input bind:value={q.path} required placeholder="E:\Backups" />
              <button type="button" onclick={() => act(async () => { q.path = (await API.PickFolder("Choose where to keep the backups")) || q.path; })}>Choose</button></div>
            <small>Use a different disk from the one your files are on, or a disk failure takes both.</small></label>
        {:else if kind === "box" || kind === "sftp"}
          {#if kind === "box"}
            <label class="field"><span>User name</span><input bind:value={q.user} required placeholder="u123456" autocomplete="off" />
              <small>{boxHost ? `Server: ${boxHost}` : "You find it in the Hetzner Console, under Storage Boxes."}</small></label>
          {:else}
            <div class="row" style="align-items: flex-start"><label class="field grow"><span>Server</span><input bind:value={q.host} required placeholder="server.example.com" /></label>
              <label class="field" style="width: 100px"><span>Port</span><input type="number" min="1" max="65535" bind:value={q.port} required /></label></div>
            <label class="field"><span>User name</span><input bind:value={q.user} required autocomplete="off" /></label>
          {/if}
          <label class="field"><span>Password for this storage</span><input type="password" bind:value={q.password} required autocomplete="off" />
            <small>Used once to set up a key, and never saved.</small></label>
          {#if kind === "box"}<div class="note small">In the Hetzner Console, switch on <b>SSH support</b> and <b>External reachability</b> for your Storage Box first.</div>{/if}
        {:else if kind === "s3"}
          <label class="field"><span>Server address</span><input bind:value={q.endpoint} required placeholder="https://s3.eu-central-1.amazonaws.com" /></label>
          <label class="field"><span>Bucket</span><input bind:value={q.bucket} required /></label>
          <label class="field"><span>Access key ID</span><input bind:value={q.keyID} required autocomplete="off" /></label>
          <label class="field"><span>Secret key</span><input type="password" bind:value={q.secret} required autocomplete="off" /></label>
        {:else}
          <label class="field"><span>Restic address</span><input bind:value={q.address} required placeholder="sftp:myserver:/backups" />
            <small>Anything restic accepts and that needs no extra login.</small></label>
        {/if}
        {#if kind !== "local" && kind !== "custom"}
          {#if more}<label class="field"><span>Folder in the storage</span><input bind:value={q.folder} placeholder="restiback" /><small>Enter the folder of an existing restic backup to use that one.</small></label>
          {:else}<button type="button" class="plain" style="align-self: flex-start" onclick={() => (more = true)}>I already have a restic backup there</button>{/if}
        {/if}
        <div class="row"><button type="button" onclick={() => (step = "where")} disabled={busy}>Back</button>
          <button class="main" disabled={busy}>{#if busy}<LoaderCircle size={16} class="spin" /> Connecting{:else}Continue{/if}</button></div>
      </form>
    {:else if step === "password"}
      <form class="stack" onsubmit={finish}>
        {#if exists}
          <h1>Found an existing backup</h1>
          <p class="soft">Enter its backup password to use it. Nothing in it is changed.</p>
          <label class="field"><span>Backup password</span><input type="password" bind:value={first} required autocomplete="off" /></label>
        {:else}
          <h1>Choose a backup password</h1>
          <p class="soft">It locks your backups so that only you can open them.</p>
          <label class="field"><span>Backup password</span><input type="password" bind:value={first} required minlength="8" autocomplete="new-password" /></label>
          <label class="field"><span>Type it again</span><input type="password" bind:value={second} required autocomplete="new-password" /></label>
          <div class="note warn stack" style="gap: 8px"><span><b>There is no way to reset this password.</b> If you lose it, the backups cannot be opened by anyone.</span>
            <label class="check"><input type="checkbox" bind:checked={saved} required /><span>I saved it somewhere other than this PC</span></label></div>
        {/if}
        <div class="row"><button type="button" onclick={() => (step = "details")} disabled={busy}>Back</button>
          <button class="main" disabled={busy}>{#if busy}<LoaderCircle size={16} class="spin" /> One moment{:else}Continue{/if}</button></div>
      </form>
    {/if}
  </div>
</div>
{#if step === "folder"}
  <FolderEditor onclose={async () => { await refresh(); onfinish(); }} intro="Almost done. Which folder should be backed up?" />
{/if}

<style>
  .page { min-height: 100vh; display: grid; place-items: center; padding: 30px; }
  .inner { width: min(560px, 100%); }
  .kinds { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
  .kinds button { padding: 16px; gap: 14px; background: var(--card); border-radius: 12px; text-align: left; white-space: normal; align-items: flex-start; }
  .kinds span { display: flex; flex-direction: column; }
  small { color: var(--soft); }
</style>
