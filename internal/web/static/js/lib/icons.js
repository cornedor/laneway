// Icons: Lucide's, from the kit (kit.js). One that is not there: addIcons({name: the inner markup of its svg}).
export * from '../../kit/js/icons.js';

// Issue types by kind (jira.TypeKind): icon and colour, Jira's colour for the icon.
export const TYPE_ICON = {
  task: ['square-check', 'blue'], bug: ['bug', 'red'], incident: ['square-activity', 'red'], document: ['file-text', 'purple'],
  epic: ['zap', 'purple'], problem: ['circle-alert', 'orange'], design: ['pen-tool', 'blue'], improvement: ['arrow-up', 'green'],
  add: ['square-plus', 'green'], remove: ['square-minus', 'green'], checklist: ['list-todo', 'purple'], money: ['banknote', 'green'],
  story: ['bookmark', 'green'], subtask: ['corner-down-right', 'grey'], question: ['circle-help', 'orange'], code: ['code', 'blue'],
  idea: ['lightbulb', 'orange'], security: ['lock', 'orange'], mail: ['mail', 'blue'], folder: ['folder-plus', 'green'],
  work: ['briefcase', 'orange'], event: ['calendar-plus', 'green'], devices: ['monitor-smartphone', 'blue'], building: ['building-2', 'green'],
  'add-user': ['user-plus', 'blue'], 'user-check': ['user-check', 'orange'], user: ['circle-user', 'blue'], monitor: ['monitor-up', 'green'],
};
