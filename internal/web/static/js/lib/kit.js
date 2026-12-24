// The dialogs, picker, menu, themes and icons: github.com/cornedor/domkit, whose files the server hands out under /kit/
// (server.go), set up here with this app's texts, shortcuts and storage. Import the files of lib/, not those of /kit/.
import { configure } from '../../kit/js/host.js';
import { keys, kbd, keyHint } from './keys.js';
import { T } from './i18n.js';

configure({ T, storage: 'lw:', scope: keys.scope, kbd: spec => kbd(spec).join(' '), keyHint });
