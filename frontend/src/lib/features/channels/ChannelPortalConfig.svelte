<script>
  import FormField from '../../components/FormField.svelte';
  import { t } from '../../stores/i18n.svelte.js';
  import Textarea from '../../components/Textarea.svelte';
  import Label from '../../components/Label.svelte';
  import Select from '../../components/Select.svelte';
  import WorkspacePicker from '../../pickers/WorkspacePicker.svelte';
  import DescriptionText from '../../components/DescriptionText.svelte';
  import Toggle from '../../components/Toggle.svelte';
  import SelectField from '../../components/SelectField.svelte';
  import PortalBoardPlacements from './PortalBoardPlacements.svelte';
  import Lozenge from '../../components/Lozenge.svelte';
	import TextField from '../../components/TextField.svelte';

  let {
    formData = $bindable({
      slug: '',
      workspace_ids: [],
      enabled: false,
      title: '',
      description: '',
      registration_mode: 'open',
      allowed_domains: '',
      status_display: 'status'
    }),
    connectedMailboxes = [],
    channelId = null,
  } = $props();

  const SLUG_PATTERN = /^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$/;
  const DOMAIN_PATTERN = /^(?!-)[a-z0-9-]+(?<!-)(?:\.(?!-)[a-z0-9-]+(?<!-))*\.[a-z]{2,}$/;

  function parseDomains(input) {
    if (!input) return [];
    return String(input)
      .split(/[\s,;]+/)
      .map((d) => d.trim().toLowerCase())
      .filter(Boolean);
  }

  export function validate() {
    if (!formData.slug?.trim()) {
      return { valid: false, message: t('channel.portalSlugRequired') };
    }
    if (!SLUG_PATTERN.test(formData.slug.trim())) {
      return { valid: false, message: t('channel.portalSlugInvalid') };
    }
    if (!formData.workspace_ids?.length) {
      return { valid: false, message: t('channel.selectAtLeastOneWorkspace') };
    }
    const domains = parseDomains(formData.allowed_domains);
    if (domains.some((d) => !DOMAIN_PATTERN.test(d))) {
      return { valid: false, message: t('channel.portalAllowedDomainsInvalid') };
    }
    return { valid: true };
  }

  export function getConfig() {
    return {
      portal_slug: formData.slug.trim(),
      portal_workspace_ids: formData.workspace_ids,
      portal_title: formData.title || formData.slug,
      portal_description: formData.description || '',
      portal_registration_mode: formData.registration_mode === 'manual' ? 'manual' : 'open',
      portal_allowed_domains: parseDomains(formData.allowed_domains),
      portal_status_display: formData.status_display === 'category' ? 'category' : 'status',
      portal_presentation: formData.presentation || 'classic',
      portal_navigation: formData.navigation || [],
      portal_default_module: formData.default_module || '',
    };
  }
</script>

<div class="pt-6 border-t" style="border-color: var(--ds-border);">
  <h4 class="text-sm font-medium mb-4" style="color: var(--ds-text);">{t('channel.portalConfiguration')}</h4>

  <div class="space-y-4">
    <SelectField id="portal-presentation" label="Presentation" value={formData.presentation || 'classic'} options={[{ value: 'classic', label: 'Existing portal layout' }, { value: 'compact', label: 'Compact — content first' }]} onchange={value => formData.presentation = value} />
    <DescriptionText>Compact omits the hero, background artwork, and footer columns. Branding, features, access rules, URLs, and existing layout settings are retained when switching back.</DescriptionText>
    <TextField id="portal-navigation-order" dataTestid="portal-navigation-order" label="Navigation order" value={(formData.navigation || []).join(', ')} oninput={event => formData.navigation = event.currentTarget.value.split(',').map(value => value.trim()).filter(Boolean)} helper="Comma-separated module keys or board:<placement ID>. Unlisted modules follow in their existing order." />
    <TextField id="portal-default-module" dataTestid="portal-default-module" label="Default landing module" value={formData.default_module || ''} oninput={event => formData.default_module = event.currentTarget.value.trim()} helper="Use requests, forms, knowledge-base, board:<placement ID>, form:<request type ID>, or article:<page ID>. Leave empty for the first accessible module." />
    {#if channelId}<PortalBoardPlacements {channelId} />{/if}
    <div>
      {#snippet portalSlugLabel()}
        {t('channel.portalSlug')} <span class="text-xs" style="color: var(--ds-text-subtle);">({t('channel.portalSlugHelp')})</span>
      {/snippet}
      <TextField
        labelSnippet={portalSlugLabel}
        labelColor="default"
        labelClass="mb-2"
        required
        placeholder="support-portal"
        pattern="[a-z0-9\-]+"
        title={t('validation.slugInvalid')}
        bind:value={formData.slug}
      />
      <DescriptionText>
        {t('channel.portalUrl')}: /portal/{formData.slug || 'your-slug'}
      </DescriptionText>
    </div>

    <div>
      <WorkspacePicker
        bind:value={formData.workspace_ids}
        label="{t('channel.targetWorkspaces')} *"
        placeholder={t('channel.searchWorkspaces')}
      />
    </div>

    <div>
      <TextField
        label={t('channel.portalTitle')}
        labelColor="default"
        placeholder="Support Portal"
        dataTestid="channel-portal-title"
        bind:value={formData.title}
      />
    </div>

    <div class="pt-4 mt-4 border-t" style="border-color: var(--ds-border);">
      <h5 class="text-sm font-medium mb-3" style="color: var(--ds-text);">
        {t('channel.portalConnectedMailboxes', 'Connected Intake Mailboxes')}
      </h5>
      <div data-testid="portal-connected-mailboxes">
        {#if connectedMailboxes.length === 0}
          <DescriptionText>
            {t('channel.portalConnectedMailboxesEmpty', 'No intake mailboxes are connected to this portal.')}
          </DescriptionText>
        {:else}
          <ul class="space-y-2" data-testid="portal-connected-mailbox-list">
            {#each connectedMailboxes as mailbox (mailbox.id)}
              <li
                data-testid="portal-connected-mailbox-{mailbox.id}"
                class="p-3 rounded text-sm flex items-center justify-between gap-3"
                style="background: var(--ds-surface-raised); color: var(--ds-text);"
              >
                <span class="truncate">{mailbox.name}</span>
                <Lozenge color={mailbox.status === 'enabled' ? 'green' : 'gray'} dataTestid="portal-connected-mailbox-status-{mailbox.id}">
                  {mailbox.status === 'enabled'
                    ? t('channel.portalMailboxEnabled', 'Enabled')
                    : t('channel.portalMailboxDisabled', 'Disabled')}
                </Lozenge>
              </li>
            {/each}
          </ul>
        {/if}
      </div>
      <DescriptionText>
        {t('channel.portalConnectedMailboxesHelp', "Email channels linked to this portal. Customers who email those addresses see their tickets here. Configure the link on each email channel.")}
      </DescriptionText>
    </div>

    <div class="pt-4 mt-4 border-t" style="border-color: var(--ds-border);">
      <h5 class="text-sm font-medium mb-3" style="color: var(--ds-text);">
        {t('channel.portalRegistration', 'Customer Access')}
      </h5>

      <div class="space-y-4">
        <div>
          <FormField class="contents">
          <Label color="default" class="mb-2">
            {t('channel.portalRegistrationMode', 'Registration Mode')}
          </Label>
          <Select
            bind:value={formData.registration_mode}
            options={[
              { value: 'open', label: t('channel.portalRegistrationOpen', 'Open — anyone with an allowed email can sign in') },
              { value: 'manual', label: t('channel.portalRegistrationManual', 'Manual — only admin-managed customers can sign in') }
            ]}
          />
          </FormField>
          <DescriptionText>
            {formData.registration_mode === 'manual'
              ? t('channel.portalRegistrationManualHelp', 'Only portal customers you have added and granted channel access can request a magic link.')
              : t('channel.portalRegistrationOpenHelp', 'Any visitor whose email matches the domain allow-list (or any visitor, if the list is empty) can self-register.')}
          </DescriptionText>
        </div>

        <div>
          <TextField
            label={t('channel.portalAllowedDomains', 'Allowed Email Domains')}
            labelColor="default"
            labelClass="mb-2"
            placeholder="acme.com, partner.io"
            bind:value={formData.allowed_domains}
          />
          <DescriptionText>
            {t('channel.portalAllowedDomainsHelp', 'Comma-separated list. Leave empty to allow any domain. Applies to both open and manual registration.')}
          </DescriptionText>
        </div>

        <div>
          <FormField class="contents">
          <Label color="default" class="mb-2">
            {t('channel.portalStatusDisplay', 'Status Shown to Customers')}
          </Label>
          <Select
            bind:value={formData.status_display}
            dataTestid="portal-status-display"
            options={[
              { value: 'status', label: t('channel.portalStatusDisplayStatus', 'Workflow status — customers see the exact status name') },
              { value: 'category', label: t('channel.portalStatusDisplayCategory', 'Status category — customers see only the category name') }
            ]}
          />
          </FormField>
          <DescriptionText>
            {formData.status_display === 'category'
              ? t('channel.portalStatusDisplayCategoryHelp', 'Internal workflow steps stay private: customers see the status category instead. Category names and colors are managed under Status Categories.')
              : t('channel.portalStatusDisplayStatusHelp', 'Customers see every workflow status, including internal steps.')}
          </DescriptionText>
        </div>
      </div>
    </div>

    <div class="flex items-center justify-between">
      <div>
        <div class="text-sm" style="color: var(--ds-text);">
          {t('channel.enablePortal')}
        </div>
        <div class="text-xs mt-1" style="color: var(--ds-text-subtle);">
          {formData.enabled
            ? t('channel.portalIsActive', 'Portal is active and accepting submissions')
            : t('channel.portalIsInactive', 'Portal is currently disabled')}
        </div>
      </div>
      <Toggle bind:checked={formData.enabled} />
    </div>
  </div>
</div>
