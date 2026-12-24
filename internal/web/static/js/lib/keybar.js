// The key bar at the bottom: the kit's (kit.js), with the keys that work now (keys.active()). Binds opt in with
// {bar: 'label'} (keys.js), remapped keys show as bound. Off with the `keybar` pref.
import './kit.js';
import { keyBar } from '../../kit/js/keybar.js';
import { $ } from './dom.js';
import { T } from './i18n.js';

export { barHints } from '../../kit/js/keybar.js';

export function install(app) {
  const on = () => app.prefs.get('keybar', 'show') !== 'hide';
  const bar = keyBar({ after: $('#body'), rows: () => app.keys.active(), shown: on, onChange: fn => app.keys.onChange(fn) });
  app.bus.on('prefs', p => { if (p && p.key === 'keybar') bar.paint(); });
  const toggle = () => { app.prefs.set('keybar', on() ? 'hide' : 'show'); bar.paint(); };
  app.commands.register({ id: 'keybar', get title() { return on() ? T('Key bar: hide the keys at the bottom') : T('Key bar: show the keys at the bottom'); }, group: 'App', run: toggle });
}
