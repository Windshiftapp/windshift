import { mergeInto } from './createLocale.js';
import { ENGLISH_FALLBACK_KEYS } from './adminOperationsFallback.js';
import actions from './en/actions.js';
import channels from './en/channels.js';
import teams from './en/teams.js';
import workspace from './en/workspace.js';

const KEYS = [
  'actions.config.incidentAction',
  'actions.config.incidentActionAcknowledge',
  'actions.config.incidentActionResolve',
  'actions.config.incidentActionSnooze',
  'actions.config.incidentActionTrigger',
  'actions.config.incidentActionUnacknowledge',
  'actions.config.incidentDedupKey',
  'actions.config.incidentPolicyId',
  'actions.config.incidentSnoozeMinutes',
  'actions.config.incidentUrgency',
  'actions.config.incidentUrgencyHigh',
  'actions.config.incidentUrgencyLow',
  'actions.nodes.manageIncident',
  'actions.preview.action',
  'actions.preview.dedupKey',
  'actions.preview.minutes',
  'actions.preview.policy',
  'actions.preview.urgency',
  'channel.incidentAcknowledged',
  'channel.incidentResolved',
  'channel.incidentTriggered',
  'teams.oncall.activeIncidents',
  'teams.oncall.addNotification',
  'teams.oncall.addPolicy',
  'teams.oncall.addStep',
  'teams.oncall.channel',
  'teams.oncall.confirmDeletePolicy',
  'teams.oncall.createPolicy',
  'teams.oncall.delayMinutes',
  'teams.oncall.editPolicy',
  'teams.oncall.escalationPolicies',
  'teams.oncall.escalationSteps',
  'teams.oncall.failedToDeletePolicy',
  'teams.oncall.failedToSavePolicy',
  'teams.oncall.noActiveIncidents',
  'teams.oncall.noPolicies',
  'teams.oncall.noSteps',
  'teams.oncall.notifications',
  'teams.oncall.notifyEmail',
  'teams.oncall.notifyInApp',
  'teams.oncall.notifyWebhook',
  'teams.oncall.policyActive',
  'teams.oncall.policyCreated',
  'teams.oncall.policyDeleted',
  'teams.oncall.policyNameRequired',
  'teams.oncall.policyUpdated',
  'teams.oncall.repeatCount',
  'teams.oncall.repeatInterval',
  'teams.oncall.repeatPasses',
  'teams.oncall.step',
  'teams.oncall.target',
  'teams.oncall.targetSchedule',
  'teams.oncall.targetTeam',
  'teams.oncall.targetType',
  'teams.oncall.targetUser',
  'items.incidentHistory',
];

const english = mergeInto(mergeInto(mergeInto({}, actions), channels), teams);
mergeInto(english, workspace);

function pick(source, path) {
  return path.split('.').reduce((value, key) => value?.[key], source);
}

export function withIncidentReconciliationFallback(overrides = {}) {
  const result = {};
  for (const key of KEYS) {
    const value = pick(english, key);
    if (value !== undefined) {
      const parts = key.split('.');
      let target = result;
      for (const part of parts.slice(0, -1)) {
        target[part] ??= {};
        target = target[part];
      }
      target[parts.at(-1)] = value;
    }
  }
  mergeInto(result, overrides);
  Object.defineProperty(result, ENGLISH_FALLBACK_KEYS, {
    value: new Set(KEYS),
    enumerable: false,
  });
  return result;
}
