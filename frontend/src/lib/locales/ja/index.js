import { createLocale } from '../createLocale.js';
import admin from './admin.js';
import auth from './auth.js';
import common from './common.js';
import email from './email.js';
import navigation from './navigation.js';
import time from './time.js';
import ui from './ui.js';
import workflows from './workflows.js';
import adminOperations from './adminOperations.js';
import dashboard from './dashboard.js';
import tooltips from './tooltips.js';

export default createLocale({
  common,
  email,
  auth,
  admin,
  time,
  workflows,
  ui,
  navigation,
  adminOperations,
  dashboard,
  tooltips,
});
