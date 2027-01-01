import { readdirSync, readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { findHardcodedCopy } from './hardcoded-i18n-ast.js';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');

// This list is an incremental ratchet: once a user-facing screen has been
// migrated, literal English UI copy must not return to it.
const guardedFiles = [
  'src/lib/customer/CompactKnowledge.svelte',
  'src/lib/customer/CompactPortal.svelte',
  'src/lib/customer/CompactPortalModule.svelte',
  'src/lib/dialogs/PomodoroSettingsModal.svelte',
  'src/lib/layout/DashboardCustomizationSidebar.svelte',
  'src/lib/pages/Homepage.svelte',
  'src/lib/pages/PublicBoard.svelte',
  'src/lib/pages/PublicBoardItemDetail.svelte',
  'src/lib/features/collections/PublicBoardSharingDialog.svelte',
  'src/lib/features/forms/FormRenderer.svelte',
  'src/lib/features/forms/PublicFormPage.svelte',
  'src/lib/features/workflows/WorkflowBuilder.svelte',
  'src/lib/jira-import/JiraImportWizard.svelte',
  'src/lib/pages/Screens.svelte',
  'src/lib/pickers/ConfigurationSetPicker.svelte',
  'src/lib/pickers/ScreenPicker.svelte',
  'src/lib/pickers/WorkflowPicker.svelte',
  'src/lib/settings/ConfigurationSetManager.svelte',
  'src/lib/settings/ConfigurationSetItemTypes.svelte',
  'src/lib/portal/PortalKBArticle.svelte',
  'src/lib/portal/PortalKBBrowse.svelte',
  'src/lib/portal/PortalMyApprovals.svelte',
  'src/lib/portal/PortalMyDrafts.svelte',
  'src/lib/portal/PortalCustomizePanel.svelte',
  'src/lib/portal/PortalFooter.svelte',
  'src/lib/portal/PortalHeader.svelte',
  'src/lib/portal/PortalHero.svelte',
  'src/lib/portal/PortalMyRequests.svelte',
  'src/lib/portal/PortalProfile.svelte',
  'src/lib/settings/ActionCapabilitiesManager.svelte',
  'src/lib/settings/ActionCredentialManager.svelte',
  'src/lib/settings/AgentTemplateManager.svelte',
  'src/lib/settings/CapabilityManager.svelte',
  'src/lib/settings/HierarchyLevelManager.svelte',
  'src/lib/settings/ItemTypeManager.svelte',
  'src/lib/settings/IntegrationProviderManager.svelte',
  'src/lib/settings/IntegrationsManager.svelte',
  'src/lib/settings/LLMConnectionManager.svelte',
  'src/lib/settings/LinkTypeManager.svelte',
  'src/lib/settings/OAuthClientManager.svelte',
  'src/lib/settings/PriorityManager.svelte',
  'src/lib/settings/StatusCategoryManager.svelte',
  'src/lib/settings/StatusManager.svelte',
  'src/lib/settings/ThemeManager.svelte',
  'src/lib/settings/RunnerPoolManager.svelte',
  'src/lib/workspaces/WorkspaceConfigurationAssigner.svelte',
  'src/lib/workspaces/WorkspaceConfigurationPreview.svelte',
  'src/lib/workspaces/WorkspaceMembers.svelte',
  'src/lib/workspaces/WorkspaceCustomizationSidebar.svelte',
  'src/lib/workspaces/WorkspaceNavigation.svelte',
  'src/lib/workspaces/WorkspaceWelcome.svelte',
  'src/lib/workspaces/Workspaces.svelte',
  'src/lib/widgets/CompletionChartWidget.svelte',
  'src/lib/widgets/CreatedChartWidget.svelte',
  'src/lib/widgets/IterationTimelineWidget.svelte',
  'src/lib/widgets/MilestoneProgressWidget.svelte',
  'src/lib/widgets/MyTasksWidget.svelte',
  'src/lib/widgets/OverdueItemsWidget.svelte',
  'src/lib/widgets/RecentItemsWidget.svelte',
  'src/lib/widgets/StatsCardWidget.svelte',
  'src/lib/widgets/TestCoverageWidget.svelte',
  'src/lib/widgets/UpcomingDeadlinesWidget.svelte',
  'src/lib/widgets/WidgetState.svelte',
  'src/lib/widgets/WidgetWrapper.svelte',
  'src/lib/widgets/dashboard/AssignedToMeWidget.svelte',
  'src/lib/widgets/dashboard/DailyBriefingWidget.svelte',
  'src/lib/widgets/dashboard/DashboardItemRow.svelte',
  'src/lib/widgets/dashboard/DashboardTaskList.svelte',
  'src/lib/widgets/dashboard/DueMark.svelte',
  'src/lib/widgets/dashboard/PersonalTasksWidget.svelte',
  'src/lib/widgets/dashboard/QuickAccessWidget.svelte',
  'src/lib/widgets/dashboard/RecentWorkspacesWidget.svelte',
  'src/lib/widgets/dashboard/SavedSearchWidget.svelte',
  'src/lib/widgets/dashboard/UpcomingMilestonesWidget.svelte',
  'src/lib/widgets/dashboard/WatchedItemsWidget.svelte',
  'src/lib/widgets/dashboard/WhatsNewWidget.svelte',
  'src/lib/widgets/dashboard/YourActivityWidget.svelte',
  'src/embed/FormsEmbed.svelte',
  'src/test-fixtures/AppReadyStub.svelte',
  'src/lib/components/ConsentCard.svelte',
  'src/lib/components/Pagination.svelte',
  'src/lib/customer/CustomerPolicyEditor.svelte',
  'src/lib/customer/CustomerPolicyFields.svelte',
  'src/lib/dialogs/AboutModal.svelte',
  'src/lib/dialogs/AddIntegrationLinkModal.svelte',
  'src/lib/dialogs/RequestFormModal.svelte',
  'src/lib/dialogs/RequestTypeFieldsBuilder.svelte',
  'src/lib/features/actions/ActionFlowEditor.svelte',
  'src/lib/features/actions/ActionTemplatePicker.svelte',
  'src/lib/features/actions/CreateAssetConfigPanel.svelte',
  'src/lib/features/actions/CreateItemConfigPanel.svelte',
  'src/lib/features/actions/CreateMilestoneConfigPanel.svelte',
  'src/lib/features/actions/ScriptConfigPanel.svelte',
  'src/lib/features/actions/shared/ActionsSettingsBase.svelte',
  'src/lib/features/actions/shared/ConditionConfigPanel.svelte',
  'src/lib/features/actions/shared/FieldMappingsEditor.svelte',
  'src/lib/features/actions/shared/GenericActionListManager.svelte',
  'src/lib/features/actions/shared/GenericActionLogsViewer.svelte',
  'src/lib/features/agents/AgentCreate.svelte',
  'src/lib/features/agents/AgentProfile.svelte',
  'src/lib/features/agents/AgentRunnerSetup.svelte',
  'src/lib/features/api-docs/ApiDocsSidebar.svelte',
  'src/lib/features/api-docs/ApiOperation.svelte',
  'src/lib/features/assets/AssetActionFlowEditor.svelte',
  'src/lib/features/assets/AssetActionsManager.svelte',
  'src/lib/features/assets/AssetBrowser.svelte',
  'src/lib/features/assets/AssetDetailContent.svelte',
  'src/lib/features/assets/AssetManager.svelte',
  'src/lib/features/assets/AssetRelationshipGraph.svelte',
  'src/lib/features/assets/import/AssetImportWizard.svelte',
  'src/lib/features/assets/import/ImportStep.svelte',
  'src/lib/features/assets/import/MappingStep.svelte',
  'src/lib/features/assets/import/PreviewStep.svelte',
  'src/lib/features/assets/import/UploadStep.svelte',
  'src/lib/features/channels/ChannelEmailConfig.svelte',
  'src/lib/features/channels/ChannelFormConfig.svelte',
  'src/lib/features/channels/ChannelPortalConfig.svelte',
  'src/lib/features/channels/Channels.svelte',
  'src/lib/features/channels/CreateFormModal.svelte',
  'src/lib/features/channels/FormBuilder.svelte',
  'src/lib/features/channels/FormIntegrationPanel.svelte',
  'src/lib/features/channels/FormPreviewModal.svelte',
  'src/lib/features/channels/PortalBoardPicker.svelte',
  'src/lib/features/channels/PortalBoardPlacements.svelte',
  'src/lib/features/chat/ChatPanel.svelte',
  'src/lib/features/chat/ChatToolTrace.svelte',
  'src/lib/features/collections/BoardItemCard.svelte',
  'src/lib/features/collections/BoardPublicationLocations.svelte',
  'src/lib/features/collections/BoardSharingEditor.svelte',
  'src/lib/features/collections/CardFieldChip.svelte',
  'src/lib/features/collections/CollectionMap.svelte',
  'src/lib/features/collections/CollectionNavigation.svelte',
  'src/lib/features/collections/CollectionViewSwitcher.svelte',
  'src/lib/features/collections/CollectionsBreadcrumbs.svelte',
  'src/lib/features/collections/CollectionsSidebar.svelte',
  'src/lib/features/collections/ColumnSelector.svelte',
  'src/lib/features/collections/ListCellRenderer.svelte',
  'src/lib/features/collections/QuickAddForm.svelte',
  'src/lib/features/forms/FormDesigner.svelte',
  'src/lib/features/items/CustomFieldRenderer.svelte',
  'src/lib/features/items/DynamicFieldFilter.svelte',
  'src/lib/features/items/ItemDetail.svelte',
  'src/lib/features/items/ItemDetailBreadcrumbs.svelte',
  'src/lib/features/items/ItemDetailContent.svelte',
  'src/lib/features/items/ItemHistory.svelte',
  'src/lib/features/items/ItemIntegrationLinks.svelte',
  'src/lib/features/items/itemdetailview/AIActionsDropdown.svelte',
  'src/lib/features/items/itemdetailview/AIConfirmModal.svelte',
  'src/lib/features/items/itemdetailview/AIModalShell.svelte',
  'src/lib/features/items/itemdetailview/CatchMeUpBriefing.svelte',
  'src/lib/features/items/itemdetailview/FindSimilarResults.svelte',
  'src/lib/features/iterations/IterationDependencies.svelte',
  'src/lib/features/milestones/MilestoneDetail.svelte',
  'src/lib/features/milestones/MilestoneReleaseModal.svelte',
  'src/lib/features/personal/PersonalTasksPanel.svelte',
  'src/lib/features/personal/PlanMyDay.svelte',
  'src/lib/features/terminal/TerminalPanel.svelte',
  'src/lib/features/terminal/WsTomlProvisioner.svelte',
  'src/lib/features/testing/TestExecution.svelte',
  'src/lib/features/time/Timesheet.svelte',
  'src/lib/hub/HubCustomizePanel.svelte',
  'src/lib/hub/HubHero.svelte',
  'src/lib/hub/HubSections.svelte',
  'src/lib/layout/Portal.svelte',
  'src/lib/pages/About.svelte',
  'src/lib/pages/Admin.svelte',
  'src/lib/pages/ApiDocs.svelte',
  'src/lib/pages/ApprovalsInbox.svelte',
  'src/lib/pages/CliAuthorize.svelte',
  'src/lib/pages/Licenses.svelte',
  'src/lib/pages/MainApp.svelte',
  'src/lib/pages/MainAppOverlays.svelte',
  'src/lib/pages/MigrationAssistant.svelte',
  'src/lib/pages/NotFound.svelte',
  'src/lib/pages/NotificationsPage.svelte',
  'src/lib/pages/OAuthAuthorize.svelte',
  'src/lib/pages/Security.svelte',
  'src/lib/pages/SetPassword.svelte',
  'src/lib/pages/UnauthorizedAccess.svelte',
  'src/lib/pickers/ItemStatusPicker.svelte',
  'src/lib/pickers/LinkingFieldPicker.svelte',
  'src/lib/pickers/RepositorySelector.svelte',
  'src/lib/services/IframePluginLoader.svelte',
  'src/lib/settings/ApprovalSetDetail.svelte',
  'src/lib/settings/AttachmentSettings.svelte',
  'src/lib/settings/ConnectedAccountsTab.svelte',
  'src/lib/settings/CustomFields.svelte',
  'src/lib/settings/GeneralSettings.svelte',
  'src/lib/settings/ModuleSettings.svelte',
  'src/lib/settings/PublicBoards.svelte',
  'src/lib/settings/SCMProviderManager.svelte',
  'src/lib/settings/SSOSettings.svelte',
  'src/lib/settings/SecuritySettings.svelte',
  'src/lib/settings/TodoistSyncSettings.svelte',
  'src/lib/settings/UserManager.svelte',
  'src/lib/settings/ZammadConnectionManager.svelte',
  'src/lib/settings/diagnostics/ActionLogsSection.svelte',
  'src/lib/settings/diagnostics/CacheMemorySection.svelte',
  'src/lib/settings/diagnostics/DatabasePoolsSection.svelte',
  'src/lib/settings/diagnostics/DomainEventsSection.svelte',
  'src/lib/settings/diagnostics/EmailIntakeSection.svelte',
  'src/lib/settings/diagnostics/FracIndexSection.svelte',
  'src/lib/settings/diagnostics/LLMHealthSection.svelte',
  'src/lib/settings/diagnostics/ProxyTrustSection.svelte',
  'src/lib/settings/diagnostics/RecurrenceVolumeSection.svelte',
  'src/lib/settings/diagnostics/RunnerPoolsSection.svelte',
  'src/lib/settings/diagnostics/SCMHealthSection.svelte',
  'src/lib/settings/diagnostics/SchedulerRunsSection.svelte',
  'src/lib/settings/diagnostics/WebhookDeliveriesSection.svelte',
  'src/lib/workspaces/WorkspaceAgentBindings.svelte',
  'src/lib/workspaces/WorkspaceAgentSkills.svelte',
  'src/lib/workspaces/WorkspaceDetail.svelte',
];

const rules = [
  {
    name: 'visible text',
    pattern: />\s*([A-Z][^<{\n]*?)\s*</g,
  },
  {
    name: 'localizable attribute',
    pattern:
      /(?:placeholder|title|aria-label|emptyMessage|emptyDescription|confirmLabel|cancelLabel|subtitle)=["']([A-Z][^"']+)["']/g,
  },
];

const intentionalLiterals = new Set(['Esc']);

const violations = [];

for (const relativeFile of guardedFiles) {
  // Script blocks contain operators such as `=>` that look like HTML text to
  // the lightweight regex guard. UI copy lives in the component markup.
  const source = readFileSync(path.join(root, relativeFile), 'utf8')
    .replace(/<script\b[^>]*>[\s\S]*?<\/script\b[^>]*>/gi, (script) =>
      '\n'.repeat(script.split('\n').length - 1)
    )
    .replace(/<!--[\s\S]*?-->/g, (comment) => '\n'.repeat(comment.split('\n').length - 1));
  for (const rule of rules) {
    for (const match of source.matchAll(rule.pattern)) {
      if (intentionalLiterals.has(match[1].trim())) continue;
      const line = source.slice(0, match.index).split('\n').length;
      violations.push(`${relativeFile}:${line} ${rule.name}: ${JSON.stringify(match[1].trim())}`);
    }
  }
}

// All mobile components are migrated. Include new components automatically,
// and inspect script labels/defaults plus expression/attribute fallback copy.
const mobileFiles = readdirSync(path.join(root, 'src/lib/mobile'))
  .filter((file) => file.endsWith('.svelte'))
  .sort()
  .map((file) => `src/lib/mobile/${file}`);
const mobileProvider = 'src/lib/commands/providers/mobileNavigationProvider.js';
for (const relativeFile of [...mobileFiles, mobileProvider]) {
  const source = readFileSync(path.join(root, relativeFile), 'utf8');
  for (const finding of findHardcodedCopy(source, { scriptOnly: relativeFile.endsWith('.js') })) {
    violations.push(
      `${relativeFile}:${finding.line} localizable copy: ${JSON.stringify(finding.text)}`
    );
  }
}

if (violations.length > 0) {
  console.error('Hardcoded i18n guard failed. Move this copy into the locale catalog:');
  for (const violation of violations) console.error(`  ${violation}`);
  process.exit(1);
}

console.log(
  `Hardcoded i18n guard passed (${guardedFiles.length} desktop screens, ${mobileFiles.length} mobile components, mobile navigation provider).`
);
