<script lang="ts">
  import { Gift, LoaderCircle } from "@lucide/svelte";
  import { API, app, act } from "./app.svelte";
  import Modal from "./Modal.svelte";
  const update = $derived(app.data?.update);
  let open = $state(false);
  let busy = $state(false);

  async function install() {
    busy = true;
    // When it works, the program closes and opens again, so only a failure comes back here.
    await act(() => API.InstallUpdate());
    busy = false;
  }
</script>

{#if update}
  <div class="note row">
    <Gift size={18} color="var(--accent)" />
    <span class="grow">Restiback {update.version} is available. You have {app.data?.version}.</span>
    <button onclick={() => (open = true)}>See what is new</button>
  </div>
  {#if open}
    <Modal title="Restiback {update.version}" onclose={() => { if (!busy) open = false; }}>
      {#snippet children()}
        <div class="sel notes">{update.notes?.trim() || "No description was given for this version."}</div>
        <button class="plain small" style="align-self: flex-start; padding-left: 0; color: var(--accent)" onclick={() => act(() => API.OpenReleasePage())}>Open on GitHub</button>
        <p class="soft small">Restiback closes for a moment and opens again. Your settings and backups stay as they are.</p>
      {/snippet}
      {#snippet actions()}
        <button class="plain" disabled={busy} onclick={async () => { if (await act(() => API.SkipUpdate(update.version))) open = false; }}>Skip this version</button>
        <span class="grow"></span>
        <button disabled={busy} onclick={() => (open = false)}>Later</button>
        <button class="main" disabled={busy} onclick={install}>{#if busy}<LoaderCircle size={16} class="spin" /> Updating{:else}Update now{/if}</button>
      {/snippet}
    </Modal>
  {/if}
{/if}

<style>.notes { white-space: pre-wrap; overflow-wrap: anywhere; }</style>
