<script>
  import { t } from '../../stores/i18n.svelte.js';
  import { portalBoards } from '../../api/portalBoards.js';
  import AlertBox from '../../components/AlertBox.svelte';
  import { errorToast, surfaceError } from '../../stores/toasts.svelte.js';
  import Button from '../../components/Button.svelte';
  import Checkbox from '../../components/Checkbox.svelte';
  import DescriptionText from '../../components/DescriptionText.svelte';
  import Link from '../../components/Link.svelte';
  import TextField from '../../components/TextField.svelte';
  import CustomerPolicyFields from '../../customer/CustomerPolicyFields.svelte';
  import PortalBoardPicker from './PortalBoardPicker.svelte';

  let { channelId } = $props();
  let placements = $state([]);
  let draft = $state(null);
  let selected = $state(null);
  let pickerOpen = $state(false);
  let busy = $state(false);
  let refresh = $state(0);

  $effect(() => {
    const id = channelId;
    refresh;
    let active = true;
    portalBoards
      .list(id)
      .then((rows) => {
        if (active) placements = rows;
      })
      .catch((err) => {
        if (active) surfaceError(err, { context: 'loadPortalBoardPlacements' });
      });
    return () => {
      active = false;
    };
  });

  function openPicker() {
    pickerOpen = true;
  }

  function choose(candidate) {
    const autoLabel = !draft || !draft.label?.trim() || draft.label === selected?.name;
    selected = candidate;
    pickerOpen = false;
    if (draft) {
      draft = {
        ...draft,
        collection_id: candidate.collection_id,
        label: autoLabel ? candidate.name : draft.label,
      };
      return;
    }
    draft = {
      collection_id: candidate.collection_id,
      label: candidate.name,
      display_order: placements.length,
      enabled: true,
      revision: 0,
      policy: { mode: 'public', organisation_ids: [] },
    };
  }

  function edit(placement) {
    pickerOpen = false;
    selected = {
      name: placement.source_name,
      workspace_name: placement.workspace_name,
      owner_name: placement.owner_name,
    };
    draft = structuredClone($state.snapshot(placement));
  }

  function closePicker() {
    pickerOpen = false;
  }

  function cancelDraft() {
    draft = null;
    selected = null;
    pickerOpen = false;
  }

  async function save() {
    busy = true;
    try {
      await portalBoards.save(channelId, {
        id: draft.id,
        collection_id: Number(draft.collection_id),
        label: draft.label,
        display_order: Number(draft.display_order),
        enabled: draft.enabled,
        revision: draft.revision,
        policy: draft.policy,
      });
      draft = null;
      selected = null;
      refresh++;
    } catch (err) {
      errorToast(
        err.message ||
        (err.status === 409
          ? 'This placement changed. Reopen it before saving.'
          : 'Could not save the placement.')
      );
    } finally {
      busy = false;
    }
  }

  async function remove(placement) {
    busy = true;
    try {
      await portalBoards.remove(channelId, placement);
      refresh++;
    } catch (err) {
      surfaceError(err, { context: 'removePortalBoardPlacement' });
    } finally {
      busy = false;
    }
  }
</script>

<section class="space-y-3 border-t border-ds-border pt-4" data-testid="portal-board-placements">
  <h4 class="font-medium">{t('migratedCopy.portalBoardPlacements.contentNavigationBoards')}</h4>
  <DescriptionText>
    Link an existing publication without cloning its collection. Portal admission, the board
    audience, and this placement audience must all allow the visitor. Linking never changes
    standalone availability.
  </DescriptionText>
  {#each placements as placement (placement.id)}
    <div
      class="flex flex-wrap items-center justify-between gap-2 rounded border border-ds-border p-3"
      data-testid={`portal-board-placement-${placement.id}`}
    >
      <div>
        <p>{placement.label}</p>
        <p class="text-sm text-ds-text-subtle">
          {placement.source_name || `Board ${placement.collection_id}`} · {placement.workspace_name ||
            'Global'} · {placement.owner_name || 'Unknown owner'}
        </p>
        <DescriptionText>
          {placement.enabled ? 'Enabled' : 'Disabled'} · placement audience: {placement.policy.mode} ·
          landing key board:{placement.id}
        </DescriptionText>
        {#if placement.effective_policy}
          <DescriptionText>
            Effective audience: {placement.effective_policy.mode === 'public'
              ? 'Anyone admitted by this portal'
              : placement.effective_policy.organisation_ids.length
                ? `Organisations ${placement.effective_policy.organisation_ids.join(', ')}`
                : 'Nobody (empty audience intersection)'}
          </DescriptionText>
        {/if}
        {#if placement.unavailable_reason}
          <div data-testid={`portal-board-unavailable-${placement.id}`}>
            <AlertBox
              variant="warning"
              size="sm"
              message={`${placement.unavailable_reason} This link stays visible for diagnosis or removal.`}
            />
          </div>
        {/if}
        {#if placement.standalone_enabled && placement.baseline_policy?.mode === 'public'}
          <DescriptionText>
            The standalone location has an independently unrestricted audience when publication is
            enabled.
          </DescriptionText>
        {/if}
        <Link href={`/collections/${placement.collection_id}/board/configure`}
          >{placement.source_name || `Board ${placement.collection_id}`} settings</Link
        >
      </div>
      <div class="flex gap-2">
        <Button disabled={busy} dataTestid={`portal-board-edit-${placement.id}`} onclick={() => edit(placement)}
          >{t('common.configure')}</Button
        >
        <Button
          variant="danger-ghost"
          disabled={busy}
          dataTestid={`portal-board-remove-${placement.id}`}
          onclick={() => remove(placement)}>{t('migratedCopy.portalBoardPlacements.unlink')}</Button
        >
      </div>
    </div>
  {/each}
  {#if pickerOpen}
    <PortalBoardPicker {channelId} onselect={choose} oncancel={closePicker} />
  {:else if !draft}
    <!-- shortcut-guard-exempt: Opens a local unsaved placement draft within channel configuration, not a global create flow; accessible with normal button keyboard activation. -->
    <Button dataTestid="portal-board-add" onclick={openPicker}>{t('migratedCopy.portalBoardPicker.addBoard')}</Button>
  {:else}
    <div class="space-y-3 rounded border border-ds-border p-4" data-testid="portal-board-editor">
      {#if !draft.id}
        <div class="flex flex-wrap items-center justify-between gap-2" data-testid="portal-board-selection">
          <div>
            <p>{selected?.name || `Board ${draft.collection_id}`}</p>
            <p class="text-sm text-ds-text-subtle">
              {selected?.workspace_name || 'Global'} · {selected?.owner_name || 'Unknown owner'}
            </p>
          </div>
          <Button disabled={busy} dataTestid="portal-board-change" onclick={openPicker}>{t('migratedCopy.portalBoardPlacements.changeBoard')}</Button>
        </div>
      {/if}
      <TextField
        id="portal-board-label"
        dataTestid="portal-board-label"
        label="Navigation label"
        bind:value={draft.label}
      />
      <TextField
        id="portal-board-order"
        dataTestid="portal-board-order"
        label="Display order"
        type="number"
        bind:value={draft.display_order}
      />
      <Checkbox
        id="portal-board-enabled"
        dataTestid="portal-board-enabled"
        label="Enable placement"
        checked={draft.enabled}
        onchange={(enabled) => (draft.enabled = enabled)}
      />
      <CustomerPolicyFields bind:policy={draft.policy} disabled={busy} />
      <div class="flex justify-end gap-2">
        <Button disabled={busy} dataTestid="portal-board-cancel" onclick={cancelDraft}>{t('common.cancel')}</Button>
        <Button
          variant="primary"
          loading={busy}
          disabled={!draft.collection_id || !draft.label.trim()}
          dataTestid="portal-board-save"
          onclick={save}>{t('migratedCopy.portalBoardPlacements.savePlacement')}</Button
        >
      </div>
    </div>
  {/if}
</section>
