<script>
  import Building2 from '@tabler/icons-svelte-runes/icons/building';
  import Globe from '@tabler/icons-svelte-runes/icons/world';
  import { t } from '../../stores/i18n.svelte.js';
  import { categoriesStore } from '../../stores/categories.js';
  import BasePicker from '../../pickers/BasePicker.svelte';
  import Label from '../../components/Label.svelte';
  import TextField from '../../components/TextField.svelte';
  import MilkdownEditor from '../../editors/LazyMilkdownEditor.svelte';

  let {
    formData,
    statusOptions,
    dateTestId = undefined,
    statusPickerId = 'milestone-status',
    showScopeSwitch = false,
    canToggleScope = false,
    onToggleScope = null,
    onsubmit = null,
  } = $props();
</script>

<div class="px-6 py-4">
  <form onsubmit={(event) => { event.preventDefault(); onsubmit?.(); }}>
    <div class="grid grid-cols-1 md:grid-cols-2 gap-6">
      <div>
        <TextField
          label={t('milestones.milestoneName')}
          id="milestone-name"
          required
          type="text"
          placeholder={t('milestones.milestoneNamePlaceholder')}
          bind:value={formData.name}
        />
      </div>

      <div>
        <TextField
          label={t('milestones.targetDate')}
          id="milestone-target-date"
          dataTestid={dateTestId}
          type="date"
          bind:value={formData.target_date}
        />
      </div>

      <div>
        <Label for="milestone-category" class="mb-2">{t('common.category')}</Label>
        <BasePicker
          bind:value={formData.category_id}
          items={$categoriesStore}
          placeholder={t('milestones.noCategory')}
          showUnassigned={true}
          unassignedLabel={t('milestones.noCategory')}
          getValue={(item) => item.id}
          getLabel={(item) => item.name}
        />
      </div>

      <div>
        <Label for={statusPickerId} class="mb-2">{t('common.status')}</Label>
        <BasePicker
          id={statusPickerId}
          bind:value={formData.status}
          items={statusOptions}
          placeholder={t('milestones.selectStatus')}
          getValue={(item) => item.value}
          getLabel={(item) => item.label}
        />
      </div>

      {#if showScopeSwitch}
        <div class="md:col-span-2">
          <div class="rounded border border-ds-border bg-ds-surface-raised p-4">
            <div class="flex items-center justify-between">
              <div class="flex items-center gap-3">
                {#if formData.is_global}
                  <Globe class="w-5 h-5 text-ds-interactive" />
                  <div>
                    <p class="text-sm text-ds-text">{t('milestones.globalMilestone')}</p>
                    <p class="text-xs text-ds-text-subtle">{t('milestones.globalMilestoneDescription')}</p>
                  </div>
                {:else}
                  <Building2 class="w-5 h-5 text-ds-interactive" />
                  <div>
                    <p class="text-sm text-ds-text">{t('milestones.localMilestone')}</p>
                    <p class="text-xs text-ds-text-subtle">{t('milestones.localMilestoneDescription')}</p>
                  </div>
                {/if}
              </div>
              {#if canToggleScope}
                <button
                  type="button"
                  class="rounded border border-ds-border px-3 py-1.5 text-sm text-ds-interactive transition-colors"
                  onclick={onToggleScope}
                >
                  {t('milestones.switchTo', { scope: formData.is_global ? t('milestones.local') : t('milestones.global') })}
                </button>
              {/if}
            </div>
          </div>
        </div>
      {/if}

      <div class="md:col-span-2">
        <Label class="mb-2">{t('common.description')}</Label>
        <MilkdownEditor
          bind:content={formData.description}
          placeholder={t('milestones.descriptionPlaceholder')}
          showToolbar={true}
          compact={true}
          allowImageUpload={false}
          testId="milestone-description-editor"
        />
      </div>
    </div>
  </form>
</div>
