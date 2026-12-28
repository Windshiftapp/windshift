<script>
  import DropdownMenu from '../../layout/DropdownMenu.svelte';
  import Link from '../../components/Link.svelte';
  import Tooltip from '../../components/Tooltip.svelte';
  import { formatDateOnly } from '../../utils/dateFormatter.js';
  import { getVisibleColor } from '../../utils/colorUtils.js';
  import { isClosedMilestone } from './roadmapMilestones.js';

  let { milestones, workspaceId = null, width } = $props();

  const MIN_LABEL_WIDTH = 56;
  const COUNT_WIDTH = 28;

  const first = $derived(milestones[0]);
  const showLabel = $derived(width >= MIN_LABEL_WIDTH + (milestones.length > 1 ? COUNT_WIDTH : 0));
  const hint = $derived(
    milestones.map((milestone) => `${milestone.name} · ${formatDateOnly(milestone.target_date)}`).join(', ')
  );
  const menuItems = $derived(
    milestones.map((milestone) => ({
      id: milestone.id,
      title: milestone.name,
      subtitle: formatDateOnly(milestone.target_date),
      iconDot: true,
      iconColor: milestoneColor(milestone),
      href: milestoneHref(milestone),
      testid: `roadmap-milestone-option-${milestone.id}`,
    }))
  );

  function milestoneColor(milestone) {
    return milestone.category_color ? getVisibleColor(milestone.category_color) : 'var(--ds-icon-accent)';
  }

  function milestoneHref(milestone) {
    return `/milestones/${milestone.id}${workspaceId ? `?workspaceId=${workspaceId}` : ''}`;
  }
</script>

{#snippet marker()}
  <span
    class="shrink-0 rounded-[2px]"
    style="width: 10px; height: 10px; transform: rotate(45deg); background-color: {milestoneColor(first)}; opacity: {milestones.every(isClosedMilestone) ? 0.5 : 1};"
  ></span>
  {#if showLabel}
    <span class="min-w-0 truncate" dir="auto">{first.name}</span>
  {/if}
  {#if milestones.length > 1}
    <span class="shrink-0" style="color: var(--ds-text-subtle);">+{milestones.length - 1}</span>
  {/if}
{/snippet}

{#if milestones.length === 1}
  <Tooltip content={hint} class="contents">
    <Link
      href={milestoneHref(first)}
      data-testid="roadmap-milestone-{first.id}"
      aria-label={hint}
      class="flex min-w-0 items-center gap-2 text-xs hover:underline"
      style="max-width: {width}px; color: var(--ds-text);"
    >
      {@render marker()}
    </Link>
  </Tooltip>
{:else}
  <DropdownMenu
    items={menuItems}
    placement="bottom-start"
    maxWidth="max-w-xs"
    showChevron={false}
    triggerLabel={hint}
    triggerTestid="roadmap-milestone-group-{first.id}"
    triggerGap="gap-2"
    triggerClass="min-w-0 text-xs hover:underline"
    triggerStyle="max-width: {width}px; color: var(--ds-text);"
  >
    {@render marker()}
  </DropdownMenu>
{/if}
